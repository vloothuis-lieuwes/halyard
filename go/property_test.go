package halyard

import (
	"math/rand/v2"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

// hostileAtoms are the pieces random hostile strings are built from: path
// separators, scheme and authority markers, percent escapes, C0 and C1
// controls, line separators and bidi controls.
var hostileAtoms = []string{
	"/", "//", "\\", "/\\", ":", "@", "?", "#", "%", "%2F", "%5C", "%00", "%0A",
	".", "..", "a", "Z", "0", "-", " ", "\t", "\n", "\r", "\x00", "\x1b", "\x7f",
	"\u0085", "\u009b", "\u2028", "\u2029", "\u200e", "\u202e", "\u2066", "\u2069",
	"\ufeff", "\u00e9", "\u65e5", "😀", "http:", "https://", "javascript:", "file:", "evil.example",
	"[", "]", "(", ")", "*", "_", "`", "<", ">", "&", "&#x9b;", "&#x202e;", "!", "\x07",
	string([]byte{0xff}), string([]byte{0xc2}),
}

// hostile returns a random string of up to n atoms.
func hostile(r *rand.Rand, n int) string {
	var sb strings.Builder
	for range r.IntN(n + 1) {
		sb.WriteString(hostileAtoms[r.IntN(len(hostileAtoms))])
	}
	return sb.String()
}

const propertyRuns = 20000

func unsafeNoticeRune(r rune) bool {
	return r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0x2028 || r == 0x2029 ||
		r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

// A path a client may follow stays on the server's origin when resolved,
// and holds no control character a browser would drop.
func checkValidPath(t *testing.T, p string) {
	t.Helper()
	if !ValidPath(p) {
		return
	}
	base, _ := url.Parse("https://h.example/app/")
	ref, err := url.Parse(p)
	if err != nil {
		return // Not followed: the client cannot build a request from it.
	}
	if u := base.ResolveReference(ref); u.Host != "h.example" || u.Scheme != "https" {
		t.Fatalf("ValidPath(%q) but it resolves to %q", p, u)
	}
	if strings.ContainsAny(p, "\t\n\r\x00\x7f") {
		t.Fatalf("ValidPath(%q) holds a control character", p)
	}
}

func TestPropertyValidPathStaysOnOrigin(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range propertyRuns {
		checkValidPath(t, hostile(r, 8))
	}
}

func FuzzValidPath(f *testing.F) {
	for _, s := range []string{"/", "//e", "/\\e", "/\t/e", "/a?b#c", "http://e"} {
		f.Add(s)
	}
	f.Fuzz(checkValidPath)
}

func checkCleanNotice(t *testing.T, s string) {
	t.Helper()
	out := CleanNotice(s)
	if n := utf8.RuneCountInString(out); n > MaxNotice {
		t.Fatalf("CleanNotice(%q) has %d characters", s, n)
	}
	for _, r := range out {
		if unsafeNoticeRune(r) {
			t.Fatalf("CleanNotice(%q) = %q holds %U", s, out, r)
		}
	}
	if again := CleanNotice(out); again != out {
		t.Fatalf("CleanNotice is not idempotent on %q: %q then %q", s, out, again)
	}
}

func TestPropertyCleanNotice(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range propertyRuns {
		checkCleanNotice(t, hostile(r, 120))
	}
}

func FuzzCleanNotice(f *testing.F) {
	for _, s := range []string{"ok", "a\u202eb", "\x1b[2J", "\u0085\u2028", string([]byte{0xff})} {
		f.Add(s)
	}
	f.Fuzz(checkCleanNotice)
}
