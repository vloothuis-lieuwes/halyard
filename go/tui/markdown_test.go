package tui

import (
	"strings"
	"testing"
	"time"
)

func TestRenderMarkdownKeepsOnlySGR(t *testing.T) {
	src := "# Title\n\n**bold** [link](https://e.com) ![pic](https://e.com/p.png)\n\n" +
		"<script>alert(1)</script>\n\nrefs &#x9b;2J &#x202e; &#x1b;[2J &#x2028; &#133;\n\nosc52 \x1b]52;c;aGk=\x07 csi \x1b[2J c1 \u009b2J bel \x07 bidi \u202e x"
	out := RenderMarkdown(src, 60)
	for i := 0; i < len(out); i++ {
		if out[i] == 0x1b {
			j := i + 1
			if j >= len(out) || out[j] != '[' {
				t.Fatalf("non-CSI escape at %d: %q", i, out[i:min(len(out), i+12)])
			}
			for j++; j < len(out) && (out[j] >= '0' && out[j] <= '9' || out[j] == ';' || out[j] == ':'); j++ {
			}
			if j >= len(out) || out[j] != 'm' {
				t.Fatalf("non-SGR CSI at %d: %q", i, out[i:min(len(out), j+1)])
			}
		} else if out[i] < 0x20 && out[i] != '\n' || out[i] == 0x7f {
			t.Fatalf("control byte %#x at %d", out[i], i)
		}
	}
	for _, bad := range []string{"\u202e", "\u009b", "<script>", "]8;"} {
		if strings.Contains(out, bad) {
			t.Fatalf("output holds %q", bad)
		}
	}
	plain := onlySGRStrip(out)
	for _, want := range []string{"Title", "bold", "link", "https://e.com", "pic", "https://e.com/p.png"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("output lacks %q: %q", want, plain)
		}
	}
}

func TestOnlySGRDropsOSC8(t *testing.T) {
	in := "a\x1b]8;;https://e.com\x1b\\b\x1b]8;;\x1b\\c\x1b[1md\x1b[0m\x1b[2Je\x1bMf"
	if got, want := onlySGR(in), "abc\x1b[1md\x1b[0mef"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// onlySGRStrip removes SGR sequences too, for text checks.
func onlySGRStrip(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			for i < len(s) && s[i] != 'm' {
				i++
			}
			continue
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func TestRenderMarkdownWorstCaseIsBounded(t *testing.T) {
	cases := map[string]string{
		"brackets": strings.Repeat("[", 1<<20) + strings.Repeat("](x)", 1<<18),
		"emphasis": strings.Repeat("*a _b ", 1<<18),
		"quotes":   strings.Repeat(">", 1<<20) + " x",
		"lines":    strings.Repeat("- x\n", 1<<18),
		"mixed":    strings.Repeat("> - 1. ", 1<<18) + "x",
		"indented": strings.Repeat(" ", 1<<20) + "x",
	}
	for name, src := range cases {
		start := time.Now()
		var p mdPreview
		out := p.render(src, 80)
		if d := time.Since(start); d > 2*time.Second {
			t.Errorf("%s: took %v", name, d)
		}
		if n := strings.Count(out, "\n"); n > mdPreviewLines {
			t.Errorf("%s: %d lines", name, n+1)
		}
		if len(out) > 64<<10 {
			t.Errorf("%s: %d bytes", name, len(out))
		}
	}
}
