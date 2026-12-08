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

// dropComments removes closed HTML comments (<!-- ... -->) from Markdown:
// templates use them as writing hints, not text. Comments inside fenced
// code and code spans stay. An unclosed "<!--" is escaped, so it shows as
// text instead of hiding the rest as an HTML block. Runs of blank
// lines outside fenced code become one. It takes linear time.
func dropComments(s string) string {
	if !strings.Contains(s, "<!--") {
		return s
	}
	var out, run []string
	flush := func() {
		if len(run) == 0 {
			return
		}
		for _, l := range strings.Split(stripComments(strings.Join(run, "\n")), "\n") {
			blank := strings.TrimSpace(l) == ""
			if blank && len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
				continue
			}
			out = append(out, l)
		}
		run = run[:0]
	}
	var fence string // the open fence's marker, such as "```"
	for _, l := range strings.Split(s, "\n") {
		trim := strings.TrimSpace(l)
		switch {
		case fence != "":
			out = append(out, l)
			if strings.HasPrefix(trim, fence) && strings.Trim(trim, fence[:1]) == "" {
				fence = ""
			}
		case strings.HasPrefix(trim, "```") || strings.HasPrefix(trim, "~~~"):
			flush()
			out = append(out, l)
			fence = trim[:len(trim)-len(strings.TrimLeft(trim, trim[:1]))]
		default:
			run = append(run, l)
		}
	}
	flush()
	return strings.Join(out, "\n")
}

// stripComments removes closed HTML comments outside code spans and
// escapes an unclosed "<!--", so it shows as text. A code
// span opens at a backtick run and closes at the next run of the same
// length. Each run length keeps a cursor into its list of runs, so every
// run and every comment is scanned once.
func stripComments(s string) string {
	runs := map[int][]int{} // run length: start of each backtick run
	for i := 0; i < len(s); {
		if s[i] != '`' {
			i++
			continue
		}
		j := i
		for j < len(s) && s[j] == '`' {
			j++
		}
		runs[j-i] = append(runs[j-i], i)
		i = j
	}
	cursor := map[int]int{}
	unclosed := false // no "-->" follows
	var sb strings.Builder
	last := 0
	for i := 0; i < len(s); {
		switch {
		case s[i] == '\\':
			i += 2
		case s[i] == '`':
			j := i
			for j < len(s) && s[j] == '`' {
				j++
			}
			n, starts := j-i, runs[j-i]
			k := cursor[n]
			for k < len(starts) && starts[k] < j {
				k++
			}
			cursor[n] = k
			i = j
			if k < len(starts) {
				i = starts[k] + n
			}
		case strings.HasPrefix(s[i:], "<!--"):
			end := -1
			if !unclosed {
				end = strings.Index(s[i+4:], "-->")
				unclosed = end < 0
			}
			if unclosed {
				// Escaped, or it would hide the rest of the text as HTML.
				sb.WriteString(s[last:i])
				sb.WriteByte('\\')
				last = i
				i += 4
				break
			}
			sb.WriteString(s[last:i])
			i += 4 + end + 3
			last = i
		default:
			i++
		}
	}
	sb.WriteString(s[last:])
	return sb.String()
}

// RenderMarkdown draws Markdown text (spec 6.5.2) for the terminal. The
// text is cleaned first, so it holds no escape sequence. HTML comments are
// left out (dropComments); other raw HTML is shown
// as text with its tags removed, images as their alt text and address, and
// links as text and address. The output keeps only colour and style (SGR)
// sequences: hyperlinks (OSC 8) and every other sequence the renderer
// writes are removed. The text is bounded first (boundMarkdown). When rendering fails, it returns the cleaned text.
func RenderMarkdown(s string, width int) string {
	clean := dropComments(Clean(boundMarkdown(s)))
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
