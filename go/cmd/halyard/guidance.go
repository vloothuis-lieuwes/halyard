package main

import (
	"encoding/json"
	"errors"
	"flag"
	"os"

	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

type guidance struct {
	learn, check      string
	modelIn, modelOut string
	samples           int
	rules             explore.Invariants
}

func (g *guidance) flags(fs *flag.FlagSet) {
	fs.StringVar(&g.modelIn, "model-in", "", "reuse an exploration graph")
	fs.StringVar(&g.modelOut, "model-out", "", "explore untried interactions and save the graph")
	fs.StringVar(&g.learn, "learn", "", "write candidate invariants after a successful training run")
	fs.StringVar(&g.check, "invariants", "", "check a frozen invariant file")
	fs.IntVar(&g.samples, "min-samples", 3, "minimum matching observations to enforce an invariant")
}
func (g *guidance) configure(c *explore.Config, problems bool) error {
	if g.samples < 1 || g.learn != "" && g.check != "" {
		return errors.New("use a positive sample threshold and separate training and checking runs")
	}
	if g.modelIn != "" || g.modelOut != "" {
		c.Model = explore.Model{}
		if g.modelIn != "" {
			data, err := os.ReadFile(g.modelIn)
			if err != nil {
				return err
			}
			if err = json.Unmarshal(data, &c.Model); err != nil {
				return err
			}
			if c.Model == nil {
				return errors.New("expected an exploration graph")
			}
		}
	}
	var checks []explore.Property
	if problems {
		checks = append(checks, explore.FormProblems())
	}
	if g.learn != "" {
		g.rules = explore.Invariants{}
		checks = append(checks, g.rules.Learn())
	}
	if g.check != "" {
		data, err := os.ReadFile(g.check)
		if err != nil {
			return err
		}
		if err = json.Unmarshal(data, &g.rules); err != nil {
			return err
		}
		if len(g.rules) == 0 {
			return errors.New("empty invariant file")
		}
		checks = append(checks, g.rules.Check(g.samples))
	}
	if len(checks) > 0 {
		c.Properties = func() []explore.Property { return checks }
	}
	return nil
}
