package tui

import (
	"net/url"
	"testing"
)

func TestTransferStaysUnderBase(t *testing.T) {
	base, _ := url.Parse("https://example.com/sail")
	x := &transfer{base: base}
	for _, p := range []string{"/../x", "/a/../../x", "/./x", "/a/..", "/%2e%2E/x", "/a/.%2e", `/..\x`, "/a%5C..%5cx", "/..?q=1"} {
		if u, err := x.at(p); err == nil {
			t.Errorf("%q gives %s", p, u)
		}
	}
	for _, p := range []string{"/a.svg", "/a..b/.c/...", "/a?q=/../x"} {
		if u, err := x.at(p); err != nil || u != base.String()+p {
			t.Errorf("%q gives %s, %v", p, u, err)
		}
	}
}
