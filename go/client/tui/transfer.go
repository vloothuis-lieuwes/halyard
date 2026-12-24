package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

// Limits on files the app moves. Variables so tests can lower them.
var (
	maxUpload   int64 = 64 << 20
	maxDownload int64 = 1 << 30
	// downloadIdle ends a download that receives no bytes for this long.
	downloadIdle = time.Minute
)

var (
	errNotFile  = errors.New("tui: not a regular file")
	errTooLarge = errors.New("tui: file too large")
	errExists   = errors.New("tui: file exists")
	errBadPath  = errors.New("tui: bad path")
	errStalled  = errors.New("tui: download stalled")
)

// transfer uploads (spec 11.1) and downloads files with the user's
// credentials, on the configured server only.
type transfer struct {
	base  *url.URL
	hc    *http.Client
	token string
}

// leavesBase reports whether path could resolve outside the base: it has a
// "." or ".." segment or a backslash, also when encoded (spec 6.1.3). Some
// servers decode %2f to a slash, so it ends a segment too.
func leavesBase(path string) bool {
	path = strings.ToLower(path)
	if strings.Contains(path, `\`) || strings.Contains(path, "%5c") {
		return true
	}
	path, _, _ = strings.Cut(path, "?")
	path = strings.NewReplacer("%2e", ".", "%2f", "/").Replace(path)
	for s := range strings.SplitSeq(path, "/") {
		if s == "." || s == ".." {
			return true
		}
	}
	return false
}

// at returns the URL of path under the base. The path must pass the core
// path rules and stay under the base.
func (t *transfer) at(path string) (string, error) {
	if !halyard.ValidPath(path) || strings.Contains(path, "#") || leavesBase(path) {
		return "", errBadPath
	}
	u, err := url.Parse(strings.TrimSuffix(t.base.String(), "/") + path)
	if err != nil || u.Scheme != t.base.Scheme || u.Host != t.base.Host {
		return "", errBadPath
	}
	return u.String(), nil
}

func (t *transfer) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	u, err := t.at(path)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	if t.token != "" {
		req.Header.Set("Authorization", "Bearer "+t.token)
	}
	return req, nil
}

// do sends req. It refuses redirects to another origin, whatever client the
// app was given.
func (t *transfer) do(req *http.Request) (*http.Response, error) {
	hc := *t.hc
	hc.CheckRedirect = sameOriginRedirect
	return hc.Do(req)
}

func problemOf(res *http.Response) error {
	pe := &client.ProblemError{Status: res.StatusCode}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&pe.Problem)
	return pe
}

// expand replaces a leading ~ with the home directory.
func expand(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

// upload sends the local file at path through c (spec 11.1) and returns
// the upload id.
func (t *transfer) upload(ctx context.Context, c *client.Client, path string) (string, error) {
	// Check before opening: opening a FIFO blocks until it has a writer.
	if st, err := os.Stat(expand(path)); err != nil {
		return "", err
	} else if !st.Mode().IsRegular() {
		return "", errNotFile
	}
	f, err := os.Open(expand(path))
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !st.Mode().IsRegular() {
		return "", errNotFile
	}
	if st.Size() > maxUpload {
		return "", errTooLarge
	}
	return c.Upload(ctx, filepath.Base(f.Name()), "", io.LimitReader(f, maxUpload))
}

// download saves the file at path, under the server base, to dst. It never
// overwrites a file.
func (t *transfer) download(ctx context.Context, path, dst string) (int64, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(downloadIdle, func() { cancel(errStalled) })
	defer idle.Stop()
	req, err := t.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return 0, err
	}
	res, err := t.do(req)
	if err != nil {
		if errors.Is(context.Cause(ctx), errStalled) {
			err = errStalled
		}
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, problemOf(res)
	}
	f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return 0, errExists
		}
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(idleReader{res.Body, idle}, maxDownload+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxDownload {
		err = errTooLarge
	}
	if err != nil {
		os.Remove(dst)
		if errors.Is(context.Cause(ctx), errStalled) {
			err = errStalled
		}
		return 0, err
	}
	return n, nil
}

// idleReader restarts the idle timer whenever bytes arrive.
type idleReader struct {
	r     io.Reader
	timer *time.Timer
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.timer.Reset(downloadIdle)
	}
	return n, err
}

// safeName makes a server's suggested file name safe as a local name.
func safeName(name string) string {
	name = Line(name)
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0xFFFD {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if name == "" {
		return "download"
	}
	return clip(name, 200)
}

type transferMsg struct {
	text string
	err  error
}

// save asks where to save the file at path, then downloads it.
func (m *model) save(path, name string) tea.Cmd {
	if m.xfer == nil {
		m.setError(T("This app cannot download files."))
		return nil
	}
	dir := "."
	if home, err := os.UserHomeDir(); err == nil {
		dir = filepath.Join(home, "Downloads")
	}
	in := input{Name: "dst", Label: T("Save as"), Type: "text", Required: true, Value: filepath.Join(dir, safeName(name))}
	f := newForm(T("Download"), []input{in}, m.width, func(m *model, values map[string]any) tea.Cmd {
		dst, _ := values["dst"].(string)
		dst = expand(dst)
		m.setInfo(T("Downloading…"))
		return func() tea.Msg {
			n, err := m.xfer.download(m.ctx, path, dst)
			if err != nil {
				return transferMsg{err: err}
			}
			return transferMsg{text: fmt.Sprintf(T("Saved %d bytes to %s."), n, Line(dst))}
		}
	})
	return func() tea.Msg { return openFormMsg{f} }
}

// transferText describes a failed upload or download.
func transferText(err error) string {
	var pe *client.ProblemError
	switch {
	case errors.As(err, &pe):
		return errText(err)
	case errors.Is(err, errExists):
		return T("That file exists already.")
	case errors.Is(err, errTooLarge):
		return T("The file is too large.")
	case errors.Is(err, errNotFile):
		return T("That is not a file.")
	case errors.Is(err, os.ErrNotExist):
		return T("No such file.")
	case errors.Is(err, os.ErrPermission):
		return T("No permission for that file.")
	case errors.Is(err, errStalled):
		return T("The download stopped: no data for a minute.")
	case errors.Is(err, errBadPath):
		return T("The server sent a path the app cannot open.")
	}
	return errText(err)
}
