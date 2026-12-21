package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExploreCLI(t *testing.T) {
	base := fixtureServer(t, nil)
	t.Setenv("HALYARD_TOKENS", "fixture-secret")
	dir := t.TempDir()
	trace := filepath.Join(dir, "recording.json")
	cov := filepath.Join(dir, "coverage.json")
	var out, stderr bytes.Buffer
	args := []string{"explore", "-path", fixtureCounter + "/explore", "-steps", "15", "-seed", "42", "-form-problems", "-stream", "-write", "-coverage", cov, "-trace", trace, base}
	if n := run(args, &out, &stderr); n != 0 {
		t.Fatal(n, stderr.String())
	}
	b, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("fixture-secret")) || bytes.Contains(b, []byte(base)) {
		t.Fatal("trace includes client configuration")
	}
	var rec recording
	if err = json.Unmarshal(b, &rec); err != nil || !rec.FormProblems || len(rec.Steps) != 15 || !strings.Contains(string(b), `"bump"`) {
		t.Fatal(err, string(b))
	}
	if b, err = os.ReadFile(cov); err != nil || !json.Valid(b) {
		t.Fatal("coverage", err)
	}
	if n := run([]string{"replay", trace, base}, &out, &stderr); n != 1 || !strings.Contains(stderr.String(), "disabled") {
		t.Fatal(n, stderr.String())
	}
	if n := run([]string{"replay", "-write", trace, fixtureServer(t, nil)}, &out, &stderr); n != 0 {
		t.Fatal(n, stderr.String())
	}
	if err = writeReport(trace, rec); !os.IsExist(err) {
		t.Fatal("expected exclusive creation", err)
	}
}

func TestExploreUsage(t *testing.T) {
	for _, args := range [][]string{{"explore"}, {"replay", "one"}, {"explore", "-steps", "-1", "url"}, {"explore", "-confirm", "url"}, {"explore", "-shrink", "file", "url"}} {
		var buf bytes.Buffer
		if code := run(args, &buf, &buf); code != 2 {
			t.Errorf("%v gave %d", args, code)
		}
	}
}

func TestCorpusCLI(t *testing.T) {
	t.Setenv("HALYARD_TOKENS", "fixture-secret")
	dir := t.TempDir()
	first, second := filepath.Join(dir, "first.json"), filepath.Join(dir, "second.json")
	var out bytes.Buffer
	for i, path := range []string{first, second} {
		args := []string{"explore", "-path", fixtureCounter + "/corpus", "-steps", "12", "-write", "-corpus-out", path}
		if i == 1 {
			args = append(args, "-corpus-in", first)
		}
		if code := run(append(args, fixtureServer(t, nil)), &out, &out); code != 0 {
			t.Fatal(code, out.String())
		}
		data, err := os.ReadFile(path)
		if err != nil || !json.Valid(data) || !bytes.Contains(data, []byte("bump")) || bytes.Contains(data, []byte("fixture-secret")) {
			t.Fatal(err, string(data))
		}
	}
}

func TestFeedbackCLI(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "sample")
	cov := filepath.Join(dir, "cov")
	trace := filepath.Join(dir, "trace")
	t.Setenv("FIRST", filepath.Join(dir, "first"))
	if err := os.WriteFile(script, []byte(`#!/bin/sh
if test -f "$FIRST"; then
 echo '["init","save:yes"]'
else
 touch "$FIRST"
 echo '["init"]'
fi
`), 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	args := []string{"explore", "-path", fixtureCounter + "/feedback", "-steps", "2", "-write", "-feedback", script, "-coverage", cov, "-trace", trace, fixtureServer(t, nil)}
	if n := run(args, &out, &out); n != 0 {
		t.Fatal(n, out.String())
	}
	data, err := os.ReadFile(cov)
	if err != nil || !bytes.Contains(data, []byte(`"save:yes": 1`)) || bytes.Contains(data, []byte(`"init"`)) {
		t.Fatal(err, string(data))
	}
	data, err = os.ReadFile(trace)
	if err != nil || bytes.Contains(data, []byte(script)) {
		t.Fatal(err, string(data))
	}

	if err := os.WriteFile(script, []byte("#!/bin/sh\necho null\n"), 0700); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if n := run(args, &out, &out); n != 1 || !strings.Contains(out.String(), "expected a feedback array") {
		t.Fatal(n, out.String())
	}
}

