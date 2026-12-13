package tui

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi/kitty"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Clean makes server text safe to print in a terminal. Control characters
// (C0, DEL, C1), which include ESC and so every escape sequence, become
// U+FFFD, except that a tab becomes a space and a newline stays. U+0085 is
// a C1 control. U+10EEEE, which shows an image in some terminals, also
// becomes U+FFFD. The line and paragraph separators U+2028 and U+2029 become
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

// isControl reports whether r acts on the terminal: a control character, or
// the placeholder that shows an image (kitty.go).
func isControl(r rune) bool {
	return r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f || r == kitty.Placeholder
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
// An empty label of a block or markup stays empty: an id is never shown
// (spec 3); a link's empty label is filled with its cleaned kind. Ids, types
// and paths are left as they are, because they go back to the server; the
// app cleans them when it shows them.
func cleanPage(p *halyard.Page) *halyard.Page {
	out := page.Clone(p)
	out.Title = Line(out.Title)
	out.Props = cleanProps(out.Props)
	for i := range out.Blocks {
		b := &out.Blocks[i]
		b.Label = Line(b.Label)
		b.Marks = cleanMarks(b)
		b.Props = cleanProps(b.Props)
	}
	for i := range out.Markup {
		m := &out.Markup[i]
		m.Label = Line(m.Label)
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
		// A key never runs a vocabulary kind (spec 6.1.4).
		if !isKeyName(a.Key) || halyard.IsVocabularyKind(a.Kind) {
			a.Key = ""
		}
		a.Key = keyName(a.Key)
		if a.Key != "" && !sendable(a.Key) {
			a.Key = ""
		}
	}
	out.Warnings = cleanProblems(out.Warnings)
	return out
}

// cleanMarks returns the marks a client keeps for b (spec 3.1), with
// clean labels and offsets into the cleaned text: Clean removes bidi
// controls, so later code points move. A mark that covers only removed
// code points, or whose label cleans to nothing, is left out.
func cleanMarks(b *halyard.Block) halyard.MarkList {
	kept := halyard.Marks(b)
	if len(kept) == 0 {
		return nil
	}
	text, _ := b.Props["text"].(string)
	// at[i] is the cleaned offset of original code point i.
	at := make([]int, 0, len(text)+1)
	n := 0
	for _, r := range text {
		at = append(at, n)
		if !isBidiControl(r) {
			n++
		}
	}
	at = append(at, n)
	var out halyard.MarkList
	for _, mk := range kept {
		mk.Start, mk.End, mk.Label = at[mk.Start], at[mk.End], Line(mk.Label)
		if mk.End > mk.Start && mk.Label != "" {
			out = append(out, mk)
		}
	}
	return out
}

func cleanProblems(ps []halyard.Problem) []halyard.Problem {
	out := make([]halyard.Problem, len(ps))
	for i, p := range ps {
		out[i] = halyard.Problem{Code: Line(p.Code), Path: Line(p.Path), Subject: p.Subject, Detail: Clean(p.Detail)}
	}
	return out
}

// keyNames maps web key names (KeyboardEvent.key) to the names Bubble Tea
// gives the same keys.
var keyNames = map[string]string{
	"enter": "enter", "return": "enter", "delete": "delete", "del": "delete",
	"backspace": "backspace", "escape": "esc", "esc": "esc", "tab": "tab",
	"space": "space", " ": "space", "arrowup": "up", "arrowdown": "down",
	"arrowleft": "left", "arrowright": "right", "up": "up", "down": "down",
	"left": "left", "right": "right", "home": "home", "end": "end",
	"pageup": "pgup", "pagedown": "pgdown", "insert": "insert",
}

// keyName turns a key hint into the name Bubble Tea gives the key, so
// that hints written for the web bind in the terminal: named keys such as
// Enter, Delete and Escape become enter, delete and esc; a letter keeps
// its case; F1 to F12 become f1 to f12; modifiers Ctrl, Alt, Shift and Mod
// (Mod is ctrl: a terminal has no command key) become ctrl+, alt+ and
// shift+. A hint it cannot map is kept as it is.
func keyName(k string) string {
	if k == "" {
		return ""
	}
	parts := strings.Split(k, "+")
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = append(parts[:len(parts)-2], "+") // "Ctrl++"
	}
	last := parts[len(parts)-1]
	var mods []string
	for _, m := range parts[:len(parts)-1] {
		switch strings.ToLower(m) {
		case "mod", "ctrl", "control", "cmd", "meta":
			mods = append(mods, "ctrl")
		case "alt", "option":
			mods = append(mods, "alt")
		case "shift":
			mods = append(mods, "shift")
		default:
			return k
		}
	}
	name := last
	if n, ok := keyNames[strings.ToLower(last)]; ok {
		name = n
	} else if len(last) > 1 && (last[0] == 'F' || last[0] == 'f') {
		name = strings.ToLower(last)
	} else if len(mods) > 0 && len(last) == 1 {
		// Bubble Tea names ctrl+x and alt+x with a lower-case letter.
		name = strings.ToLower(last)
	}
	slices.Sort(mods)
	mods = slices.Compact(mods)
	// Bubble Tea's order is ctrl, alt, shift.
	order := map[string]int{"ctrl": 0, "alt": 1, "shift": 2}
	slices.SortFunc(mods, func(a, b string) int { return order[a] - order[b] })
	return strings.Join(append(mods, name), "+")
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
