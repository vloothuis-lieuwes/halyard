package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

// Compare the same reader and path after both journeys. Ignore positions,
// versions and transport metadata, which can change on an equivalent write.
func runRelations(ctx context.Context, c explore.Config, t explore.Trace, file string, out io.Writer) error {
	var plan struct {
		Path  string             `json:"path"`
		Rules []explore.Relation `json:"rules"`
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &plan); err != nil {
		return err
	}
	if !h.ValidPath(plan.Path) {
		return errors.New("relations require a valid comparison path")
	}
	facts := func(ctx context.Context, _ explore.Event) (map[string]string, error) {
		p, err := c.Clients[0].Page(ctx, plan.Path)
		if err != nil {
			return nil, err
		}
		if p == nil || p.Path != plan.Path {
			return nil, errors.New("unexpected comparison page")
		}
		values := map[string]string{"title": p.Title, "subject": p.Subject, "lens": p.Lens}
		for i, b := range p.Blocks {
			raw, err := json.Marshal([]any{b.ID, b.Type, b.Label, b.Class, b.Props})
			if err != nil {
				return nil, err
			}
			values[fmt.Sprintf("block %d", i)] = string(raw)
		}
		for i, m := range p.Markup {
			raw, err := json.Marshal([]any{m.ID, m.Kind, m.Label, m.Start, m.End})
			if err != nil {
				return nil, err
			}
			values[fmt.Sprintf("markup %d", i)] = string(raw)
		}
		return values, nil
	}
	r, err := c.CheckRelations(ctx, t, plan.Rules, facts)
	fmt.Fprintf(out, "%d comparisons passed, %d diverged\n", r.Passed, r.Diverged)
	return err
}

func relationOptions(fs *flag.FlagSet, rec recording, write bool, reset string) error {
	if rec.Concurrent || !write || reset == "" {
		return errors.New("relations require a regular recording, -write and -reset")
	}
	var err error
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "relations", "reset", "write", "confirm", "invariants", "min-samples", "form-problems":
		default:
			err = fmt.Errorf("-%s cannot be combined with -relations", f.Name)
		}
	})
	return err
}
