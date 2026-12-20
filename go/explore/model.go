package explore

import (
	"encoding/json"
	"fmt"
	"slices"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

// Model maps actor/page states to offered interactions and observed
// destinations with visit counts. An empty destination set is unexplored.
// Paths and subject IDs can contain private information.
type Model map[string]map[string]map[string]int

func state(p *h.Page, actor int) string {
	return fmt.Sprintf("%d %s %s", actor, shape(p), p.Path)
}

func interaction(o offer) string {
	// The offer has no generated input values or recorded observations.
	b, _ := json.Marshal(o.step)
	return string(b)
}

func (m Model) observe(from string, opts []offer) {
	if m[from] == nil {
		m[from] = map[string]map[string]int{}
	}
	for _, o := range opts {
		key := interaction(o)
		if m[from][key] == nil {
			m[from][key] = map[string]int{}
		}
	}
}

// distances runs a reverse breadth-first search from states with unexplored
// offers. A destination that has never been inspected is also a frontier.
func (m Model) distances() map[string]int {
	return m.routes(nil)
}

func (m Model) routes(goal func(string, string) bool) map[string]int {
	reverse := map[string][]string{}
	d := map[string]int{}
	for src, actions := range m {
		for key, destinations := range actions {
			if goal == nil && len(destinations) == 0 || goal != nil && goal(src, key) {
				d[src] = 0
			}
			for dst := range destinations {
				reverse[dst] = append(reverse[dst], src)
				if _, seen := m[dst]; !seen && goal == nil {
					d[dst] = 0
				}
			}
		}
	}
	queue := make([]string, 0, len(d))
	for k := range d {
		queue = append(queue, k)
	}
	for i := 0; i < len(queue); i++ {
		dst := queue[i]
		for _, src := range reverse[dst] {
			if _, seen := d[src]; !seen {
				d[src] = d[dst] + 1
				queue = append(queue, src)
			}
		}
	}
	return d
}

// prefer narrows the current offers, never synthesizes actions from a
// previous run. A tie still uses seeded family selection.
func (m Model) prefer(from string, opts []offer) []offer {
	var candidates []offer
	for _, o := range opts {
		if len(m[from][interaction(o)]) == 0 {
			candidates = append(candidates, o)
		}
	}
	if len(candidates) > 0 {
		return candidates
	}
	return m.nearest(from, opts, m.distances())
}

func (m Model) nearest(from string, opts []offer, d map[string]int) []offer {
	var candidates []offer
	best := len(d) + 1
	for _, o := range opts {
		cost := best + 1
		for dst := range m[from][interaction(o)] {
			if n, ok := d[dst]; ok && dst != from {
				cost = min(cost, n)
			}
		}
		if cost < best {
			best = cost
			candidates = nil
		}
		if cost == best {
			candidates = append(candidates, o)
		}
	}
	if len(candidates) == 0 {
		return opts
	}
	return candidates
}

// remaining supplies a fallback when a target form has no generatable values.
func remaining(opts, preferred []offer) []offer {
	used := map[string]bool{}
	for _, o := range preferred {
		used[interaction(o)] = true
	}
	return slices.DeleteFunc(slices.Clone(opts), func(o offer) bool { return used[interaction(o)] })
}
