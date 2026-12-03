package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

// Limits on files the app moves.
const (
	maxUpload   = 64 << 20
	maxDownload = 1 << 30
)

var (
	errNotFile  = errors.New("tui: not a regular file")
	errTooLarge = errors.New("tui: file too large")
	errExists   = errors.New("tui: file exists")
	errBadPath  = errors.New("tui: bad path")
)

// transfer uploads (spec 11.1) and downloads files with the user's
// credentials, on the configured server only.
type transfer struct {
	base  *url.URL
	hc    *http.Client
	token string
}

// at returns the URL of path under the base. The path must pass the core
// path rules, and the URL stays on the base's origin.
func (t *transfer) at(path string) (string, error) {
	if !halyard.ValidPath(path) || strings.Contains(path, "#") {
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

// upload sends the local file at path and returns the upload id.
func (t *transfer) upload(ctx context.Context, path string) (string, error) {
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
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		part, err := mw.CreateFormFile("file", filepath.Base(f.Name()))
		if err == nil {
			_, err = io.Copy(part, io.LimitReader(f, maxUpload))
		}
		if err == nil {
			err = mw.Close()
		}
		pw.CloseWithError(err)
	}()
	req, err := t.request(ctx, http.MethodPost, "/upload", pr)
	if err != nil {
		pr.Close()
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Halyard-Upload", "1")
	res, err := t.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", problemOf(res)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&out); err != nil || out.ID == "" || len(out.ID) > 512 {
		return "", errors.New("tui: bad upload answer")
	}
	return out.ID, nil
}

// download saves the file at path, under the server base, to dst. It never
// overwrites a file.
func (t *transfer) download(ctx context.Context, path, dst string) (int64, error) {
	req, err := t.request(ctx, http.MethodGet, path, nil)
	if err != nil {
		return 0, err
	}
	res, err := t.hc.Do(req)
	if err != nil {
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
	n, err := io.Copy(f, io.LimitReader(res.Body, maxDownload+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxDownload {
		err = errTooLarge
	}
	if err != nil {
		os.Remove(dst)
		return 0, err
	}
	return n, nil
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
		m.setError("This app cannot download files.")
		return nil
	}
	dir := "."
	if home, err := os.UserHomeDir(); err == nil {
		dir = filepath.Join(home, "Downloads")
	}
	in := halyard.Input{Name: "dst", Label: "Save as", Type: "text", Required: true, Value: filepath.Join(dir, safeName(name))}
	f := newForm("Download", []halyard.Input{in}, m.width, func(m *model, values map[string]any) tea.Cmd {
		dst, _ := values["dst"].(string)
		dst = expand(dst)
		m.setInfo("Downloading…")
		return func() tea.Msg {
			n, err := m.xfer.download(m.ctx, path, dst)
			if err != nil {
				return transferMsg{err: err}
			}
			return transferMsg{text: fmt.Sprintf("Saved %d bytes to %s.", n, Line(dst))}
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
		return "That file exists already."
	case errors.Is(err, errTooLarge):
		return "The file is too large."
	case errors.Is(err, errNotFile):
		return "That is not a file."
	case errors.Is(err, os.ErrNotExist):
		return "No such file."
	case errors.Is(err, os.ErrPermission):
		return "No permission for that file."
	case errors.Is(err, errBadPath):
		return "The server sent a path the app cannot open."
	}
	return errText(err)
}
