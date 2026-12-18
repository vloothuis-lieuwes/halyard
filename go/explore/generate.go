package explore

import (
	"context"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

func (r *run) values(ctx context.Context, a *actor, p *h.Page, res *action.Resolver, o offer, s *Step, only string) (map[string]any, bool, error) {
	inputs, _ := res.Form(o.action.Form)
	typed := map[string]any{}
	for _, f := range inputs {
		in := f.In
		if in.Readonly || only != "" && in.Name != only {
			continue
		}
		if r.Generate != nil {
			if v, ok := r.Generate(r.rng, p, f); ok {
				typed[in.Name] = v
				continue
			}
		}
		if only == "" && !in.Required && r.rng.IntN(3) == 0 {
			continue
		}
		if in.Input == action.InputRelation {
			if path, ok := action.RelationPath(in.Source, ""); ok {
				choices, err := r.lookup(ctx, a, path)
				if err != nil {
					s.Lookup = in.Name
					return nil, false, err
				}
				var ids []string
				for _, b := range choices.Blocks {
					if b.Label != "" && b.ID != in.Value {
						ids = append(ids, b.ID)
					}
				}
				if len(ids) > 0 {
					if preferred := a.links.choices(ids); len(preferred) > 0 {
						ids = preferred
					}
					typed[in.Name] = ids[r.rng.IntN(len(ids))]
				}
			}
			continue
		}
		if v, ok := sample(r.rng, in); ok {
			typed[in.Name] = v
		}
	}
	values, err := prepare(res, o, typed)
	if err == nil && action.IsQueryForm(o.action) {
		_, err = res.Query(o.action, values)
	}
	return typed, err == nil, nil
}

// Leave unsynthesizable fields at their initial value. The resolver rejects
// missing required values and unchanged autosaves before anything is sent.
func sample(r *rand.Rand, in baseline.InputV1) (any, bool) {
	switch in.Input {
	case action.InputFile:
		return nil, false
	case action.InputBoolean:
		return in.Required || in.Value != "true", true
	case "choice", action.InputMultichoice:
		var ids []string
		for _, c := range in.Choices {
			if c.Value != "" && c.Value != in.Value {
				ids = append(ids, c.Value)
			}
		}
		if len(ids) == 0 {
			return nil, false
		}
		if in.Input == action.InputMultichoice {
			r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
			return ids[:1+r.IntN(len(ids))], true
		}
		return ids[r.IntN(len(ids))], true
	case "date":
		return []string{"2024-02-29", "2030-01-01", "2026-12-31"}[r.IntN(3)], true
	case "number":
		low, _ := strconv.ParseFloat(in.Min, 64)
		high, err := strconv.ParseFloat(in.Max, 64)
		step, _ := strconv.ParseFloat(in.Step, 64)
		if step <= 0 {
			step = 1
		}
		if err == nil && in.Min == "" && high < 0 {
			low = high
		}
		v := low + float64(r.IntN(10))*step
		if err == nil && v > high {
			v = low
		}
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		if in.MinLength > 4096 {
			return nil, false
		}
		ss := []string{"a", "Halyard " + strconv.Itoa(r.IntN(10000)), "café 🌊", "0", "A & B"}
		if !in.Required {
			ss = append(ss, "")
		}
		if in.Input == "longtext" {
			ss = append(ss, "# Title\n\nTwo lines.")
		}
		for _, i := range r.Perm(len(ss)) {
			v := []rune(ss[i])
			if in.MaxLength > 0 && int64(len(v)) > in.MaxLength {
				v = v[:in.MaxLength]
			}
			s := string(v) + strings.Repeat("x", max(0, int(in.MinLength)-len(v)))
			if in.Pattern != "" {
				if ok, _ := regexp.MatchString("^(?:"+in.Pattern+")$", s); !ok {
					continue
				}
			}
			if s != in.Value {
				return s, true
			}
		}
	}
	return nil, false
}

func (r *run) lookup(ctx context.Context, a *actor, path string) (*h.Page, error) {
	p, err := a.client.Page(ctx, path)
	if err == nil {
		err = r.validate(p, path)
	}
	return p, err
}
