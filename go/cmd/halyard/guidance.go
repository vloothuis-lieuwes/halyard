package main

import (
	"errors"
	"flag"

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

func (g *guidance) configure(c *explore.Config, rec recording) error {
	c.Start, c.Fresh, c.Stream = rec.Start, rec.Fresh, rec.Stream
	if g.samples < 1 || g.learn != "" && g.check != "" {
		return errors.New("use a positive sample threshold and separate training and checking runs")
	}
	if err := g.loadModel(c); err != nil {
		return err
	}
	var checks []explore.Property
	if rec.FormProblems {
		checks = append(checks, explore.FormProblems())
	}
	if g.learn != "" {
		g.rules = explore.Invariants{}
		checks = append(checks, g.rules.Learn())
	}
	if g.check != "" {
		if err := readReport(g.check, &g.rules); err != nil {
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
