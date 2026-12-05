// Package client talks to a Halyard server over the HTTP binding (spec 11).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

// Client is a Halyard HTTP client.
type Client struct {
	base  string
	http  *http.Client
	token string
	caps  manifest.Caps

	mu           sync.Mutex
	unauthorized map[int]func()
	nextListener int
}

// OnUnauthorized calls fn after any request answers 401, so held pages can
// be dropped (spec 10.3). It returns a function that removes fn.
func (c *Client) OnUnauthorized(fn func()) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.unauthorized == nil {
		c.unauthorized = map[int]func(){}
	}
	c.nextListener++
	k := c.nextListener
	c.unauthorized[k] = fn
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.unauthorized, k)
	}
}

// problem reads a non-2xx answer.
func (c *Client) problem(res *http.Response) *ProblemError {
	pe := &ProblemError{Status: res.StatusCode, RetryAfter: retryAfter(res.Header.Get("Retry-After"))}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&pe.Problem)
	if res.StatusCode == http.StatusUnauthorized {
		c.mu.Lock()
		fns := slices.Collect(maps.Values(c.unauthorized))
		c.mu.Unlock()
		for _, fn := range fns {
			fn()
		}
	}
	return pe
}

// retryAfter reads a Retry-After header: seconds or an HTTP date. Zero when
// absent or malformed.
func retryAfter(v string) time.Duration {
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(min(n, 86400)) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(0, time.Until(t))
	}
	return 0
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

// SetCaps sets the types the client renders (spec 18). They are sent with
// every page, submit and stream request. The baseline is implied. Add
// [halyard.EditCap] when frames go through [halyard.ApplyFrame], so the
// server may send edit frames. Call it before the client is used.
func (c *Client) SetCaps(caps manifest.Caps) { c.caps = caps }

// query encodes q with the caps added.
func (c *Client) query(q url.Values) string {
	if s := c.caps.String(); s != "" {
		q.Set("caps", s)
	}
	return q.Encode()
}

// ProblemError is a non-2xx answer.
type ProblemError struct {
	Status  int
	Problem halyard.Problem
	// RetryAfter is the Retry-After of the answer, or zero.
	RetryAfter time.Duration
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
		return c.problem(res)
	}
	return json.NewDecoder(io.LimitReader(res.Body, MaxBody)).Decode(out)
}

// MaxBody is the most bytes of a response body the client reads. A longer
// body fails to decode, so a server cannot exhaust the client's memory.
const MaxBody = 8 << 20

// Shell fetches the shell.
func (c *Client) Shell(ctx context.Context) (*halyard.Shell, error) {
	var s halyard.Shell
	path := "/shell"
	if q := c.query(url.Values{}); q != "" {
		path += "?" + q
	}
	return &s, c.do(ctx, http.MethodGet, path, nil, &s)
}

// Upload sends one file for a file input (spec 11.1) and returns its
// upload id, the value to submit. name is the file name the server sees.
func (c *Client) Upload(ctx context.Context, name, contentType string, body io.Reader) (string, error) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": halyard.UploadPart, "filename": name}))
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		h.Set("Content-Type", contentType)
		part, err := mw.CreatePart(h)
		if err == nil {
			_, err = io.Copy(part, body)
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/upload", pr)
	if err != nil {
		pr.Close()
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set(halyard.UploadHeader, "1")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return "", c.problem(res)
	}
	var up halyard.Upload
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&up); err != nil {
		return "", err
	}
	if up.ID == "" {
		return "", errors.New("halyard client: upload answer has no id")
	}
	return up.ID, nil
}

// Catalog fetches the catalog: every type the server knows.
func (c *Client) Catalog(ctx context.Context) ([]manifest.TypeRef, error) {
	var out struct {
		Types []manifest.TypeRef `json:"types"`
	}
	return out.Types, c.do(ctx, http.MethodGet, "/catalog", nil, &out)
}

// Manifests fetches the manifests the server uses, the baseline first.
func (c *Client) Manifests(ctx context.Context) ([]*manifest.Manifest, error) {
	var out struct {
		Manifests []json.RawMessage `json:"manifests"`
	}
	if err := c.do(ctx, http.MethodGet, "/manifests", nil, &out); err != nil {
		return nil, err
	}
	ms := make([]*manifest.Manifest, 0, len(out.Manifests))
	for _, raw := range out.Manifests {
		m, err := manifest.Parse(raw)
		if err != nil {
			return nil, err
		}
		ms = append(ms, m)
	}
	return ms, nil
}

// Page fetches a page.
func (c *Client) Page(ctx context.Context, path string) (*halyard.Page, error) {
	var p halyard.Page
	return &p, c.do(ctx, http.MethodGet, "/page?"+c.query(url.Values{"path": {path}}), nil, &p)
}

// Prefetch fetches a page the user has not chosen yet, marked with
// prefetch=1 (spec 10.3). Fetch only a path of [halyard.Resolver.PrefetchPaths].
func (c *Client) Prefetch(ctx context.Context, path string) (*halyard.Page, error) {
	var p halyard.Page
	return &p, c.do(ctx, http.MethodGet, "/page?"+c.query(url.Values{"path": {path}, "prefetch": {"1"}}), nil, &p)
}

// Submit sends a submit. The client does not queue submits (spec 7.3): a
// caller waits for the outcome of one submit before it sends the next,
// unless the action's order is "any".
func (c *Client) Submit(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error) {
	var o halyard.Outcome
	return &o, c.do(ctx, http.MethodPost, "/submit?"+c.query(url.Values{}), s, &o)
}

// ErrStatic is returned by Stream when the server answers 204: the page has
// no live updates. Do not reconnect; the page stays as fetched.
var ErrStatic = errors.New("halyard: page has no live updates")

// Stream calls fn for each frame of path until ctx ends, the stream closes
// or fn returns an error. fn must not keep or change the frame after it
// returns. It returns nil after a gone frame and ErrStatic on a 204.
func (c *Client) Stream(ctx context.Context, path, position string, fn func(*halyard.Frame) error) error {
	return c.StreamOpened(ctx, path, position, nil, fn)
}

// StreamOpened is [Client.Stream] that also calls opened, when not nil,
// once the server has accepted the stream, before the first frame.
func (c *Client) StreamOpened(ctx context.Context, path, position string, opened func(), fn func(*halyard.Frame) error) error {
	q := url.Values{"path": {path}, "position": {position}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/stream?"+c.query(q), nil)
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
	switch halyard.StreamStatus(res.StatusCode) {
	case halyard.StreamFrames:
		if opened != nil {
			opened()
		}
	case halyard.StreamStatic:
		return ErrStatic
	default:
		return c.problem(res)
	}
	dec := halyard.NewSSEDecoder(res.Body)
	for {
		f, err := dec.Next()
		if err != nil {
			if errors.Is(err, io.EOF) || ctx.Err() != nil {
				break
			}
			return err
		}
		if err := fn(f); err != nil {
			return err
		}
		if f.Gone != nil {
			return nil
		}
	}
	return ctx.Err()
}
