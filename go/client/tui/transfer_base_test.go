package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
)

func TestTransferStaysUnderBase(t *testing.T) {
	base, _ := url.Parse("https://example.com/sail")
	x := &transfer{base: base}
	for _, p := range []string{"/../x", "/a/../../x", "/./x", "/a/..", "/%2e%2E/x", "/a/.%2e", `/..\x`, "/a%5C..%5cx", "/..%2f..%2Fx", "/a%2F%2e%2e/x", "/..?q=1"} {
		if u, err := x.at(p); err == nil {
			t.Errorf("%q gives %s", p, u)
		}
	}
	for _, p := range []string{"/a.svg", "/a..b/.c/...", "/a%2Fb", "/a?q=/../x"} {
		if u, err := x.at(p); err != nil || u != base.String()+p {
			t.Errorf("%q gives %s, %v", p, u, err)
		}
	}
}

func TestDownloadRefusesRedirectToAnotherOrigin(t *testing.T) {
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	defer srv.Close()
	base, _ := url.Parse(srv.URL)
	// A client that follows every redirect, as the app may be given one.
	x := &transfer{base: base, hc: &http.Client{}, token: "secret"}
	if _, err := x.download(context.Background(), "/file", filepath.Join(t.TempDir(), "f")); err == nil || hits != 0 {
		t.Errorf("redirect followed: %v, %d requests to the other origin", err, hits)
	}
}
