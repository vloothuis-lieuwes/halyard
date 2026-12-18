package explore

import (
	"context"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
)

// Corpus stores the shortest successful prefix seen per action/result or
// applicable property. Keep a separate corpus per fixture and configuration.
// Entries contain user inputs just like traces. Treat them as immutable.
type Corpus map[string][]Step

// Extend replays a seed-selected prefix and generates the remaining steps.
// The budget includes replay and always leaves room for a new interaction.
// Supply an empty, non-nil corpus for the first run. A failed walk leaves
// the corpus untouched. The caller must start each walk from the same fixture.
func (c Config) Extend(ctx context.Context, corpus Corpus, seed uint64, steps int) (Report, error) {
	if corpus == nil || steps <= 0 {
		return Report{}, errors.New("need corpus and positive step budget")
	}
	var eligible []string
	for key, prefix := range corpus {
		if len(prefix) > 0 && len(prefix) < steps {
			eligible = append(eligible, key)
		}
	}
	slices.Sort(eligible)
	trace := Trace{Seed: seed}
	if len(eligible) > 0 {
		rng := rand.New(rand.NewPCG(seed, 1))
		trace.Steps = corpus[eligible[rng.IntN(len(eligible))]]
	}
	hits := map[string]int{}
	report, err := c.walk(ctx, trace, steps, nil, hits)
	if err == nil {
		for key, n := range hits {
			if old := corpus[key]; len(old) == 0 || n < len(old) {
				corpus[key] = slices.Clone(report.Trace.Steps[:n])
			}
		}
	}
	return report, err
}

func hit(hits map[string]int, key string, n int) {
	if hits != nil && hits[key] == 0 {
		hits[key] = n
	}
}

// simplifyInputs tries shorter text values only. Keep the replay's rebound
// identities and never mutate the original recording or its input maps.
func simplifyInputs(t Trace, trial func(Trace) (Report, bool, error)) (Trace, error) {
	for i := range t.Steps {
		for _, key := range slices.Sorted(maps.Keys(t.Steps[i].Values)) {
			value, ok := t.Steps[i].Values[key].(string)
			if !ok || value == "" {
				continue
			}
			chars := []rune(value)
			for n := 0; n < len(chars); {
				candidate := Trace{Seed: t.Seed, Steps: slices.Clone(t.Steps)}
				values := maps.Clone(candidate.Steps[i].Values)
				values[key] = string(chars[:n])
				candidate.Steps[i].Values = values
				rep, keep, err := trial(candidate)
				if err != nil {
					return t, err
				}
				if keep {
					t = rep.Trace
					break
				}
				n = max(1, n*2)
			}
		}
	}
	return t, nil
}
