package tui

import "testing"

func TestSamePage(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"/list", "/list?q=x", true}, {"/list?q=a", "/list?q=b", true}, {"/", "/search?q=x", false}} {
		if got := samePage(c.a, c.b); got != c.want {
			t.Errorf("samePage(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
