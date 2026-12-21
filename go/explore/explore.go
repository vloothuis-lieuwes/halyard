// Package explore runs seeded walks and replayable stateful properties against
// Halyard apps. Each actor has its own screen stack, queue and last read.
// Steps interleave deterministically, including writes from stale screens.
package explore

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"time"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

// Filter selects offered steps before the driver generates input values.
type Filter func(*h.Page, Step) bool

// InputGenerator supplies an input in the shape accepted by action.QueryValues.
// Return false to fall back to the built-in generator.
type InputGenerator func(*rand.Rand, *h.Page, action.FormInput) (any, bool)

// SubmitGenerator supplies vocabulary-specific values for non-form submits.
type SubmitGenerator func(*rand.Rand, *h.Page, Step) h.SubmitValues

// Config is reusable. All actors start at Start (default Home).
type Config struct {
	// RecordJourney retains the portable transcript in Report.
	RecordJourney bool
	// CheckJourney runs once per successful walk, including shrink trials.
	// Return a stable property name on failure, or an error for harness faults.
	CheckJourney      func(context.Context, *Journey) (string, error)
	Clients           []session.Client
	Home, Start, Menu string
	Catalog           *manifest.Catalog // nil means baseline
	Caps              manifest.Caps
	Write             bool // permit submits
	Confirm           bool // accept confirmation prompts when Write is set
	Fresh             bool // compare frame results to same-position reads
	Stream            bool // include stream snapshots as scheduled steps
	// Feedback optionally samples instrumented application code.
	Feedback Feedback
	// Model optionally shares the graph between walks on the same fixture.
	// By default each generated walk owns a fresh in-memory graph.
	Model Model
	// Guide biases generation only. Replay always uses the recorded steps.
	Guide Guidance
	Roles []RoleRule
	// Allow filters offered actions during generation and replay.
	Allow Filter
	// Generate overrides a form input. Return false to use the default.
	Generate InputGenerator
	// SubmitValues supplies vocabulary-specific values for non-form submits.
	SubmitValues SubmitGenerator
	// Properties creates fresh checks, including any model state, per run.
	Properties func() []Property
	// Reset restores the fixture before every run, including shrink trials.
	Reset func(context.Context) error
}

type Property struct {
	Name  string
	Check func(context.Context, Event) error
}

// Event is one completed interaction. Pages are immutable. After is the
// visible destination, which can differ from the page that received a write.
type Event struct {
	Step          Step
	Before, After *h.Page
	Outcome       *h.Outcome
	Client        session.Client
}

// Step identifies an offered action or a client operation (back, menu, refresh, stream).
// Actor is zero based. Change names the one input of an autosave.
type Step struct {
	Actor    int            `json:"actor,omitempty"`
	Op       string         `json:"op,omitempty"`
	Action   string         `json:"action,omitempty"`
	Subject  string         `json:"subject,omitempty"`
	Subjects []string       `json:"subjects,omitempty"`
	Target   string         `json:"target,omitempty"`
	Field    string         `json:"field,omitempty"`
	Change   string         `json:"change,omitempty"`
	Lookup   string         `json:"lookup,omitempty"` // stop at a failed relation lookup
	Values   h.SubmitValues `json:"values,omitempty"`
	// Recorded observations guard replay and rebind generated identities.
	From   string `json:"from,omitempty"`
	Result string `json:"result,omitempty"`
	Focus  string `json:"focus,omitempty"`
	Choice string `json:"choice,omitempty"`
	To     string `json:"to,omitempty"`
}

type Trace struct {
	Seed  uint64 `json:"seed"`
	Steps []Step `json:"steps"`
}

type Report struct {
	Journey  *Journey `json:",omitempty"`
	Trace    Trace
	Coverage Coverage
	Failure  string // stable property or check name, empty for an invalid trace
}

// HTTP discovers the shell and vocabulary. Use one token per actor, including
// an empty string for anonymous access. No credentials enter the trace.
func HTTP(ctx context.Context, base string, caps manifest.Caps, tokens ...string) (Config, error) {
	c := Config{Caps: caps}
	if len(tokens) == 0 {
		tokens = []string{""}
	}
	for i, token := range tokens {
		cl, err := client.New(base, &http.Client{Timeout: 30 * time.Second}, token)
		if err != nil {
			return c, err
		}
		cl.SetCaps(caps)
		c.Clients = append(c.Clients, cl)
		if i != 0 {
			continue
		}
		sh, err := cl.Shell(ctx)
		if err != nil {
			return c, err
		}
		c.Home, c.Menu = sh.Home, sh.Menu
		if c.Home == "" {
			c.Home = "/"
		}
		ms, err := cl.Manifests(ctx)
		if err != nil {
			return c, err
		}
		if len(ms) == 0 || ms[0].Vocabulary != manifest.BaselineVocabulary {
			return c, errors.New("missing baseline manifest")
		}
		c.Catalog, err = manifest.NewCatalog(ms[1:]...)
		if err != nil {
			return c, err
		}
		if issues := server.CheckShell(c.Catalog, c.Caps, sh); len(issues) > 0 {
			return c, errors.New(issues[0])
		}
	}
	return c, nil
}

