package explore_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

// TestAtlas exercises the patched Rela Sail Atlas demo without hard-coded
// record IDs. It creates a new task. Use only a disposable demo database.
func TestAtlas(t *testing.T) {
	base := os.Getenv("HALYARD_DISPOSABLE_ATLAS")
	if base == "" {
		t.Skip("set HALYARD_DISPOSABLE_ATLAS to a disposable Sail API")
	}
	ctx := t.Context()
	caps, _ := manifest.NewCaps(h.NavCap, h.ManyCap, h.EditCap)
	c, err := explore.HTTP(ctx, base, caps, "", "")
	if err != nil {
		t.Fatal(err)
	}
	c.Write, c.Fresh, c.Stream = true, true, true
	const title = "Halyard test – calendar 🌊"
	c.Start = "/s/projecten/form/create_projecten_taak?after_create=open"
	c.Allow = func(_ *h.Page, s explore.Step) bool { return s.Action == "save" }
	c.Generate = func(_ *rand.Rand, _ *h.Page, f action.FormInput) (any, bool) {
		if f.In.Name == "p:titel" {
			return title, true
		}
		return action.InitialValue(f.In), true
	}
	var task string
	c.Properties = func() []explore.Property {
		return []explore.Property{{Name: "new task opens with its title", Check: func(_ context.Context, e explore.Event) error {
			if e.Step.Result != h.Stored || e.After.Title != title || !strings.HasPrefix(e.After.Path, "/s/projecten/entity/projecten.taak/") {
				return fmt.Errorf("save returned %s on %s", e.Step.Result, e.After.Path)
			}
			task = e.After.Path
			return nil
		}}}
	}
	if _, err = c.Explore(ctx, 42, 1); err != nil {
		t.Fatal(err)
	}
	richCaps, _ := manifest.NewCaps(h.NavCap, "halyard-components.item@1")
	rich, err := explore.HTTP(ctx, base, richCaps)
	if err != nil {
		t.Fatal(err)
	}
	c.Start, c.Allow = task, nil
	c.Properties = func() []explore.Property {
		// An independent model. Actors start from the same version. Changing
		// priority must not overwrite the other actor's status.
		model := map[string]string{"status": "todo", "prioriteit": ""}
		return []explore.Property{{Name: "task fields agree across views", Check: func(ctx context.Context, e explore.Event) error {
			if e.Step.Result == h.Stored {
				model[e.Step.Change] = e.Step.Values[e.Step.Change].(string)
			}
			if e.Step.Op == "stream" {
				res, err := action.NewResolver(e.After)
				if err != nil {
					return err
				}
				got, err := res.FormValues("form:props:s0", nil)
				if err != nil || got["prioriteit"] != model["prioriteit"] {
					return fmt.Errorf("stream did not converge: %v", err)
				}
			}
			for _, cl := range []explore.Config{c, rich} {
				p, err := cl.Clients[0].Page(ctx, task)
				if err != nil {
					return err
				}
				resolver, err := action.NewResolver(p)
				if err != nil {
					return err
				}
				got, err := resolver.FormValues("form:props:s0", nil)
				if err != nil {
					return err
				}
				for name, want := range model {
					if got[name] != want {
						return fmt.Errorf("%s = %v, want %q", name, got[name], want)
					}
				}
			}
			return nil
		}}}
	}
	edit := func(actor int, field, value, result string) explore.Step {
		return explore.Step{Actor: actor, Action: "save:s0", Subject: "form:props:s0", Change: field, Values: map[string]any{field: value}, Result: result}
	}
	_, err = c.Replay(ctx, explore.Trace{Steps: []explore.Step{
		edit(0, "status", "bezig", h.Stored),
		edit(1, "prioriteit", "hoog", h.Stored),
		edit(0, "prioriteit", "laag", "refused/stale"),
		{Actor: 0, Op: "stream"},
	}})
	if err != nil {
		t.Fatal(err)
	}
}
