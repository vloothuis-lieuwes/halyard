package tui

import (
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// Clean makes server text safe to print in a terminal. Control characters
// (C0, DEL, C1), which include ESC and so every escape sequence, become
// U+FFFD, except that a tab becomes a space and a newline stays. U+0085 is
// a C1 control. The line and paragraph separators U+2028 and U+2029 become
// spaces. Bidi overrides, embeddings and isolates are removed, so text
// cannot appear reordered.
func Clean(s string) string {
	if isClean(s) {
		return s
	}
	var sb strings.Builder
	sb.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n':
			sb.WriteRune(r)
		case r == '\t' || r == 0x2028 || r == 0x2029:
			sb.WriteByte(' ')
		case isControl(r):
			sb.WriteRune(0xFFFD)
		case isBidiControl(r):
		default:
			sb.WriteRune(r)
		}
	}
	return sb.String()
}

// Line is [Clean] with newlines replaced by spaces, for one-line text.
func Line(s string) string {
	return strings.ReplaceAll(Clean(s), "\n", " ")
}

func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f
}

func isClean(s string) bool {
	for _, r := range s {
		if r != '\n' && isControl(r) || r == 0x2028 || r == 0x2029 || r == 0xFFFD || isBidiControl(r) {
			return false
		}
	}
	return true
}

func isBidiControl(r rune) bool {
	return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 || r == 0x200E || r == 0x200F || r == 0x061C
}

// cleanValue returns v with every string, including object keys, cleaned.
func cleanValue(v any) any {
	switch x := v.(type) {
	case string:
		return Clean(x)
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = cleanValue(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[Clean(k)] = cleanValue(e)
		}
		return out
	}
	return v
}

func cleanProps(p halyard.Props) halyard.Props {
	if p == nil {
		return nil
	}
	out, _ := cleanValue(map[string]any(p)).(map[string]any)
	return out
}

// cleanPage returns a copy of p with every string a user may see cleaned:
// titles, labels, props, action and form text, key hints, and problems.
// An empty label is filled with the cleaned name it falls back to (the id,
// or a link's kind), so Name() never returns raw server text. Ids, types
// and paths are left as they are, because they go back to the server; the
// app cleans them when it shows them.
func cleanPage(p *halyard.Page) *halyard.Page {
	out := halyard.Clone(p)
	out.Title = Line(out.Title)
	out.Props = cleanProps(out.Props)
	for i := range out.Blocks {
		b := &out.Blocks[i]
		b.Label = Line(b.Name())
		b.Props = cleanProps(b.Props)
	}
	for i := range out.Markup {
		m := &out.Markup[i]
		m.Label = Line(m.Name())
		m.Props = cleanProps(m.Props)
	}
	for i := range out.Links {
		l := &out.Links[i]
		l.Label = Line(l.Name())
		l.Props = cleanProps(l.Props)
	}
	for i := range out.Actions {
		a := &out.Actions[i]
		a.Label = Line(a.Label)
		a.Help = Clean(a.Help)
		if !isKeyName(a.Key) {
			a.Key = ""
		}
		// Forms are built from the action as sent and clean their own
		// text where they draw it (form.go).
	}
	out.Warnings = cleanProblems(out.Warnings)
	return out
}

func cleanProblems(ps []halyard.Problem) []halyard.Problem {
	out := make([]halyard.Problem, len(ps))
	for i, p := range ps {
		out[i] = halyard.Problem{Code: Line(p.Code), Path: Line(p.Path), Subject: p.Subject, Detail: Clean(p.Detail)}
	}
	return out
}

// isKeyName reports whether a key hint is a short key name of printable
// ASCII, such as "m" or "ctrl+m". Other hints are dropped.
func isKeyName(k string) bool {
	if k == "" || len(k) > 16 {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] <= ' ' || k[i] > '~' {
			return false
		}
	}
	return true
}
