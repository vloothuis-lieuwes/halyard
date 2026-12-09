package halyard

import (
	"strings"
	"unicode"
)

// MaxNotice is the longest notice in characters (spec 7.2).
const MaxNotice = 256

// CleanNotice prepares an outcome's notice for display, announcement or a
// log (spec 7.3 rule 19). It replaces control characters and bidi controls
// with spaces and cuts the text to MaxNotice characters.
func CleanNotice(s string) string {
	clean, _ := cleanText(s, MaxNotice)
	return clean
}

// cleanText replaces control characters, bidi controls and line and
// paragraph separators with spaces, and cuts the text to max code points.
// cut reports whether it cut.
func cleanText(s string, max int) (clean string, cut bool) {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == max {
			return b.String(), true
		}
		if unicode.IsControl(r) || isBidiControl(r) || r == '\u2028' || r == '\u2029' {
			r = ' '
		}
		b.WriteRune(r)
		n++
	}
	return b.String(), false
}

func isBidiControl(r rune) bool {
	return r == '‎' || r == '‏' || (r >= '‪' && r <= '‮') || (r >= '⁦' && r <= '⁩')
}

// NoticeOf returns the cleaned notice of a stored outcome, or "" for a
// refused outcome or none.
func NoticeOf(o *Outcome) string {
	if o == nil || o.Outcome != Stored {
		return ""
	}
	return CleanNotice(o.Notice)
}
