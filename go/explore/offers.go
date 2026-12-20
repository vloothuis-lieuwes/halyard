package explore

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// Coverage counts structural page shapes, interaction families and observed edges.
type Coverage struct {
	Policies         map[string]int            `json:"policies,omitempty"`
	Roles            map[string]int            `json:"roles,omitempty"`
	Code             map[string]int            `json:"code,omitempty"` // first one-based step per execution ID after startup
	Offered          map[string]int            `json:"offered"`
	Outcomes         map[string]map[string]int `json:"outcomes"`
	Forms            map[string]int            `json:"forms"`
	SkippedForms     map[string]int            `json:"skippedForms"`
	Properties       map[string]CheckCounts    `json:"properties"`
	FreshComparisons int                       `json:"freshComparisons"`
	FreshChanged     int                       `json:"freshChanged"`
	Pages            map[string]int            `json:"pages"`
	Actions          map[string]int            `json:"actions"`
	Transitions      map[string]int            `json:"transitions"`
	Results          map[string]int            `json:"results"`
}

func newCoverage() Coverage {
	return Coverage{Pages: map[string]int{}, Actions: map[string]int{}, Transitions: map[string]int{}, Results: map[string]int{},
		Offered: map[string]int{}, Outcomes: map[string]map[string]int{}, Forms: map[string]int{}, SkippedForms: map[string]int{}, Properties: map[string]CheckCounts{}}
}

// Ignore item counts, identities, positions and text. A list of a thousand
// equivalent rows should not crowd out a single previously unseen action.
func shape(p *h.Page) string {
	parts := map[string]bool{}
	for _, b := range p.Blocks {
		parts["b:"+b.Type+":"+b.Class] = true
	}
	for _, m := range p.Markup {
		parts["m:"+m.Kind] = true
	}
	for _, a := range p.Actions {
		parts["a:"+a.Kind+":"+a.ID] = true
	}
	digest := sha256.Sum256([]byte(strings.Join(slices.Sorted(maps.Keys(parts)), "\n")))
	return fmt.Sprintf("%s/%x", p.Lens, digest[:6])
}

type offer struct {
	step   Step
	action *h.Action
	key    string
}

func (c Coverage) record(o offer, e Event) {
	after := shape(e.After)
	c.Pages[after]++
	c.Actions[o.key]++
	if c.Outcomes[o.key] == nil {
		c.Outcomes[o.key] = map[string]int{}
	}
	c.Outcomes[o.key][e.Step.Result]++
	if o.action != nil && action.IsFormAction(o.action) {
		c.Forms[o.key]++
	}
	c.Results[e.Step.Result]++
	c.Transitions[o.key+" -> "+e.Step.Result+" -> "+after]++
}

