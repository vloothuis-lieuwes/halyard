package tui

import (
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// menuKeys are the letters a menu uses itself, so never accelerators.
var menuKeys = []string{"j", "k", "q"}

// pickAccels gives each item of an action menu a letter the client picks:
// its accelerator. An item with a server key, a danger item and a nested
// item get none. For each item in order it tries the first letters of
// the label's words, then any letter of the label, then a to z, and takes
// the first that is free. Free means not a menu key, not the one-letter
// server key of an item of the menu, and not picked before. The result
// depends only on the items, so the toolbar can repeat it.
func pickAccels(items []menuItem) {
	taken := map[byte]bool{}
	for _, k := range menuKeys {
		taken[k[0]] = true
	}
	for _, it := range items {
		if len(it.key) == 1 && isLower(it.key[0]) {
			taken[it.key[0]] = true
		}
	}
	for i := range items {
		it := &items[i]
		it.accel, it.accelAt = "", -1
		if it.key != "" || it.decline || it.nested {
			continue
		}
		c, at := pickOne(it.label, taken)
		if c == 0 {
			continue
		}
		taken[c] = true
		it.accel, it.accelAt = string(c), at
	}
}

// pickOne returns the first free letter for label and its rune index in
// label, or -1 when it is not in the label. It returns 0 when every
// letter is taken.
func pickOne(label string, taken map[byte]bool) (byte, int) {
	runes := []rune(label)
	lower := func(r rune) byte {
		if r < utf8.RuneSelf {
			b := byte(r)
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if isLower(b) {
				return b
			}
		}
		return 0
	}
	// First letters of words.
	start := true
	for i, r := range runes {
		if c := lower(r); c != 0 && start && !taken[c] {
			return c, i
		}
		start = r == ' ' || r == '-' || r == '/'
	}
	// Any letter of the label.
	for i, r := range runes {
		if c := lower(r); c != 0 && !taken[c] {
			return c, i
		}
	}
	for c := byte('a'); c <= 'z'; c++ {
		if !taken[c] {
			return c, -1
		}
	}
	return 0, -1
}

func isLower(b byte) bool { return b >= 'a' && b <= 'z' }

// accelLabel draws label cut to width cells, with the rune at index at
// underlined in the key style when it shows; style draws the rest. It
// reports whether the letter showed.
func accelLabel(label string, at, width int, style lipgloss.Style) (string, bool) {
	cut := ansi.Truncate(label, max(1, width), "…")
	runes := []rune(cut)
	full := []rune(label)
	// The letter shows when it is inside the cut text and not replaced
	// by the ellipsis.
	if at < 0 || at >= len(runes) || at >= len(full) || runes[at] != full[at] || (len(runes) < len(full) && at == len(runes)-1) {
		return style.Render(cut), false
	}
	key := Styles.Key.Underline(true)
	return style.Render(string(runes[:at])) + key.Render(string(runes[at])) + style.Render(string(runes[at+1:])), true
}

// hasAccels reports whether any item has an accelerator.
func hasAccels(items []menuItem) bool {
	for _, it := range items {
		if it.accel != "" {
			return true
		}
	}
	return false
}
