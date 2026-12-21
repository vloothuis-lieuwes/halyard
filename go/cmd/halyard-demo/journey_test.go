package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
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

// Exercise form creation as a sequence so later dialogs cannot inherit
// input values from previously dismissed tasks.
func TestBrowserForms(t *testing.T) {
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
	c.Allow = func(_ *h.Page, s explore.Step) bool { return s.Action == "new" || s.Action == "add" }
	c.Generate = func(r *rand.Rand, _ *h.Page, f action.FormInput) (any, bool) {
		switch f.In.Name {
		case "title":
			return fmt.Sprintf("Résumé 🧪 %d", r.Uint32()), true
		case "priority":
			return []string{"high", "low"}[r.IntN(2)], true
		case "due":
			return fmt.Sprintf("2028-02-%02d", r.IntN(29)+1), true
		}
		return nil, false
	}
	report, err := c.Explore(t.Context(), 42, 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Trace.Steps) != 6 {
		t.Fatal(report.Trace)
	}
	for i, s := range report.Trace.Steps {
		if (i%2 == 0 && s.Action != "new") || (i%2 == 1 && (s.Action != "add" || s.Result != h.Stored)) {
			t.Fatal(s)
		}
	}
	if path := os.Getenv("HALYARD_FORM_TRACE"); path != "" {
		data, err := json.Marshal(report.Trace)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// Exercise form defaults, task navigation and a server-assigned focus ID.
func TestPortableJourney(t *testing.T) {
	srv, _ := serve(t)
	caps, err := manifest.NewCaps(h.NavCap, h.ManyCap, h.EditCap)
	if err != nil {
		t.Fatal(err)
	}
	c, err := explore.HTTP(t.Context(), srv.URL+"/halyard", caps, "")
	if err != nil {
		t.Fatal(err)
	}
	c.Write, c.RecordJourney = true, true
	c.Start = "/board"
	c.Allow = func(_ *h.Page, s explore.Step) bool { return s.Action == "new" || s.Action == "add" }
	c.Generate = func(r *rand.Rand, _ *h.Page, f action.FormInput) (any, bool) {
		switch f.In.Name {
		case "title":
			return fmt.Sprintf("Résumé %d", r.Uint32()), true
		case "priority":
			return "normal", true
		case "due":
			return "", true
		}
		return nil, false
	}
	seed := uint64(42)
	if raw := os.Getenv("HALYARD_JOURNEY_SEED"); raw != "" {
		seed, err = strconv.ParseUint(raw, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
	}
	rep, err := c.Explore(t.Context(), seed, 4)
	if err != nil {
		t.Fatal(err)
	}
	for i, e := range rep.Journey.Events {
		if i%2 == 1 && (e.Submit == nil || e.Step.Focus == "" || e.After.Path != "/board") {
			t.Fatalf("step %d: %+v", i, e.Step)
		}
	}
	writeJourney(t, os.Getenv("HALYARD_JOURNEY_OUT"), rep.Journey)
}

// A stable second seed covers interleaved navigation, stale reads, moves
// and stream snapshots in the general drivers, independently of form UI.
func TestPortableWalk(t *testing.T) {
	srv, _ := serve(t)
	caps, err := manifest.NewCaps(h.NavCap, h.ManyCap, h.EditCap)
	if err != nil {
		t.Fatal(err)
	}
	c, err := explore.HTTP(t.Context(), srv.URL+"/halyard", caps, "", "")
	if err != nil {
		t.Fatal(err)
	}
	c.Write, c.Stream, c.RecordJourney = true, true, true
	rep, err := c.Explore(t.Context(), 71, 65)
	if err != nil {
		t.Fatal(err)
	}
	writeJourney(t, os.Getenv("HALYARD_WALK_OUT"), rep.Journey)
}

func writeJourney(t *testing.T, path string, j *explore.Journey) {
	t.Helper()
	if path != "" {
		data, err := json.Marshal(j)
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
}
