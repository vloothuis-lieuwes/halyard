package client

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRedirectToAnotherOriginRefused(t *testing.T) {
	hits := 0
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits++ }))
	defer other.Close()
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer srv.Close()
	for _, hc := range []*http.Client{nil, {Timeout: 5 * time.Second}} {
		c, err := New(srv.URL, hc, "secret")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Page(context.Background(), "/"); err == nil {
			t.Error("redirect followed")
		}
	}
	if hits != 0 || http.DefaultClient.CheckRedirect != nil {
		t.Errorf("%d requests to the other origin", hits)
	}
}