func (r *run) offers(p *h.Page, res *action.Resolver, actor int, back bool) []offer {
	var out []offer
	prefix := shape(p) + " "
	add := func(a *h.Action, s Step, kind string) {
		s.Actor = actor
		if a != nil {
			if a.Kind == h.KindSubmit && (!r.Write || a.Confirm != "" && !r.Confirm) {
				return
			}
			s.Action = a.ID
			kind = a.Kind + " " + a.ID + " " + kind
		}
		if r.Allow == nil || r.Allow(p, s) {
			out = append(out, offer{s, a, prefix + strings.TrimSpace(kind)})
		}
	}
	list := func(actions []*h.Action, id, field, class string) {
		for _, a := range actions {
			if action.IsFormAction(a) || action.IsQuote(a) {
				continue
			}
			s := Step{Subject: id, Field: field}
			if action.IsDrop(a) {
				for _, target := range res.DropTargets(a.ID, id) {
					s.Target = target
					add(a, s, class+" drop "+target)
				}
			} else {
				add(a, s, class+" "+field)
			}
		}
	}
	list(res.PageActions(), "", "", "page")
	for _, m := range p.Markup {
		list(res.MarkupActions(m.ID), m.ID, "", m.Kind)
		if !action.IsForm(&m) {
			continue
		}
		inputs, _ := res.Form(m.ID)
		var fields []string
		for _, f := range inputs {
			fields = append(fields, f.In.Name+"="+f.In.Input)
		}
		form := strings.Join(fields, ",")
		auto := res.AutosaveAction(m.ID)
		for _, a := range res.FormActions(m.ID) {
			if a == auto {
				for _, f := range inputs {
					if !f.In.Readonly {
						add(a, Step{Subject: m.ID, Change: f.In.Name}, form+" change "+f.In.Name)
					}
				}
			} else {
				add(a, Step{Subject: m.ID}, form)
			}
		}
	}
	groups := map[string][]string{}
	for i := range p.Blocks {
		b := &p.Blocks[i]
		list(res.BlockActions(b.ID), b.ID, "", b.Class)
		for _, f := range p.Classes[b.Class].Edit {
			list(res.FieldActions(b.ID, f), b.ID, f, b.Class)
		}
		for _, m := range h.Marks(b) {
			list(res.MarkActions(m.ID), m.ID, "", "mark")
		}
		if group, ok := res.SelectKey(b.ID); ok {
			groups[group] = append(groups[group], b.ID)
		}
	}
	for _, group := range slices.Sorted(maps.Keys(groups)) {
		for _, bulk := range res.BulkActions(groups[group]) {
			zones := []action.Zone{{Subjects: bulk.Subjects}}
			if action.IsDrop(bulk.Action) {
				zones = res.DropZones(bulk.Action.ID, bulk.Subjects)
			}
			for _, z := range zones {
				ids := z.Subjects[:min(len(z.Subjects), h.MaxSubjects)]
				if len(ids) > 1 {
					add(bulk.Action, Step{Subjects: ids, Target: z.Target}, "bulk "+group+" "+z.Target)
				}
			}
		}
	}
	if back {
		add(nil, Step{Op: "back"}, "back")
	}
	menu := p.Menu
	if menu == "" {
		menu = r.Menu
	}
	if menu != "" && menu != p.Path {
		add(nil, Step{Op: "menu"}, "menu")
	}
	if r.Stream {
		add(nil, Step{Op: "stream"}, "stream")
	}
	add(nil, Step{Op: "refresh"}, "refresh")
	return out
}

func (r *run) choose(ctx context.Context, a *actor, p *h.Page, res *action.Resolver, opts []offer) (offer, Step, error) {
	// Give each family one ticket, then choose a subject within the family.
	families := map[string][]offer{}
	for _, o := range opts {
		families[o.key] = append(families[o.key], o)
	}
	keys := slices.Sorted(maps.Keys(families))
	r.rng.Shuffle(len(keys), func(i, j int) { keys[i], keys[j] = keys[j], keys[i] })
	counts := r.report.Coverage.Actions
	slices.SortStableFunc(keys, func(x, y string) int { return counts[x] - counts[y] })
	for _, k := range keys {
		group := families[k]
		o := group[r.rng.IntN(len(group))]
		s := o.step
		if o.action != nil && action.IsFormAction(o.action) {
			values, ok, err := r.values(ctx, a, p, res, o, &s, o.step.Change)
			if err != nil {
				return o, s, err
			}
			if !ok {
				r.report.Coverage.SkippedForms[k]++
				continue
			}
			s.Values = values
		} else if o.action != nil && o.action.Kind == h.KindSubmit && r.SubmitValues != nil {
			s.Values = r.SubmitValues(r.rng, p, s)
		}
		return o, s, nil
	}
	return offer{}, Step{}, fmt.Errorf("no permitted interaction")
}

func match(opts []offer, s Step) (offer, error) {
	for _, o := range opts {
		x := o.step
		if x.Op == s.Op && x.Action == s.Action && x.Subject == s.Subject && x.Field == s.Field && x.Target == s.Target && x.Change == s.Change && slices.Equal(x.Subjects, s.Subjects) {
			return o, nil
		}
	}
	return offer{}, fmt.Errorf("%w: %q is unavailable or disabled", ErrDiverged, s.Op+s.Action)
}
