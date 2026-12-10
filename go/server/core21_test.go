package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

type sideProvider struct {
	uploads *UploadTokens[string]
	got     *string
}

func (sideProvider) Shell(context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: "2.1", Title: "App", Regions: []halyard.Region{{ID: "nav", Type: "x.panel@1", Path: "/_side"}}}, nil
}

func (sideProvider) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	block := halyard.Scope{Level: halyard.LevelBlock}
	return &halyard.Page{Halyard: "2.1", Path: path, Position: "1", Regions: []halyard.Region{{ID: "nav", Type: "x.panel@1", Path: "/s/x/_side"}},
		Blocks: []halyard.Block{{ID: "A", Type: "halyard.entry@1", Class: "c"},
			{ID: "in:f", Type: "halyard.input@1", Label: "File", Props: halyard.Props{"name": "f", "input": action.InputFile}}},
		Markup:  []halyard.Markup{{ID: "f:attach", Kind: "halyard.form@1", Label: "Attach", Start: "in:f", End: "in:f"}},
		Classes: map[string]halyard.Class{"c": {Actions: []string{"close"}}},
		Actions: []halyard.Action{
			{ID: "close", Label: "Close", Kind: halyard.KindSubmit, Scope: block, Many: true},
			{ID: "attach", Label: "Attach", Kind: halyard.KindSubmit, Form: "f:attach", Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: &halyard.Target{ID: "f:attach"}}},
		}}, nil
}

