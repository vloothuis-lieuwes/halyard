package main

import (
	"encoding/json"
	"os"
	"strconv"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

// Generate against an independent store. Chromium must reproduce the
// recorded moves through real controls on a fresh instance of the same app.
func TestBrowserJourney(t *testing.T) {
	srv, _ := serve(t)
	caps, err := manifest.NewCaps(h.NavCap, h.ManyCap, h.EditCap)
	if err != nil {
		t.Fatal(err)
	}
	c, err := explore.HTTP(t.Context(), srv.URL+"/halyard", caps, "")
	if err != nil {
		t.Fatal(err)
	}
	c.Write = true
	c.Allow = func(p *h.Page, s explore.Step) bool {
		if s.Action != "move" || s.Subject == "" {
			return false
		}
		for _, m := range p.Markup {
			if m.ID != s.Target {
				continue
			}
			inside := false
			for _, b := range p.Blocks {
				if b.ID == m.Start {
					inside = true
				}
				if b.ID == s.Subject {
					return !inside
				}
				if b.ID == m.End {
					inside = false
				}
			}
		}
		return false
	}
	seed := uint64(42)
	if raw := os.Getenv("HALYARD_BROWSER_SEED"); raw != "" {
		seed, err = strconv.ParseUint(raw, 10, 53)
		if err != nil {
			t.Fatal(err)
		}
	}
	report, err := c.Explore(t.Context(), seed, 8)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range report.Trace.Steps {
		if s.Result != h.Stored {
			t.Fatal(s)
		}
	}
	if path := os.Getenv("HALYARD_BROWSER_TRACE"); path != "" {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = json.NewEncoder(f).Encode(report.Trace); err != nil {
			t.Fatal(err)
		}
	}
}
