package explore_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

// TestAtlasRelations creates new tasks in a disposable Atlas demo. A title
// edit must preserve links added by another editor, or be refused as stale.
func TestAtlasRelations(t *testing.T) {
	base := os.Getenv("HALYARD_DISPOSABLE_ATLAS")
	if base == "" {
		t.Skip("requires a disposable Atlas demo")
	}
	ctx := t.Context()
	caps, _ := manifest.NewCaps(h.NavCap)
	cfg, err := explore.HTTP(ctx, base, caps, "", "")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Write = true
	cfg.Start = "/s/projecten/form/create_projecten_taak?after_create=open"
	form, err := cfg.Clients[0].Page(ctx, cfg.Start)
	if err != nil {
		t.Fatal(err)
	}
	res, err := action.NewResolver(form)
	if err != nil {
		t.Fatal(err)
	}
	inputs, _ := res.Form("form:save")
	var links []string
	for _, f := range inputs {
		if f.In.Name == "r+:gaat_over" {
			choices, err := cfg.Clients[0].Page(ctx, f.In.Source)
			if err != nil {
				t.Fatal(err)
			}
			for _, b := range choices.Blocks {
				if b.Label != "" {
					links = append(links, b.ID)
				}
			}
		}
	}
	if len(links) < 2 {
		t.Fatal("need two gaat_over choices")
	}
	save := func(actor int, values map[string]any) explore.Step {
		return explore.Step{Actor: actor, Action: "save", Subject: "form:save", Values: values, Result: h.Stored}
	}
	for _, scenario := range []struct {
		name    string
		refresh bool
	}{{"refreshed", true}, {"concurrent", false}} {
		t.Run(scenario.name, func(t *testing.T) {
			fresh := scenario.refresh
			c := cfg
			create := save(0, map[string]any{"p:titel": "Relation test " + t.Name(), "r+:gaat_over": links[0]})
			rep, err := c.Replay(ctx, explore.Trace{Steps: []explore.Step{create}})
			if err != nil {
				t.Fatal(err)
			}
			_, id, ok := strings.Cut(rep.Trace.Steps[0].Choice, ":")
			if !ok || id == "" {
				t.Fatal("missing created task ID")
			}
			c.Start = "/s/projecten/form/edit_projecten_taak/" + id
			steps := []explore.Step{save(0, map[string]any{"r+:gaat_over": links[1]})}
			if fresh {
				steps = append(steps, explore.Step{Actor: 1, Op: "refresh"})
			}
			rename := save(1, map[string]any{"p:titel": "Renamed"})
			rename.Result = "" // An older form may legitimately be refused.
			steps = append(steps, rename)
			c.Properties = func() []explore.Property {
				return []explore.Property{{Name: "preserve concurrent links", Check: checkLinks(t, c.Start, links[:2], fresh)}}
			}
			if _, err = c.Replay(ctx, explore.Trace{Steps: steps}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func checkLinks(t *testing.T, path string, links []string, fresh bool) func(context.Context, explore.Event) error {
	return func(ctx context.Context, e explore.Event) error {
		p, err := e.Client.Page(ctx, path)
		if err != nil {
			return err
		}
		resolver, err := action.NewResolver(p)
		if err != nil {
			return err
		}
		values, err := resolver.FormValues("form:save", nil)
		if err != nil {
			return err
		}
		got, _ := values["r:gaat_over"].([]string)
		t.Logf("actor %d %s%s returned %s, %d link(s)", e.Step.Actor, e.Step.Action, e.Step.Op, e.Step.Result, len(got))
		for i, want := range links {
			if !slices.Contains(got, want) {
				return fmt.Errorf("lost link %d after %s", i+1, e.Step.Result)
			}
		}
		if e.Step.Actor == 1 && e.Step.Action == "save" {
			if e.Step.Result == "refused/stale" && !fresh {
				return nil
			}
			if e.Step.Result != h.Stored || values["p:titel"] != "Renamed" {
				return fmt.Errorf("rename failed: %s", e.Step.Result)
			}
		}
		return nil
	}
}
