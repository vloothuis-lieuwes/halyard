// Package client talks to a Halyard server over the HTTP binding (spec 11).
package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	halyard "github.com/sourcehaven-bv/halyard/go"
)

// Client is a Halyard HTTP client.
type Client struct {
	base  string
	http  *http.Client
	token string
}

// New returns a client for base. token, when set, is sent as a bearer token.
func New(base string, httpClient *http.Client, token string) (*Client, error) {
	if base == "" {
		return nil, errors.New("halyard client: empty base URL")
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &Client{base: strings.TrimRight(base, "/"), http: httpClient, token: token}, nil
}

// ProblemError is a non-2xx answer.
type ProblemError struct {
	Status  int
	Problem halyard.Problem
}

func (e *ProblemError) Error() string {
	return fmt.Sprintf("halyard: %d %s: %s", e.Status, e.Problem.Code, e.Problem.Detail)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		pe := &ProblemError{Status: res.StatusCode}
		_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&pe.Problem)
		return pe
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// Shell fetches the shell.
func (c *Client) Shell(ctx context.Context) (*halyard.Shell, error) {
	var s halyard.Shell
	return &s, c.do(ctx, http.MethodGet, "/shell", nil, &s)
}

// Page fetches a page.
func (c *Client) Page(ctx context.Context, path string) (*halyard.Page, error) {
	var p halyard.Page
	return &p, c.do(ctx, http.MethodGet, "/page?path="+url.QueryEscape(path), nil, &p)
}

// Submit sends a submit.
func (c *Client) Submit(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error) {
	var o halyard.Outcome
	return &o, c.do(ctx, http.MethodPost, "/submit", s, &o)
}

// Stream calls fn for each frame of path until ctx ends, the stream closes
// or fn returns an error.
func (c *Client) Stream(ctx context.Context, path, position string, fn func(*halyard.Frame) error) error {
	q := url.Values{"path": {path}, "position": {position}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/stream?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &ProblemError{Status: res.StatusCode}
	}
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	var event string
	var data strings.Builder
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if event == "frame" && data.Len() > 0 {
				var f halyard.Frame
				if err := json.Unmarshal([]byte(data.String()), &f); err != nil {
					return fmt.Errorf("halyard client: bad frame: %w", err)
				}
				if err := fn(&f); err != nil {
					return err
				}
			}
			event = ""
			data.Reset()
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(line[6:])
		case strings.HasPrefix(line, "data:"):
			if data.Len() > 0 {
				data.WriteByte('\n')
			}
			data.WriteString(strings.TrimPrefix(line[5:], " "))
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return ctx.Err()
}
