// Package client talks to a Halyard server over the HTTP binding (spec 11).
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"sync"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Client is a Halyard HTTP client.
type Client struct {
	base  string
	http  *http.Client
	token string
	lang  string
	caps  manifest.Caps

	mu        sync.Mutex
	capsToken string
}

// New returns a client for base. token, when set, is sent as a bearer token.
// An httpClient without CheckRedirect, or nil, refuses redirects to another
// origin, so the token never goes to another host.
func New(base string, httpClient *http.Client, token string) (*Client, error) {
	if base == "" {
		return nil, errors.New("halyard client: empty base URL")
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	if httpClient.CheckRedirect == nil {
		hc := *httpClient
		hc.CheckRedirect = sameOriginRedirect
		httpClient = &hc
	}
	return &Client{base: strings.TrimRight(base, "/"), http: httpClient, token: token}, nil
}

// sameOriginRedirect refuses a redirect to another origin.
func sameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("halyard client: too many redirects")
	}
	a, b := req.URL, via[0].URL
	if a.Scheme != b.Scheme || !strings.EqualFold(a.Hostname(), b.Hostname()) || port(a) != port(b) {
		return errors.New("halyard client: redirect to another origin refused")
	}
	return nil
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

// SetLang sets the language sent as Accept-Language, so a server without
// a user setting can choose the shell's lang (spec 10). A tag with
// characters other than letters, digits and hyphens is not sent. Call it
// before the client is used.
func (c *Client) SetLang(tag string) {
	for _, r := range tag {
		if !(r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
			tag = ""
			break
		}
	}
	c.lang = tag
}

// SetCaps sets the types the client renders (spec 18). They are sent with
// every page, submit and stream request. The baseline is implied. Add
// [halyard.EditCap] when frames go through [halyard.ApplyFrame], so the
// server may send edit frames. Call it before the client is used.
//
// The client sends a caps token (spec 18.2.2): first its caps hash, then
// the token the server returns for POST {base}/caps after a caps-unknown
// answer.
func (c *Client) SetCaps(caps manifest.Caps) {
	c.caps = caps
	c.mu.Lock()
	c.capsToken = caps.Hash()
	c.mu.Unlock()
}

// query encodes q with the caps token added. The baseline only needs no
// caps.
func (c *Client) query(q url.Values) string {
	if c.caps.Len() > 0 {
		c.mu.Lock()
		q.Set("caps", c.capsToken)
		c.mu.Unlock()
	}
	return q.Encode()
}

// capsUnknown reports whether err is a caps-unknown answer.
func capsUnknown(err error) bool {
	var pe *ProblemError
	return errors.As(err, &pe) && pe.Status == http.StatusConflict && pe.Problem.Code == halyard.CodeCapsUnknown
}

// postCaps posts the caps list and keeps the token the server returns
// (spec 18.2.2).
func (c *Client) postCaps(ctx context.Context) error {
	var out struct {
		Caps string `json:"caps"`
	}
	body := struct {
		Caps []string `json:"caps"`
	}{c.caps.Names()}
	if err := c.do(ctx, http.MethodPost, "/caps", body, &out); err != nil {
		return err
	}
	if v, err := manifest.ParseCapsValue(out.Caps); err != nil || v.Token == "" {
		return errors.New("halyard client: bad caps token from server")
	}
	c.mu.Lock()
	c.capsToken = out.Caps
	c.mu.Unlock()
	return nil
}

// withCaps runs req, and once more after posting the caps when the server
// does not know the caps token.
func (c *Client) withCaps(ctx context.Context, req func() error) error {
	err := req()
	if !capsUnknown(err) {
		return err
	}
	if err := c.postCaps(ctx); err != nil {
		return err
	}
	return req()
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
	if c.lang != "" {
		req.Header.Set("Accept-Language", c.lang)
	}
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
	return json.NewDecoder(io.LimitReader(res.Body, MaxBody)).Decode(out)
}

// MaxBody is the most bytes of a response body the client reads. A longer
// body fails to decode, so a server cannot exhaust the client's memory.
const MaxBody = 8 << 20

// Shell fetches the shell.
func (c *Client) Shell(ctx context.Context) (*halyard.Shell, error) {
	var s halyard.Shell
	return &s, c.withCaps(ctx, func() error {
		path := "/shell"
		if q := c.query(url.Values{}); q != "" {
			path += "?" + q
		}
		return c.do(ctx, http.MethodGet, path, nil, &s)
	})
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
		pe := &ProblemError{Status: res.StatusCode}
		_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&pe.Problem)
		return "", pe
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
	return &p, c.withCaps(ctx, func() error {
		return c.do(ctx, http.MethodGet, "/page?"+c.query(url.Values{"path": {path}}), nil, &p)
	})
}

// Submit sends a submit. The client does not queue submits (spec 7.3): a
// caller waits for the outcome of one submit before it sends the next,
// unless the action's order is "any".
func (c *Client) Submit(ctx context.Context, s *halyard.Submit) (*halyard.Outcome, error) {
	var o halyard.Outcome
	return &o, c.withCaps(ctx, func() error {
		return c.do(ctx, http.MethodPost, "/submit?"+c.query(url.Values{}), s, &o)
	})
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
	return c.withCaps(ctx, func() error { return c.stream(ctx, path, position, opened, fn) })
}

func (c *Client) stream(ctx context.Context, path, position string, opened func(), fn func(*halyard.Frame) error) error {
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
	switch StreamStatus(res.StatusCode) {
	case StreamFrames:
		if opened != nil {
			opened()
		}
	case StreamStatic:
		return ErrStatic
	default:
		pe := &ProblemError{Status: res.StatusCode}
		if res.StatusCode == http.StatusConflict {
			_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&pe.Problem)
		}
		return pe
	}
	dec := NewSSEDecoder(res.Body)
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
