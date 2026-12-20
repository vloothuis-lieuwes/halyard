package main

import (
	"errors"
	"flag"

	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

type guidance struct {
	target            explore.Guidance
	distances, roles  string
	learn, check      string
	modelIn, modelOut string
	samples           int
	rules             explore.Invariants
}

func (g *guidance) flags(fs *flag.FlagSet) {
	fs.StringVar(&g.roles, "roles", "", "check role rules from a JSON array")
	if fs.Name() == "explore" {
		fs.Func("strategy", "walk strategy: graph (default), family or adaptive", func(value string) error {
			if value != "graph" && value != "family" && value != "adaptive" {
				return errors.New("expected graph, family or adaptive")
			}
			g.target.FamilyOnly = value == "family"
			g.target.Adaptive = value == "adaptive"
			return nil
		})
		fs.StringVar(&g.target.Path, "target-path", "", "prefer known routes to this path")
		fs.StringVar(&g.target.Action, "target-action", "", "prefer this offered action")
		fs.BoolVar(&g.target.Follow, "follow-ids", false, "prefer identities from this actor's stored writes")
		fs.StringVar(&g.distances, "distances", "", "JSON execution ID distances to a code goal")
	}
	fs.StringVar(&g.modelIn, "model-in", "", "reuse an exploration graph")
	fs.StringVar(&g.modelOut, "model-out", "", "save the observed exploration graph")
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
	if err := g.loadTargets(c); err != nil {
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
