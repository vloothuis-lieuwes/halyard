package main

import (
	"encoding/json"
	"errors"
	"flag"
	"os"

	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

// A recording describes the test, never its server, credentials, reset
// command or permission to write.
type recording struct {
	Version      int    `json:"version"`
	Start        string `json:"start"`
	Actors       int    `json:"actors"`
	Caps         string `json:"caps"`
	Fresh        bool   `json:"fresh,omitempty"`
	Concurrent   bool   `json:"concurrent,omitempty"`
	FormProblems bool   `json:"formProblems,omitempty"`
	Stream       bool   `json:"stream,omitempty"`
	explore.Trace
}

func readReport(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func (rec *recording) load(path string) error {
	if err := readReport(path, rec); err != nil {
		return err
	}
	if rec.Version != 1 {
		return errors.New("unsupported trace version")
	}
	return nil
}

func (rec *recording) configure(fs *flag.FlagSet, editAction string) error {
	if editAction != "" {
		rec.Concurrent = true
		explicitBudget := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "steps" || f.Name == "actors" && rec.Actors != 2 {
				explicitBudget = true
			}
		})
		if explicitBudget {
			return errors.New("concurrent forms use two actors and a fixed step count")
		}
		rec.Actors = 2
	}
	if rec.Actors < 1 || rec.Actors > 64 {
		return errors.New("expected 1 to 64 actors")
	}
	return nil
}

func writeReport(path string, v any) error {
	if path == "" {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	err = enc.Encode(v)
	return errors.Join(err, f.Close())
}

// loadModel restores the exploration graph separately from recorded steps.
func (g *guidance) loadModel(c *explore.Config) error {
	if g.modelIn != "" || g.modelOut != "" {
		c.Model = explore.Model{}
		if g.modelIn != "" {
			if err := readReport(g.modelIn, &c.Model); err != nil {
				return err
			}
			if c.Model == nil {
				return errors.New("expected an exploration graph")
			}
		}
	}
	return nil
}

func (g *guidance) save(c explore.Config) error {
	if err := writeReport(g.modelOut, c.Model); err != nil {
		return err
	}
	return writeReport(g.learn, g.rules)
}

func (g *guidance) loadTargets(c *explore.Config) error {
	c.Guide = g.target
	if c.Model == nil && (c.Guide.Path != "" || c.Guide.Action != "") {
		c.Model = explore.Model{}
	}
	if g.roles != "" {
		if err := readReport(g.roles, &c.Roles); err != nil {
			return err
		}
		if len(c.Roles) == 0 {
			return errors.New("empty roles file")
		}
	}
	if g.distances != "" {
		if err := readReport(g.distances, &c.Guide.Distance); err != nil {
			return err
		}
		if len(c.Guide.Distance) == 0 {
			return errors.New("empty distances file")
		}
	}
	return nil
}
