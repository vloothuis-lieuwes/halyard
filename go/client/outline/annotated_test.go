package outline

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"strings"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func TestAnnotated(t *testing.T) {
	cases := []struct {
		name    string
		opts    Options
		invalid bool
	}{
		{"annotated", Options{Ranges: true, Props: true}, false},
		{"invalid", Options{Ranges: true}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/" + tc.name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var p halyard.Page
			if err := json.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			got, err := Annotated(&p, tc.opts)
			var inv *page.InvalidPage
			if errors.As(err, &inv) != tc.invalid {
				t.Fatalf("err = %v, want invalid %v", err, tc.invalid)
			}
			golden := "testdata/" + tc.name + ".golden"
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("got\n%s\nwant\n%s", got, want)
			}
		})
	}
}

func TestEsc(t *testing.T) {
	for in, want := range map[string]string{
		"plain":       "plain",
		`a\b`:         `a\\b`,
		"\x1b[2J":     `\u{001B}[2J`,
		"x‮y":         `x\u{202E}y`,
		"line ":       `line\u{2028}`,
		"tab\there":   `tab\u{0009}here`,
		"\u0085c1":    `\u{0085}c1`,
		"ok é ünï 日本": "ok é ünï 日本",
	} {
		if got := esc(in); got != want {
			t.Errorf("esc(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCompactCutsOnRune(t *testing.T) {
	s := compact(map[string]any{"k": strings.Repeat("é", 300)})
	if !strings.HasSuffix(s, "…") || !strings.HasPrefix(s, `{"k":"é`) {
		t.Fatalf("compact = %q", s)
	}
	if strings.ContainsRune(strings.TrimSuffix(s, "…"), '�') {
		t.Fatalf("cut inside a rune: %q", s)
	}
}