type actor struct {
	capture *capture
	client  session.Client
	queue   *session.Queue
	screen  *session.Session
	stack   []h.Screen
	links   references
}

func (a *actor) close() {
	if a.screen != nil {
		a.screen.Close()
	}
	a.queue.Close()
}

func (a *actor) current() *h.Page { return a.screen.Snapshot().Confirmed }

type run struct {
	Config
	stalled  int
	report   Report
	rng      *rand.Rand
	seenCode map[string]bool
	bindings map[string]string
}

// Explore chooses a seeded actor and prefers untried interactions or
// routes to them, using least-visited action families to break ties.
// The report includes a failing step even when the interaction returns an error.
func (c Config) Explore(ctx context.Context, seed uint64, steps int) (Report, error) {
	return c.walk(ctx, Trace{Seed: seed}, steps, nil, nil)
}

// Replay resolves each step on the current page. It never invokes a generator.
func (c Config) Replay(ctx context.Context, t Trace) (Report, error) {
	return c.walk(ctx, t, len(t.Steps), nil, nil)
}

func (c Config) walk(ctx context.Context, t Trace, n int, last *Event, hits map[string]int) (Report, error) {
	var zero Report
	if n < 0 || len(c.Clients) == 0 {
		return zero, errors.New("need clients and a nonnegative step count")
	}
	if c.Guide.Adaptive && c.Guide.FamilyOnly {
		return zero, errors.New("adaptive and family-only guidance are mutually exclusive")
	}
	if err := c.validateRoles(); err != nil {
		return zero, err
	}
	if c.Start == "" {
		c.Start = c.Home
	}
	if !h.ValidPath(c.Start) || !h.ValidPath(c.Home) {
		return zero, errors.New("invalid start or home")
	}
	if c.Catalog == nil {
		c.Catalog = manifest.BaselineCatalog()
	}
	if c.Reset != nil {
		if err := c.Reset(ctx); err != nil {
			return zero, fmt.Errorf("reset: %w", err)
		}
	}
	r := run{Config: c, rng: rand.New(rand.NewPCG(t.Seed, 0)), bindings: map[string]string{}}
	// Include any corpus prefix in the graph. Pure replay only records
	// edges when the caller supplied a model.
	if n > len(t.Steps) && r.Model == nil && (!r.Guide.FamilyOnly || r.Guide.Path != "" || r.Guide.Action != "") {
		r.Model = Model{}
	}
	r.report.Trace.Seed = t.Seed
	r.report.Coverage = newCoverage()
	if len(c.Roles) > 0 {
		r.report.Coverage.Roles = map[string]int{}
		for i, v := range c.Roles {
			r.report.Coverage.Roles[v.key(i)] = 0
		}
	}
	var checks []Property
	if c.Properties != nil {
		checks = c.Properties()
		names := map[string]bool{}
		for _, check := range checks {
			if check.Name == "" || names[check.Name] || check.Check == nil {
				return zero, errors.New("properties require unique names and checks")
			}
			names[check.Name] = true
			r.report.Coverage.Properties[check.Name] = CheckCounts{}
		}
	}
	if c.RecordJourney || c.CheckJourney != nil {
		r.report.Journey = &Journey{Version: 1, Seed: fmt.Sprint(t.Seed), Home: c.Home, Start: c.Start, Menu: c.Menu, Events: []Interaction{}}
	}
	actors := make([]*actor, len(c.Clients))
	for i, cl := range c.Clients {
		a := &actor{client: cl, stack: []h.Screen{{Path: c.Start}}}
		if r.report.Journey != nil {
			a.capture = &capture{Client: cl}
			cl = a.capture
		}
		a.queue = session.NewQueue(cl, session.QueueOptions{})
		actors[i] = a
		defer a.close()
		if err := r.load(ctx, a); err != nil {
			return r.report, fmt.Errorf("actor %d start: %w", i, err)
		}
		if err := r.checkRole(i, a.current(), nil); err != nil {
			return r.report, err
		}
		r.report.Coverage.Pages[shape(a.current())]++
	}
	if c.Feedback != nil {
		r.seenCode = map[string]bool{}
		r.report.Coverage.Code = map[string]int{}
		if err := r.sample(ctx, 0, hits); err != nil {
			return r.report, err
		}
	}
	for i := range n {
		if err := ctx.Err(); err != nil {
			return r.report, err
		}
		replay := i < len(t.Steps)
		var s Step
		if replay {
			s = r.resolve(t.Steps[i])
		} else {
			s.Actor = r.rng.IntN(len(actors))
		}
		if s.Actor < 0 || s.Actor >= len(actors) {
			return r.report, fmt.Errorf("step %d: invalid actor", i+1)
		}
		a := actors[s.Actor]
		p := a.current()
		res, err := action.NewResolver(p)
		if err != nil {
			return r.report, err
		}
		options := r.offers(p, res, s.Actor, len(a.stack) > 1)
		var from string
		if r.Model != nil {
			from = state(p, s.Actor)
			r.Model.observe(from, options)
		}
		seen := map[string]bool{}
		for _, o := range options {
			if !seen[o.key] {
				r.report.Coverage.Offered[o.key]++
				seen[o.key] = true
			}
		}
		before := len(r.report.Coverage.Transitions) + len(r.report.Coverage.Code)
		var move offer
		if replay {
			if s.From != "" && s.From != p.Path {
				return r.report, fmt.Errorf("%w at step %d: unexpected page", ErrDiverged, i+1)
			}
			r.rebindInputs(res, &s)
			move, err = match(options, s)
		} else {
			if r.Guide.Adaptive {
				if r.report.Coverage.Policies == nil {
					r.report.Coverage.Policies = map[string]int{}
				}
				r.report.Coverage.Policies[r.policy()]++
			}
			preferred := r.prefer(a, p, from, options)
			move, s, err = r.choose(ctx, a, p, res, preferred)
			if err != nil && s.Lookup == "" && len(preferred) < len(options) {
				move, s, err = r.choose(ctx, a, p, res, remaining(options, preferred))
			}
		}
		if err != nil {
			if s.Lookup != "" {
				s.From = p.Path
				r.report.Trace.Steps = append(r.report.Trace.Steps, s)
				r.report.Failure = signature(move, err)
			}
			return r.report, fmt.Errorf("step %d on %s: %w", i+1, p.Path, err)
		}
		s.From = p.Path
		r.report.Trace.Steps = append(r.report.Trace.Steps, s)
		out, err := r.perform(ctx, a, res, move, s)
		if err != nil {
			if !errors.Is(err, ErrDiverged) {
				r.report.Failure = signature(move, err)
			}
			return r.report, fmt.Errorf("step %d on %s (%s%s): %w", i+1, p.Path, s.Op, s.Action, err)
		}
		s.observe(out)
		// Release the route once the target has been exercised. Continuing to
		// steer back can trap the walk in a loop around an already-hit goal.
		if r.Guide.Action != "" && s.Action == r.Guide.Action && (r.Guide.Path == "" || p.Path == r.Guide.Path) ||
			r.Guide.Action == "" && r.Guide.Path != "" && (p.Path == r.Guide.Path || a.current().Path == r.Guide.Path) {
			r.Guide.Action, r.Guide.Path = "", ""
		}
		if r.Guide.Follow {
			a.links.observe(s)
		}
		r.report.Trace.Steps[i] = s
		if err := r.checkRole(s.Actor, p, &s); err != nil {
			return r.report, err
		}
		if err := r.checkRole(s.Actor, a.current(), nil); err != nil {
			return r.report, err
		}
		if replay {
			prev := t.Steps[i]
			if prev.Result != "" && prev.Result != s.Result {
				return r.report, fmt.Errorf("%w at step %d: expected %s, got %s", ErrDiverged, i+1, prev.Result, s.Result)
			}
			r.bind(prev, s)
		}
		e := Event{Step: s, Before: p, After: a.current(), Outcome: out, Client: a.client}
		if j := r.report.Journey; j != nil {
			j.Events = append(j.Events, Interaction{Step: s, Before: p, Submit: a.capture.sent.Swap(nil), Outcome: out, Stack: append([]h.Screen(nil), a.stack...), After: e.After})
		}
		r.report.Coverage.record(move, e)
		if r.Model != nil {
			r.Model[from][interaction(move)][state(e.After, s.Actor)]++
		}
		hit(hits, "action/"+move.key+" -> "+s.Result, i+1)
		if last != nil {
			*last = e
		}
		for _, check := range checks {
			counts := r.report.Coverage.Properties[check.Name]
			counts.Opportunities++
			err := check.Check(ctx, e)
			if errors.Is(err, ErrSkip) {
				r.report.Coverage.Properties[check.Name] = counts
				continue
			}
			counts.Executions++
			hit(hits, "property/"+check.Name, i+1)
			if err == nil {
				counts.Passed++
			}
			r.report.Coverage.Properties[check.Name] = counts
			if err != nil {
				r.report.Failure = "property/" + check.Name
				return r.report, fmt.Errorf("step %d: %s: %w", i+1, check.Name, err)
			}
		}
		if err := r.sample(ctx, i+1, hits); err != nil {
			return r.report, err
		}
		if r.Guide.Adaptive && !replay {
			if before < len(r.report.Coverage.Transitions)+len(r.report.Coverage.Code) {
				r.stalled = 0
			} else {
				r.stalled++
			}
		}
	}
	if c.CheckJourney != nil {
		name, err := c.CheckJourney(ctx, r.report.Journey)
		if err != nil {
			return r.report, fmt.Errorf("journey checker: %w", err)
		}
		if name != "" {
			r.report.Failure = "journey/" + name
			return r.report, fmt.Errorf("journey property %s failed", name)
		}
	}
	return r.report, nil
}
