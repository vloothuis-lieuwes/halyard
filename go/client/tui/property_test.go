package tui

import (
	"math/rand/v2"
	"strings"
	"testing"
)

var mdAtoms = []string{
	"# ", "> ", "- ", "1. ", "  ", "\n", "\n\n", "**", "*", "_", "`", "```", "~~",
	"[", "](", ")", "![", "<", ">", "<script>", "<img src=x onerror=a>", "&", "&#x9b;",
	"&#x202e;", "&#x1b;", "&#133;", "&#x2028;", "&#0;", "&amp;", "|", "---",
	"https://e.example/p", "javascript:x", "a", "word ", "\x1b", "\x1b[2J", "\x1b]8;;x\x07",
	"\x1b]52;c;aGk=\x07", "\x07", "\x7f", "\u0085", "\u009b", " ", "‮", "⁦",
	"\t", "\r", "\x00", string([]byte{0xff}), "日", "\U0001f600",
}

func mdHostile(r *rand.Rand, n int) string {
	var sb strings.Builder
	for range r.IntN(n + 1) {
		sb.WriteString(mdAtoms[r.IntN(len(mdAtoms))])
	}
	return sb.String()
}

// checkTerminalSafe fails when out holds an escape sequence other than SGR,
// a control character other than newline, a line separator or a bidi
// control.
func checkTerminalSafe(t *testing.T, in, out string) {
	t.Helper()
	for i := 0; i < len(out); i++ {
		if out[i] != 0x1b {
			continue
		}
		j := i + 1
		if j >= len(out) || out[j] != '[' {
			t.Fatalf("input %q: non-CSI escape in %q", in, out)
		}
		for j++; j < len(out) && (out[j] >= '0' && out[j] <= '9' || out[j] == ';' || out[j] == ':'); j++ {
		}
		if j >= len(out) || out[j] != 'm' {
			t.Fatalf("input %q: non-SGR CSI in %q", in, out)
		}
		i = j
	}
	for _, r := range out {
		if r == 0x1b || r == '\n' {
			continue
		}
		if isControl(r) || isBidiControl(r) || r == 0x2028 || r == 0x2029 {
			t.Fatalf("input %q: output holds %U: %q", in, r, out)
		}
	}
}

func checkClean(t *testing.T, s string) {
	t.Helper()
	out := Clean(s)
	for _, r := range out {
		if r != '\n' && isControl(r) || isBidiControl(r) || r == 0x2028 || r == 0x2029 {
			t.Fatalf("Clean(%q) holds %U", s, r)
		}
	}
	if Clean(out) != out {
		t.Fatalf("Clean is not idempotent on %q", s)
	}
	if strings.Contains(Line(s), "\n") {
		t.Fatalf("Line(%q) holds a newline", s)
	}
}

func TestPropertyClean(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for range 20000 {
		checkClean(t, mdHostile(r, 40))
	}
}

func FuzzClean(f *testing.F) {
	for _, s := range []string{"ok", "\x1b[2J", "\u009b2J", "a‮b", string([]byte{0xff})} {
		f.Add(s)
	}
	f.Fuzz(checkClean)
}

func TestPropertyRenderMarkdownIsTerminalSafe(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for range 2000 {
		in := mdHostile(r, 40)
		checkTerminalSafe(t, in, RenderMarkdown(in, 60))
	}
}

func FuzzRenderMarkdown(f *testing.F) {
	for _, s := range []string{"# t", "[a](javascript:x)", "&#x9b;2J", "<script>x</script>", "> > > x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { checkTerminalSafe(t, s, RenderMarkdown(s, 60)) })
}

func TestPropertyOnlySGR(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	for range 20000 {
		in := mdHostile(r, 30)
		checkTerminalSafe(t, in, onlySGR(in))
	}
}
