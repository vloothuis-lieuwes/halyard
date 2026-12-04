package client_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

type uploadFake struct {
	*fake
	tokens server.UploadTokens[string]
}

func (*uploadFake) AuthorizeUpload(context.Context, *http.Request) error { return nil }

func (u *uploadFake) Upload(ctx context.Context, name, contentType string, body io.Reader, _ int64) (string, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	return u.tokens.Put(server.Authorization(ctx), name+"|"+contentType+"|"+string(b)), nil
}

func TestUpload(t *testing.T) {
	u := &uploadFake{fake: &fake{label: "one"}}
	h, err := server.Handler(u, server.Options{MaxUpload: 64})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := client.New(srv.URL, nil, "tok")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id, err := c.Upload(ctx, "notes.md", "text/markdown", strings.NewReader("# hi"))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := u.tokens.Take("Bearer tok", id); !ok || v != "notes.md|text/markdown|# hi" {
		t.Errorf("stored %q %v", v, ok)
	}
	_, err = c.Upload(ctx, "big.bin", "", strings.NewReader(strings.Repeat("x", 100)))
	var pe *client.ProblemError
	if !errors.As(err, &pe) || pe.Status != 413 {
		t.Errorf("too large: %v", err)
	}
}
