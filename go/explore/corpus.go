package explore

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
)

// Corpus stores the shortest successful prefix for each action/result,
// applicable property or code ID. Use one corpus per fixture and build.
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
	prefix, err := corpus.choose(seed, steps, c.Feedback != nil)
	if err != nil {
		return Report{}, err
	}
	if len(c.Guide.Distance) > 0 {
		if c.Feedback == nil {
			return Report{}, errors.New("directed code search requires feedback")
		}
		if near, err := corpus.closest(c.Guide.Distance, seed, steps); err != nil {
			return Report{}, err
		} else if len(near) > 0 {
			prefix = near
		}
	}
	trace := Trace{Seed: seed, Steps: prefix}
	hits := map[string]int{}
	report, err := c.walk(ctx, trace, steps, nil, hits)
	if err == nil {
		prefixes := map[int][]Step{}
		for key, n := range hits {
			if old := corpus[key]; len(old) == 0 || n < len(old) {
				if prefixes[n] == nil {
					prefixes[n] = slices.Clone(report.Trace.Steps[:n])
				}
				corpus[key] = prefixes[n]
			}
		}
	}
	return report, err
}

func (corpus Corpus) choose(seed uint64, steps int, feedback bool) ([]Step, error) {
	var eligible, code []string
	for key, prefix := range corpus {
		if len(prefix) == 0 || len(prefix) >= steps {
			continue
		}
		if strings.HasPrefix(key, "code/") {
			if feedback {
				code = append(code, key)
			}
		} else {
			eligible = append(eligible, key)
		}
	}
	rng := rand.New(rand.NewPCG(seed, 1))
	// A single action may execute thousands of ranges. Give code and UI
	// equal chances and count each identical code prefix only once.
	if len(code) > 0 && (len(eligible) == 0 || rng.IntN(2) == 0) {
		slices.Sort(code)
		eligible = nil
		seen := map[[32]byte]bool{}
		for _, key := range code {
			data, err := json.Marshal(corpus[key])
			if err != nil {
				return nil, err
			}
			id := sha256.Sum256(data)
			if !seen[id] {
				eligible = append(eligible, key)
				seen[id] = true
			}
		}
	} else {
		slices.Sort(eligible)
	}
	if len(eligible) == 0 {
		return nil, nil
	}
	return corpus[eligible[rng.IntN(len(eligible))]], nil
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
