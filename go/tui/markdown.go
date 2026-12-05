package tui

import (
	"strings"
	"unicode/utf8"

	"charm.land/glamour/v2"
	"charm.land/glamour/v2/styles"
)

// mdPreviewLines is the most lines a Markdown preview shows.
const mdPreviewLines = 10

// mdMaxSource is the most bytes of Markdown rendered. The preview shows at
// most mdPreviewLines lines, so more text would only cost time.
const mdMaxSource = 16 << 10

// mdMaxLines is the most source lines rendered.
const mdMaxLines = 200

// mdMaxPrefix is the longest nesting prefix (quote markers, list markers
// and indentation) kept on a line. Render time grows with nesting depth,
// so deeper nesting is cut back to this.
const mdMaxPrefix = 16

// boundMarkdown cuts s to mdMaxSource bytes and mdMaxLines lines, and the
// nesting prefix of each line to mdMaxPrefix bytes.
func boundMarkdown(s string) string {
	if len(s) > mdMaxSource {
		s = strings.ToValidUTF8(s[:mdMaxSource], "")
	}
	lines := strings.SplitN(s, "\n", mdMaxLines+1)
	if len(lines) > mdMaxLines {
		lines = lines[:mdMaxLines]
	}
	for i, l := range lines {
		n := 0
		for n < len(l) && strings.IndexByte(" \t>-*+.)0123456789", l[n]) >= 0 {
			n++
		}
		if n > mdMaxPrefix {
			lines[i] = l[:mdMaxPrefix] + l[n:]
		}
	}
	return strings.Join(lines, "\n")
}

// RenderMarkdown draws Markdown text (spec 6.5.2) for the terminal. The
// text is cleaned first, so it holds no escape sequence. Raw HTML is shown
// as text with its tags removed, images as their alt text and address, and
// links as text and address. The output keeps only colour and style (SGR)
// sequences: hyperlinks (OSC 8) and every other sequence the renderer
// writes are removed. The text is bounded first (boundMarkdown). When rendering fails, it returns the cleaned text.
func RenderMarkdown(s string, width int) string {
	clean := Clean(boundMarkdown(s))
	r, err := glamour.NewTermRenderer(
		glamour.WithStandardStyle(styles.DarkStyle),
		glamour.WithWordWrap(max(20, width)),
	)
	if err != nil {
		return clean
	}
	out, err := r.Render(clean)
	if err != nil {
		return clean
	}
	return strings.Trim(onlySGR(out), "\n")
}

// onlySGR removes every escape sequence from s except SGR (CSI ... m),
// Outside them it applies the rune rules of [Clean].
func onlySGR(s string) string {
	var sb strings.Builder
	sb.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == 0x1b && i+1 < len(s) && s[i+1] == '[':
			j := i + 2
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';' || s[j] == ':') {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				sb.WriteString(s[i : j+1])
				i = j
				continue
			}
			// Another CSI: skip to its final byte.
			for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
				j++
			}
			i = j
		case c == 0x1b && i+1 < len(s) && (s[i+1] == ']' || s[i+1] == 'P' || s[i+1] == '_' || s[i+1] == '^' || s[i+1] == 'X'):
			// OSC, DCS, APC, PM or SOS: skip to BEL or ST.
			j := i + 2
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j
		case c == 0x1b:
			i++ // Two-byte escape: drop both.
		default:
			// Character references (&#x9b;, &#x202e;) decode to control
			// characters after Clean, so filter runes here too.
			r, size := utf8.DecodeRuneInString(s[i:])
			i += size - 1
			switch {
			case r == '\n':
				sb.WriteRune(r)
			case r == 0x2028 || r == 0x2029:
				sb.WriteByte(' ')
			case r == utf8.RuneError && size == 1, isControl(r):
				sb.WriteRune(0xFFFD)
			case isBidiControl(r):
			default:
				sb.WriteRune(r)
			}
		}
	}
	return sb.String()
}

// mdPreview is a cached preview of a Markdown field.
type mdPreview struct {
	src   string
	width int
	out   string
}

func (p *mdPreview) render(src string, width int) string {
	if p.src != src || p.width != width || p.out == "" {
		out := RenderMarkdown(src, width)
		if lines := strings.Split(out, "\n"); len(lines) > mdPreviewLines {
			out = strings.Join(lines[:mdPreviewLines], "\n") + "\n" + Styles.Dim.Render("\u2026")
		}
		p.src, p.width, p.out = src, width, out
	}
	return p.out
}
