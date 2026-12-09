package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// TestPlaceholder shows a cleaned placeholder in empty inputs and never
// sends it as the value (spec 6.5).
func TestPlaceholder(t *testing.T) {
	for _, typ := range []string{"text", "longtext", "number", "date"} {
		fd := newField(inputOf("L", baseline.InputV1{Name: "n", Input: typ, Placeholder: "Beschrijving:" + evil}), 80)
		got := drawField(fd, false)
		if !strings.Contains(ansi.Strip(got), "Beschrijving:") {
			t.Errorf("%s: no placeholder in %q", typ, got)
		}
		if strings.Contains(got, "\x1b]") || strings.Contains(got, "\x1b[2J") || strings.ContainsAny(got, "\x07\u009b\u202e\u2028") {
			t.Errorf("%s: control characters in %q", typ, got)
		}
		if v, _ := fd.value(false); v != "" && v != nil {
			t.Errorf("%s: value %q, want empty", typ, v)
		}
	}
	ro := newField(inputOf("L", baseline.InputV1{Name: "n", Input: "text", Readonly: true, Placeholder: "P"}), 80)
	if strings.Contains(ansi.Strip(drawField(ro, false)), "P") {
		t.Error("read-only input shows its placeholder")
	}
}