func TestConcurrentFormRequiresExplicitResetAndWrites(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "edits.json")
	if err := writeReport(trace, recording{Version: 1, Actors: 2, Concurrent: true}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"explore", "-concurrent-form", "save", "-write", "url"},
		{"explore", "-concurrent-form", "save", "-reset", "unused", "url"},
		{"replay", "-write", trace, "url"},
		{"replay", "-reset", "unused", trace, "url"},
	} {
		var out bytes.Buffer
		if run(args, &out, &out) == 0 || !strings.Contains(out.String(), "require -write and -reset") {
			t.Fatal(args, out.String())
		}
	}
}

func TestInvariantCLI(t *testing.T) {
	dir := t.TempDir()
	rules := filepath.Join(dir, "rules")
	trace := filepath.Join(dir, "trace")
	var out bytes.Buffer
	if run([]string{"explore", "-learn", rules, "-steps", "12", "-path", fixtureCounter + "/infer", "-trace", trace, fixtureServer(t, nil)}, &out, &out) != 0 {
		t.Fatal(out.String())
	}
	if run([]string{"replay", "-invariants", rules, trace, fixtureServer(t, nil)}, &out, &out) != 0 {
		t.Fatal(out.String())
	}
}

func TestRelationCLI(t *testing.T) {
	dir := t.TempDir()
	trace, plan := filepath.Join(dir, "recording"), filepath.Join(dir, "plan")
	if err := os.WriteFile(trace, []byte(`{"version":1,"actors":1,"caps":"nav@1","start":"`+fixtureNav+`","steps":[{"action":"finish","result":"stored"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plan, []byte(`{"path":"`+fixtureLive+`","rules":[{"kind":"refresh","action":"finish"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	base := fixtureServer(t, nil)
	if run([]string{"replay", "-write", "-relations", plan, trace, base}, &out, &out) == 0 {
		t.Fatal("missing reset")
	}
	out.Reset()
	// The navigation fixture has no mutable state.
	if run([]string{"replay", "-write", "-reset", "/usr/bin/true", "-relations", plan, trace, base}, &out, &out) != 0 || !strings.Contains(out.String(), "1 comparisons passed") {
		t.Fatal(out.String())
	}
}

func TestDirectedCLI(t *testing.T) {
	t.Setenv("HALYARD_TOKENS", "fixture-secret")
	dir := t.TempDir()
	path := fixtureCounter + "/target"
	roles := filepath.Join(dir, "roles.json")
	if err := writeReport(roles, []map[string]string{{"role": "editor", "action": "bump", "result": "stored", "path": path}}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	trace := filepath.Join(dir, "walk.json")
	if code := run([]string{"explore", "-write", "-roles", roles, "-target-action", "bump", "-target-path", path, "-follow-ids", "-path", path, "-steps", "1", "-trace", trace, fixtureServer(t, nil)}, &out, &out); code != 0 {
		t.Fatal(out.String())
	}
	var rec recording
	if err := rec.load(trace); err != nil || len(rec.Steps) != 1 || rec.Steps[0].Action != "bump" {
		t.Fatal(err, rec)
	}
}

func TestWalkStrategy(t *testing.T) {
	for _, strategy := range []string{"", "graph", "family", "adaptive", "unknown"} {
		var guide guidance
		fs := flag.NewFlagSet("explore", flag.ContinueOnError)
		guide.flags(fs)
		var args []string
		if strategy != "" {
			args = []string{"-strategy", strategy}
		}
		if err := fs.Parse(args); (err != nil) != (strategy == "unknown") {
			t.Fatal(strategy, err)
		}
		if guide.target.FamilyOnly != (strategy == "family") || guide.target.Adaptive != (strategy == "adaptive") {
			t.Fatal(strategy)
		}
	}
}

func TestJourneyCLI(t *testing.T) {
	dir := t.TempDir()
	checker := filepath.Join(dir, "check")
	if err := os.WriteFile(checker, []byte("#!/bin/sh\ngrep -q events || exit 2\necho '\"property\"'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "journey.json")
	var out bytes.Buffer
	t.Setenv("HALYARD_TOKENS", "fixture-secret")
	args := []string{"explore", "-path", fixtureCounter + "/native", "-steps", "3", "-write", "-journey", path, "-check-journey", checker, "-trace", filepath.Join(dir, "trace.json"), fixtureServer(t, nil)}
	if run(args, &out, &out) != 1 || !strings.Contains(out.String(), "journey property property failed") {
		t.Fatal(out.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("fixture-secret")) || !bytes.Contains(data, []byte(`"events"`)) {
		t.Fatal(err, string(data))
	}
}
