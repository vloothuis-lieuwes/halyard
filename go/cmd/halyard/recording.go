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

func (rec *recording) load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, rec); err != nil {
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
