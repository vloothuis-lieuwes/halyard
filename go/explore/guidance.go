package explore

import (
	"encoding/json"
	"errors"
	"strings"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

// Guidance targets a path, an action, or an action on a path. Distance
// assigns execution IDs a nonnegative distance to a code goal (zero = hit).
type Guidance struct {
	// FamilyOnly disables frontier selection. Explicit goals still take priority.
	FamilyOnly bool
	// Adaptive changes selection policy when coverage stalls.
	Adaptive     bool
	Path, Action string
	Distance     map[string]int
	Follow       bool
}

func (c Corpus) closest(distance map[string]int, seed uint64, budget int) ([]Step, error) {
	best := -1
	var near Corpus
	for id, n := range distance {
		if id == "" || n < 0 {
			return nil, errors.New("need execution IDs and nonnegative distances")
		}
		key := "code/" + id
		steps := c[key]
		if len(steps) == 0 || len(steps) >= budget || best >= 0 && n > best {
			continue
		}
		if best < 0 || n < best {
			best = n
			near = Corpus{}
		}
		near[key] = steps
	}
	return near.choose(seed, budget, true)
}

// Track only identities produced by this actor's stored writes. Never put
// them into free text or synthesize an unoffered action.
type references map[string]bool

func (refs *references) observe(s Step) {
	if s.Result != h.Stored {
		return
	}
	if *refs == nil {
		*refs = references{}
	}
	for _, v := range []string{s.Focus, s.Choice} {
		if v != "" {
			(*refs)[v] = true
		}
		if _, id, ok := strings.Cut(v, ":"); ok && id != "" {
			(*refs)[id] = true
		}
	}
}
func (refs references) choices(ids []string) []string {
	var picked []string
	for _, id := range ids {
		if refs[id] {
			picked = append(picked, id)
		}
	}
	return picked
}
func (refs references) matches(s Step) bool {
	if refs[s.Subject] || refs[s.Target] || len(refs.choices(s.Subjects)) > 0 {
		return true
	}
	for _, id := range strings.FieldsFunc(s.Action, func(r rune) bool { return r == ':' || r == '/' }) {
		if refs[id] {
			return true
		}
	}
	return false
}

func (r *run) prefer(a *actor, p *h.Page, from string, opts []offer) []offer {
	g := r.Guide
	if g.Action != "" || g.Path != "" {
		if g.Path == "" || g.Path == p.Path {
			var direct []offer
			for _, o := range opts {
				if o.step.Action == g.Action && g.Action != "" {
					direct = append(direct, o)
				}
			}
			if len(direct) > 0 {
				return a.related(direct)
			}
		}
		if r.Model != nil {
			d := r.Model.routes(func(src, key string) bool {
				_, path, _ := strings.Cut(src, " ")
				_, path, _ = strings.Cut(path, " ")
				if g.Path != "" && path != g.Path {
					return false
				}
				var s Step
				return g.Action == "" || json.Unmarshal([]byte(key), &s) == nil && s.Action == g.Action
			})
			if d[from] > 0 {
				return r.Model.nearest(from, opts, d)
			}
		}
	}
	if g.Adaptive {
		switch r.policy() {
		case "directed":
			return a.related(r.Model.rareActions(from, opts))
		case "family":
			return a.related(opts)
		}
	}
	if !g.FamilyOnly && r.Model != nil {
		opts = r.Model.prefer(from, opts)
	}
	return a.related(opts)
}

func (a *actor) related(opts []offer) []offer {
	if len(a.links) == 0 {
		return opts
	}
	var linked []offer
	for _, o := range opts {
		if a.links.matches(o.step) {
			linked = append(linked, o)
		}
	}
	if len(linked) > 0 {
		return linked
	}
	return opts
}
