package explore

import (
	"encoding/json"
	"strings"
)

// Six consecutive generated interactions without a new transition or
// execution ID change the selection policy. Prefix replay is never charged.
const plateau = 6

func (r *run) policy() string {
	if r.Guide.Path != "" || r.Guide.Action != "" {
		return "target"
	}
	switch (r.stalled / plateau) % 3 {
	case 1:
		return "directed"
	case 2:
		return "family"
	default:
		return "graph"
	}
}

// rareActions looks for action IDs that have received the fewest attempts
// across this actor's graph. Routes only prioritize current offers.
func (m Model) rareActions(from string, opts []offer) []offer {
	actor, _, _ := strings.Cut(from, " ")
	counts := map[string]int{}
	ids := map[string]string{}
	for src, actions := range m {
		if !strings.HasPrefix(src, actor+" ") {
			continue
		}
		for key, edges := range actions {
			var s Step
			if json.Unmarshal([]byte(key), &s) != nil || s.Action == "" {
				continue
			}
			ids[key] = s.Action
			n := 0
			for _, visits := range edges {
				n += visits
			}
			counts[s.Action] += n
		}
	}
	if len(counts) == 0 {
		return opts
	}
	fewest := -1
	for _, n := range counts {
		if fewest == -1 || n < fewest {
			fewest = n
		}
	}
	var here []offer
	for _, o := range opts {
		if o.step.Action != "" && counts[o.step.Action] == fewest {
			here = append(here, o)
		}
	}
	if len(here) > 0 {
		return here
	}
	d := m.routes(func(src, key string) bool {
		id := ids[key]
		return id != "" && counts[id] == fewest && strings.HasPrefix(src, actor+" ")
	})
	if d[from] == 0 {
		return opts
	}
	return m.nearest(from, opts, d)
}
