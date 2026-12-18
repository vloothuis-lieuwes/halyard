package explore

import (
	"context"
	"errors"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

func TestConcurrentEdits(t *testing.T) {
	for _, mode := range []string{"overwrite", "refuse", "merge", "noop", "refuse after write"} {
		t.Run(mode, func(t *testing.T) {
			resets := 0
			version := "1"
			data := map[string]any{"name": "old", "status": "old"}
			f := fixture{page: func(path string) *h.Page {
				p := pageAt(path, pageAction("save", h.KindSubmit, ""))
				p.Position = version
				p.Actions[0].Form = "edit"
				for _, name := range []string{"name", "status"} {
					p.Blocks = append(p.Blocks, h.Block{ID: name, Label: name, Type: baseline.TypeInputV1, Props: h.Props{"name": name, "input": "text", "value": data[name]}})
				}
				p.Markup = []h.Markup{{ID: "edit", Label: "Edit", Kind: baseline.TypeFormV1, Start: "name", End: "status"}}
				return p
			}, submit: func(s *h.Submit) *h.Outcome {
				stale := s.Position != version
				if mode != "noop" && !(stale && mode == "refuse") {
					for name, v := range s.Values {
						if mode != "merge" || v != "old" {
							data[name] = v
						}
					}
					version = "2"
				}
				if stale && strings.HasPrefix(mode, "refuse") {
					return &h.Outcome{Outcome: h.Refused, Refused: []h.Problem{{Code: h.CodeStale}}}
				}
				return &h.Outcome{Outcome: h.Stored}
			}}
			c := config(f)
			c.Clients = append(c.Clients, f)
			c.Write = true
			c.Generate = func(_ *rand.Rand, _ *h.Page, f action.FormInput) (any, bool) { return "private-" + f.In.Name, true }
			trace, err := c.EditTrace(t.Context(), 42, "save")
			if err != nil {
				t.Fatal(err)
			}
			again, err := c.EditTrace(t.Context(), 42, "save")
			if err != nil || !reflect.DeepEqual(trace, again) {
				t.Fatal(err, again)
			}
			if _, err = c.CheckEdits(t.Context(), trace); err == nil {
				t.Fatal("missing reset")
			}
			c.Reset = func(context.Context) error {
				resets++
				version = "1"
				data = map[string]any{"name": "old", "status": "old"}
				return nil
			}
			reports, err := c.CheckEdits(t.Context(), trace)
			if mode == "noop" {
				if !errors.Is(err, ErrDiverged) || reports[0].Failure != "" {
					t.Fatal(err, reports)
				}
				return
			}
			if resets != 2 || len(reports[0].Trace.Steps) != 3 || len(reports[1].Trace.Steps) != 2 {
				t.Fatal(err, reports)
			}
			if mode == "overwrite" || mode == "refuse after write" {
				if !errors.Is(err, ErrDifference) || strings.Contains(err.Error(), "private") || reports[1].Failure == "" {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			c.Write = false
			if _, err = c.EditTrace(t.Context(), 1, "save"); err == nil {
				t.Fatal("writes disabled")
			}
		})
	}
}