func (sideProvider) Submit(context.Context, *halyard.Submit, manifest.Caps) (*halyard.Outcome, error) {
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

func (sideProvider) AuthorizeUpload(context.Context, *http.Request) error { return nil }

func (p sideProvider) Upload(ctx context.Context, name, contentType string, body io.Reader, size int64) (string, error) {
	b, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	if int64(len(b)) != size {
		return "", errors.New("size mismatch")
	}
	if name == "refuse.exe" {
		return "", ErrUploadRefused
	}
	*p.got = name + "|" + contentType + "|" + string(b)
	return p.uploads.Put(Authorization(ctx), string(b)), nil
}

func serve(t *testing.T, p Provider, o Options, req *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	h, err := Handler(p, o)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func regionPath(rs []halyard.Region) string {
	if len(rs) == 0 {
		return ""
	}
	return rs[0].Path
}

func TestShellRegionsNeedCap(t *testing.T) {
	p := sideProvider{}
	for caps, want := range map[string]string{"": "", "?caps=x.panel@1": "/_side", "?caps=nav@1": ""} {
		w := serve(t, p, Options{}, httptest.NewRequest("GET", "/shell"+caps, nil))
		var s halyard.Shell
		if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil || w.Code != 200 {
			t.Fatalf("%q: %d %s", caps, w.Code, w.Body)
		}
		if regionPath(s.Regions) != want {
			t.Errorf("%q: regions %v, want %q", caps, s.Regions, want)
		}
	}
	if w := serve(t, p, Options{}, httptest.NewRequest("GET", "/shell?caps=Bad!", nil)); w.Code != 400 {
		t.Errorf("bad caps: %d", w.Code)
	}
}

func TestPageFallbackForCaps(t *testing.T) {
	p := sideProvider{}
	cases := map[string]struct {
		side    string
		actions int
	}{
		"":                                {"", 1},
		"?caps=x.panel@1":                 {"/s/x/_side", 1},
		"?caps=many@1":                    {"", 1},
		"?caps=x.panel@1,many@1,upload@1": {"/s/x/_side", 2},
		"?caps=upload@1":                  {"", 2},
	}
	for caps, want := range cases {
		w := serve(t, p, Options{}, httptest.NewRequest("GET", "/page?path=/x"+strings.ReplaceAll(caps, "?", "&"), nil))
		var pg halyard.Page
		if err := json.Unmarshal(w.Body.Bytes(), &pg); err != nil || w.Code != 200 {
			t.Fatalf("%q: %d %s", caps, w.Code, w.Body)
		}
		if regionPath(pg.Regions) != want.side || len(pg.Actions) != want.actions {
			t.Errorf("%q: regions %v, %d actions; want %q, %d", caps, pg.Regions, len(pg.Actions), want.side, want.actions)
		}
	}
}

func TestSubmitFrameFallback(t *testing.T) {
	req := httptest.NewRequest("POST", "/submit", strings.NewReader(`{"path":"/x","position":"1","action":"close","subjects":["A"]}`))
	req.Header.Set("Content-Type", "application/json")
	w := serve(t, sideProvider{}, Options{}, req)
	var out halyard.Outcome
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if out.Frame == nil || out.Frame.Page == nil || len(out.Frame.Page.Regions) != 0 || len(out.Frame.Page.Actions) != 1 || out.Frame.Page.Actions[0].Many {
		t.Errorf("frame not reduced for the caps: %s", w.Body)
	}
}

func uploadRequest(t *testing.T, name, body string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	if name != "" {
		fw, err := mw.CreateFormFile(halyard.UploadPart, name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(body))
	} else {
		_ = mw.WriteField("other", body)
	}
	_ = mw.Close()
	req := httptest.NewRequest("POST", "/upload", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set(halyard.UploadHeader, "1")
	req.Header.Set("Authorization", "Bearer ann")
	return req
}

func TestUpload(t *testing.T) {
	tokens := &UploadTokens[string]{}
	var got string
	p := sideProvider{uploads: tokens, got: &got}
	w := serve(t, p, Options{}, uploadRequest(t, "a.txt", "hello"))
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var up halyard.Upload
	if err := json.Unmarshal(w.Body.Bytes(), &up); err != nil || len(up.ID) < 22 {
		t.Fatalf("answer %s: %v", w.Body, err)
	}
	if got != "a.txt|application/octet-stream|hello" {
		t.Errorf("provider got %q", got)
	}
	if _, ok := tokens.Take("Bearer bob", up.ID); ok {
		t.Error("another user took the upload")
	}
	if v, ok := tokens.Take("Bearer ann", up.ID); !ok || v != "hello" {
		t.Errorf("take: %q %v", v, ok)
	}
	if _, ok := tokens.Take("Bearer ann", up.ID); ok {
		t.Error("an upload id was used twice")
	}
}

func TestUploadRefusals(t *testing.T) {
	var got string
	p := sideProvider{uploads: &UploadTokens[string]{}, got: &got}
	noHeader := uploadRequest(t, "a.txt", "x")
	noHeader.Header.Del(halyard.UploadHeader)
	wrongHeader := uploadRequest(t, "a.txt", "x")
	wrongHeader.Header.Set(halyard.UploadHeader, "yes")
	notMultipart := httptest.NewRequest("POST", "/upload", strings.NewReader("x"))
	notMultipart.Header.Set("Content-Type", "text/plain")
	notMultipart.Header.Set(halyard.UploadHeader, "1")
	cases := map[string]struct {
		req  *http.Request
		o    Options
		code int
	}{
		"no header":      {noHeader, Options{}, 400},
		"wrong header":   {wrongHeader, Options{}, 400},
		"not multipart":  {notMultipart, Options{}, 400},
		"no file part":   {uploadRequest(t, "", "x"), Options{}, 400},
		"too large":      {uploadRequest(t, "a.txt", strings.Repeat("x", 100)), Options{MaxUpload: 10}, 413},
		"body too large": {uploadRequest(t, "a.txt", strings.Repeat("x", 3<<20)), Options{MaxUpload: 10}, 413},
		"refused":        {uploadRequest(t, "refuse.exe", "x"), Options{}, 400},
	}
	for name, c := range cases {
		w := serve(t, p, c.o, c.req)
		if w.Code != c.code {
			t.Errorf("%s: %d, want %d: %s", name, w.Code, c.code, w.Body)
		}
		if got != "" {
			t.Errorf("%s: provider was called", name)
		}
	}
}

func TestNoUploadWithoutUploader(t *testing.T) {
	w := serve(t, navProvider{&[]halyard.Screen{}}, Options{}, uploadRequest(t, "a.txt", "x"))
	if w.Code != http.StatusNotFound && w.Code != http.StatusMethodNotAllowed {
		t.Errorf("upload without Uploader: %d", w.Code)
	}
}

func TestUploadTokensExpire(t *testing.T) {
	now := time.Unix(0, 0)
	tk := &UploadTokens[int]{now: func() time.Time { return now }}
	id := tk.Put("ann", 1)
	if NewUploadID() == NewUploadID() {
		t.Error("ids repeat")
	}
	now = now.Add(UploadTTL)
	if _, ok := tk.Take("ann", id); ok {
		t.Error("an expired id was taken")
	}
}

func TestCheckBulk(t *testing.T) {
	p, _ := sideProvider{}.Page(context.Background(), "/x", manifest.Caps{})
	if a, prob := Check(p, &halyard.Submit{Action: "close", Subjects: []string{"A"}}); prob != nil || a.ID != "close" {
		t.Errorf("bulk: %v %v", a, prob)
	}
	if _, prob := Check(p, &halyard.Submit{Action: "attach", Subjects: []string{"A"}}); prob == nil || prob.Subject != "A" {
		t.Errorf("not a bulk action: %v", prob)
	}
}

type noticeProvider struct {
	sideProvider
	out halyard.Outcome
}

func (p noticeProvider) Submit(context.Context, *halyard.Submit, manifest.Caps) (*halyard.Outcome, error) {
	o := p.out
	return &o, nil
}

func TestSubmitNotice(t *testing.T) {
	for _, tc := range []struct {
		out  halyard.Outcome
		want string
	}{
		{halyard.Outcome{Outcome: halyard.Stored, Notice: "Created\nTKT-9." + strings.Repeat("x", 300)}, "Created TKT-9." + strings.Repeat("x", 242)},
		{halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeStale}}, Notice: "x"}, ""},
	} {
		req := httptest.NewRequest("POST", "/submit", strings.NewReader(`{"path":"/x","position":"1","action":"close","subject":"A"}`))
		req.Header.Set("Content-Type", "application/json")
		w := serve(t, noticeProvider{out: tc.out}, Options{}, req)
		var out halyard.Outcome
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if out.Notice != tc.want {
			t.Errorf("notice %q, want %q", out.Notice, tc.want)
		}
	}
}
