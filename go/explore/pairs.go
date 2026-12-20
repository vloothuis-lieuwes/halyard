package explore

import (
	"iter"
	"slices"
	"strings"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

// Pair is a candidate for Config.Compare. Index is the zero-based step
// in the recording. The caller chooses which facts should be invariant.
type Pair struct {
	Kind             string
	Index            int
	Control, Variant Trace
}

// Pairs generates bounded prefixes from a recording. Like Insert, nested
// values are immutable. Replays use normal offer and permission checks.
func (t Trace) Pairs() iter.Seq[Pair] {
	return func(yield func(Pair) bool) {
		lastWrite := -1
		seen := map[int]int{}
		for i, s := range t.Steps {
			previous := seen[s.Actor] - 1
			seen[s.Actor] = i + 1
			stored := s.Result == h.Stored
			if s.Action == "" || (!stored && !strings.HasPrefix(s.Result, "refused/stale")) {
				continue
			}
			prefix := Trace{Seed: t.Seed, Steps: t.Steps[: i+1 : i+1]}
			// The other actor wrote after this actor's last interaction. Refresh
			// just before submitting the same edits, keeping earlier replay guards.
			if lastWrite > previous {
				fresh := prefix.Insert(i, Step{Actor: s.Actor, Op: "refresh"})
				fresh.Steps[i+1].Result = h.Stored
				if !yield(Pair{"refresh", i, fresh, prefix}) {
					return
				}
			}
			if !stored {
				continue
			}
			if lastWrite == i-1 && i > 0 && t.Steps[i-1].Actor != s.Actor {
				swapped := Trace{Seed: t.Seed, Steps: slices.Clone(prefix.Steps)}
				swapped.Steps[i-1], swapped.Steps[i] = s, t.Steps[i-1]
				if !yield(Pair{"swap", i, prefix, swapped}) {
					return
				}
			}
			lastWrite = i
			if !yield(Pair{"repeat", i, prefix, prefix.Insert(i+1, s.repeat())}) {
				return
			}
		}
	}
}

func (s Step) repeat() Step {
	s.Result, s.Focus, s.Choice, s.To = "", "", "", ""
	return s
}
