package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

// refProvider is a reference provider with a real access check. Ann may
// close A and B; Bob may close only A and may not upload. Submits resolve
// the action with Check, authorize each subject and claim upload ids.
type refProvider struct {
	tokens *UploadTokens[string]
	mu     *sync.Mutex
	stored *[]string
	calls  *int
}

func newRef() refProvider {
	return refProvider{tokens: &UploadTokens[string]{}, mu: &sync.Mutex{}, stored: &[]string{}, calls: new(int)}
}

func (refProvider) Shell(context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: "2.1", Title: "App"}, nil
}

func (refProvider) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	block := halyard.Scope{Level: halyard.LevelBlock}
	return &halyard.Page{Halyard: "2.1", Path: path, Position: "1",
		Blocks: []halyard.Block{
			{ID: "A", Type: "halyard.entry@1", Class: "c"},
			{ID: "B", Type: "halyard.entry@1", Class: "c"},
		},
		Classes: map[string]halyard.Class{"c": {Actions: []string{"close", "attach", "link"}}},
		Actions: []halyard.Action{
			{ID: "close", Label: "Close", Kind: halyard.KindSubmit, Scope: block, Many: true},
			{ID: "attach", Label: "Attach", Kind: halyard.KindSubmit, Scope: block, Form: []halyard.Input{{Name: "f", Label: "File", Type: halyard.InputFile}}},
			{ID: "link", Label: "Project", Kind: halyard.KindSubmit, Scope: block, Form: []halyard.Input{{Name: "p", Label: "Project", Type: halyard.InputRelation, Source: "/projects"}}},
		}}, nil
}

// mayLink is the relation re-check: Bob cannot see P2 and may see but not
// link P4; P9 does not exist.
func mayLink(user, id string) bool {
	return id == "P1" || user == "Bearer ann" && (id == "P2" || id == "P4")
}

func mayClose(user, id string) bool { return user == "Bearer ann" || id == "A" }

func (p refProvider) Submit(ctx context.Context, s *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error) {
	pg, _ := p.Page(ctx, s.Path, caps)
	a, prob := Check(pg, s)
	if prob != nil {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{*prob}}, nil
	}
	user := Authorization(ctx)
	switch a.ID {
	case "close":
		subjects := s.Subjects
		if len(subjects) == 0 {
			subjects = []string{s.Subject}
		}
		// Authorize every subject before storing any (spec 6.8).
		for _, id := range subjects {
			if !mayClose(user, id) {
				return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeForbidden, Subject: id, Detail: "You may not close this."}}}, nil
			}
		}
		p.mu.Lock()
		*p.stored = append(*p.stored, subjects...)
		p.mu.Unlock()
	case "attach":
		v, prob := p.tokens.Claim(user, s, "f")
		if prob != nil {
			return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{*prob}}, nil
		}
		p.mu.Lock()
		*p.stored = append(*p.stored, s.Subject+"<-"+v)
		p.mu.Unlock()
	case "link":
		// The same problem for a missing, hidden and forbidden target
		// (spec 6.5.2, 15).
		id, _ := s.Values["p"].(string)
		if !mayLink(user, id) {
			return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeInvalid, Path: "/values/p", Detail: "Pick a project from the list."}}}, nil
		}
		p.mu.Lock()
		*p.stored = append(*p.stored, s.Subject+"->"+id)
		p.mu.Unlock()
	}
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

func (p refProvider) AuthorizeUpload(ctx context.Context, _ *http.Request) error {
	user := Authorization(ctx)
	if user != "Bearer ann" {
		return ErrForbidden
	}
	return p.tokens.Room(user)
}

func (p refProvider) Upload(ctx context.Context, name, _ string, body io.Reader, _ int64) (string, error) {
	*p.calls++
	b, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	return p.tokens.Store(Authorization(ctx), name+":"+string(b))
}

func submitAs(t *testing.T, p Provider, user, body string) halyard.Outcome {
	t.Helper()
	req := httptest.NewRequest("POST", "/submit?caps=many@1,upload@1", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", user)
	w := serve(t, p, Options{}, req)
	var out halyard.Outcome
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	return out
}

func TestBulkSubmitRefusesOneSubject(t *testing.T) {
	p := newRef()
	out := submitAs(t, p, "Bearer bob", `{"path":"/x","action":"close","subjects":["A","B"]}`)
	if out.Outcome != halyard.Refused || len(out.Refused) != 1 || out.Refused[0].Code != halyard.CodeForbidden || out.Refused[0].Subject != "B" {
		t.Errorf("outcome %+v", out)
	}
	if len(*p.stored) != 0 {
		t.Errorf("stored %v after a refusal", *p.stored)
	}
	out = submitAs(t, p, "Bearer bob", `{"path":"/x","action":"close","subjects":["A","Z"]}`)
	if out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeUnknownAction || out.Refused[0].Subject != "Z" {
		t.Errorf("missing subject: %+v", out)
	}
	out = submitAs(t, p, "Bearer ann", `{"path":"/x","action":"close","subjects":["A","B"]}`)
	if out.Outcome != halyard.Stored || strings.Join(*p.stored, ",") != "A,B" {
		t.Errorf("ann: %+v, stored %v", out, *p.stored)
	}
}

func TestRelationRecheck(t *testing.T) {
	p := newRef()
	var first []byte
	for _, id := range []string{"P2", "P4", "P9"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/submit", strings.NewReader(`{"path":"/x","action":"link","subject":"A","values":{"p":"`+id+`"}}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer bob")
		h, _ := Handler(p, Options{})
		h.ServeHTTP(w, req)
		if first == nil {
			first = w.Body.Bytes()
			if !strings.Contains(string(first), `"path":"/values/p"`) || !strings.Contains(string(first), `"refused"`) {
				t.Fatalf("%s", first)
			}
		} else if string(first) != w.Body.String() {
			t.Errorf("%s answers differently: %s vs %s", id, w.Body, first)
		}
	}
	if out := submitAs(t, p, "Bearer bob", `{"path":"/x","action":"link","subject":"A","values":{"p":"P1"}}`); out.Outcome != halyard.Stored {
		t.Errorf("P1: %+v", out)
	}
	if strings.Join(*p.stored, ",") != "A->P1" {
		t.Errorf("stored %v", *p.stored)
	}
}

func TestUploadRefusedBeforeBody(t *testing.T) {
	p := newRef()
	req := uploadRequest(t, "a.txt", "x")
	req.Header.Set("Authorization", "Bearer bob")
	body := &countingReader{r: req.Body}
	req.Body = body
	w := serve(t, p, Options{}, req)
	if w.Code != 403 || !strings.Contains(w.Body.String(), `"forbidden"`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if body.n != 0 || *p.calls != 0 {
		t.Errorf("read %d bytes, %d Upload calls before refusing", body.n, *p.calls)
	}
}

type countingReader struct {
	r io.ReadCloser
	n int
}

func (c *countingReader) Read(b []byte) (int, error) {
	n, err := c.r.Read(b)
	c.n += n
	return n, err
}

func (c *countingReader) Close() error { return c.r.Close() }

func TestUploadContentLengthBeforeRead(t *testing.T) {
	p := newRef()
	req := uploadRequest(t, "a.txt", "x")
	req.ContentLength = 1 << 40
	body := &countingReader{r: req.Body}
	req.Body = body
	if w := serve(t, p, Options{MaxUpload: 10}, req); w.Code != 413 || body.n != 0 {
		t.Errorf("%d, read %d", w.Code, body.n)
	}
}

func TestUploadHeaderOnce(t *testing.T) {
	p := newRef()
	req := uploadRequest(t, "a.txt", "x")
	req.Header.Add(halyard.UploadHeader, "1")
	if w := serve(t, p, Options{}, req); w.Code != 400 {
		t.Errorf("repeated header: %d", w.Code)
	}
	req = uploadRequest(t, "a.txt", "x")
	req.Header.Set(halyard.UploadHeader, "1, 1")
	if w := serve(t, p, Options{}, req); w.Code != 400 {
		t.Errorf("joined header: %d", w.Code)
	}
}

func TestUploadTooMany(t *testing.T) {
	p := newRef()
	p.tokens.PerOwner = 1
	if w := serve(t, p, Options{}, uploadRequest(t, "a.txt", "x")); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	w := serve(t, p, Options{}, uploadRequest(t, "b.txt", "y"))
	if w.Code != 429 || !strings.Contains(w.Body.String(), `"unavailable"`) || *p.calls != 1 {
		t.Errorf("%d %s, %d calls", w.Code, w.Body, *p.calls)
	}
}

func TestSubmitClaimsUpload(t *testing.T) {
	now := time.Unix(0, 0)
	p := newRef()
	p.tokens.now = func() time.Time { return now }
	upload := func() string {
		w := serve(t, p, Options{}, uploadRequest(t, "a.txt", "hi"))
		var up halyard.Upload
		if err := json.Unmarshal(w.Body.Bytes(), &up); err != nil || w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return up.ID
	}
	attach := func(user, id string) halyard.Outcome {
		b, _ := json.Marshal(map[string]any{"path": "/x", "action": "attach", "subject": "A", "values": map[string]any{"f": id}})
		return submitAs(t, p, user, string(b))
	}
	refusedAtF := func(name string, out halyard.Outcome) {
		t.Helper()
		if out.Outcome != halyard.Refused || len(out.Refused) != 1 || out.Refused[0].Code != halyard.CodeInvalid || out.Refused[0].Path != "/values/f" {
			t.Errorf("%s: %+v", name, out)
		}
	}
	id := upload()
	refusedAtF("foreign", attach("Bearer bob", id))
	refusedAtF("unknown", attach("Bearer ann", NewUploadID()))
	refusedAtF("not a string", submitAs(t, p, "Bearer ann", `{"path":"/x","action":"attach","subject":"A","values":{"f":7}}`))
	if out := attach("Bearer ann", id); out.Outcome != halyard.Stored {
		t.Errorf("owner: %+v", out)
	}
	refusedAtF("used twice", attach("Bearer ann", id))
	id = upload()
	now = now.Add(UploadTTL)
	refusedAtF("expired", attach("Bearer ann", id))
	if strings.Join(*p.stored, ",") != "A<-a.txt:hi" {
		t.Errorf("stored %v", *p.stored)
	}
}

func TestUploadTokensCaps(t *testing.T) {
	now := time.Unix(0, 0)
	tk := &UploadTokens[int]{PerOwner: 2, Total: 3, now: func() time.Time { return now }}
	a1, _ := tk.Store("ann", 1)
	if _, err := tk.Store("ann", 2); err != nil {
		t.Fatal(err)
	}
	if _, err := tk.Store("ann", 3); !errors.Is(err, ErrTooManyUploads) || tk.Room("ann") == nil {
		t.Errorf("per owner: %v", err)
	}
	if tk.Put("ann", 3) != "" {
		t.Error("Put went over the cap")
	}
	if _, err := tk.Store("bob", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := tk.Store("cat", 1); !errors.Is(err, ErrTooManyUploads) {
		t.Errorf("total: %v", err)
	}
	if _, ok := tk.Take("ann", a1); !ok {
		t.Fatal("take")
	}
	if err := tk.Room("ann"); err != nil {
		t.Errorf("a take frees room: %v", err)
	}
	now = now.Add(UploadTTL)
	if _, err := tk.Store("cat", 1); err != nil || len(tk.m) != 1 || len(tk.owners) != 1 {
		t.Errorf("expiry frees room: %v, %d ids, %d owners", err, len(tk.m), len(tk.owners))
	}
}

func TestUploadTokensOnExpire(t *testing.T) {
	now := time.Unix(0, 0)
	var gone []string
	tk := &UploadTokens[string]{now: func() time.Time { return now },
		OnExpire: func(owner, v string) { gone = append(gone, owner+":"+v) }}
	taken, _ := tk.Store("ann", "taken")
	_, _ = tk.Store("ann", "left")
	now = now.Add(time.Minute)
	_, _ = tk.Store("bob", "later")
	tk.Take("ann", taken)
	now = now.Add(UploadTTL - time.Minute)
	tk.Sweep()
	if strings.Join(gone, ",") != "ann:left" {
		t.Errorf("after the first hour: %v", gone)
	}
	now = now.Add(time.Minute)
	tk.Sweep()
	tk.Sweep()
	if strings.Join(gone, ",") != "ann:left,bob:later" {
		t.Errorf("each once: %v", gone)
	}
}

func TestUploadTokensRun(t *testing.T) {
	now := time.Unix(0, 0)
	var mu sync.Mutex
	done := make(chan string, 1)
	tk := &UploadTokens[string]{
		now:      func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		OnExpire: func(_, v string) { done <- v }}
	_, _ = tk.Store("ann", "x")
	mu.Lock()
	now = now.Add(UploadTTL)
	mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go tk.Run(ctx, time.Millisecond)
	select {
	case v := <-done:
		if v != "x" {
			t.Error(v)
		}
	case <-time.After(5 * time.Second):
		t.Error("Run did not sweep")
	}
}

func TestUploadTokensQueueBounded(t *testing.T) {
	tk := &UploadTokens[int]{}
	for i := range 100000 {
		id, err := tk.Store("ann", i)
		if err != nil {
			t.Fatal(err)
		}
		tk.Take("ann", id)
	}
	if len(tk.queue)-tk.head > 2*len(tk.m)+64 {
		t.Errorf("queue holds %d taken ids", len(tk.queue)-tk.head)
	}
}

func TestSubmitHostileTypes(t *testing.T) {
	for _, body := range []string{
		`{"path":"/x","action":"close","subjects":"A"}`,
		`{"path":"/x","action":"close","subjects":[1]}`,
		`{"path":"/x","action":"close","subjects":{"0":"A"}}`,
	} {
		req := httptest.NewRequest("POST", "/submit", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if w := serve(t, newRef(), Options{}, req); w.Code != 400 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	for _, body := range []string{
		`{"path":"/x","action":"close","subjects":["A","A"]}`,
		`{"path":"/x","action":"close","subjects":[""]}`,
		`{"path":"/x","action":"close","subjects":[null]}`,
		`{"path":"/x","action":"close","subject":"A","subjects":["B"]}`,
	} {
		if out := submitAs(t, newRef(), "Bearer ann", body); out.Outcome != halyard.Refused || out.Refused[0].Code != halyard.CodeInvalid {
			t.Errorf("%s: %+v", body, out)
		}
	}
}

func TestCheckBulkTime(t *testing.T) {
	block := halyard.Scope{Level: halyard.LevelBlock}
	p := &halyard.Page{Halyard: "2.1", Path: "/x", Position: "1",
		Classes: map[string]halyard.Class{"c": {Actions: []string{"close"}}},
		Actions: []halyard.Action{{ID: "close", Label: "Close", Kind: halyard.KindSubmit, Scope: block, Many: true}}}
	s := &halyard.Submit{Action: "close"}
	for i := range halyard.MaxSubjects {
		id := fmt.Sprintf("B%d", i)
		p.Blocks = append(p.Blocks, halyard.Block{ID: id, Type: "halyard.entry@1", Class: "c"})
		s.Subjects = append(s.Subjects, id)
	}
	start := time.Now()
	if _, prob := Check(p, s); prob != nil {
		t.Fatal(prob)
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Errorf("Check of %d subjects took %v", halyard.MaxSubjects, d)
	}
}

// noAuth takes uploads without UploadAuthorizer.
type noAuth struct{ sideProvider }

func (noAuth) AuthorizeUpload() {} // a different signature: not an UploadAuthorizer

func TestUploaderNeedsAuthorizer(t *testing.T) {
	if _, err := Handler(noAuth{}, Options{}); err == nil || !strings.Contains(err.Error(), "UploadAuthorizer") {
		t.Errorf("Handler: %v", err)
	}
}

func TestUploadTokensNeedOwner(t *testing.T) {
	tk := &UploadTokens[int]{}
	if id, err := tk.Store("", 1); !errors.Is(err, ErrForbidden) || id != "" {
		t.Errorf("Store with no owner: %q %v", id, err)
	}
	if err := tk.Room(""); !errors.Is(err, ErrForbidden) {
		t.Errorf("Room with no owner: %v", err)
	}
	id, _ := tk.Store("ann", 1)
	if _, ok := tk.Take("", id); ok {
		t.Error("Take with no owner")
	}
	if _, ok := tk.Take("ann", id); !ok {
		t.Error("a take with no owner used up the id")
	}
}

func TestUploadNoOwnerForbidden(t *testing.T) {
	p := newRef()
	req := uploadRequest(t, "a.txt", "x")
	req.Header.Del("Authorization")
	if w := serve(t, p, Options{}, req); w.Code != 403 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// endless is a body that never ends; it counts what was read.
type endless struct{ n int64 }

func (e *endless) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'x'
	}
	e.n += int64(len(b))
	return len(b), nil
}

func (*endless) Close() error { return nil }

func TestUploadChunkedCutOff(t *testing.T) {
	p := newRef()
	const max = 10
	req := uploadRequest(t, "a.txt", "x")
	head := "--B\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.txt\"\r\n\r\n"
	body := &endless{}
	req.Body = io.NopCloser(io.MultiReader(strings.NewReader(head), body))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=B")
	req.ContentLength = -1
	w := serve(t, p, Options{MaxUpload: max}, req)
	if w.Code != 413 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if limit := int64(max + uploadMemory + 64<<10); body.n > limit {
		t.Errorf("read %d bytes, limit %d", body.n, limit)
	}
	if *p.calls != 0 {
		t.Error("Upload was called")
	}
}

func multipartBody(t *testing.T, parts []struct{ field, file, body string }) (*http.Request, int) {
	t.Helper()
	var buf strings.Builder
	for _, p := range parts {
		buf.WriteString("--B\r\nContent-Disposition: form-data; name=\"" + p.field + "\"")
		if p.file != "" {
			buf.WriteString("; filename=\"" + p.file + "\"")
		}
		buf.WriteString("\r\n\r\n" + p.body + "\r\n")
	}
	buf.WriteString("--B--\r\n")
	req := httptest.NewRequest("POST", "/upload", strings.NewReader(buf.String()))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=B")
	req.Header.Set(halyard.UploadHeader, "1")
	req.Header.Set("Authorization", "Bearer ann")
	return req, buf.Len()
}

type part = struct{ field, file, body string }

func TestUploadOneFilePartOnly(t *testing.T) {
	cases := map[string][]part{
		"a part after the file": {{"file", "a.txt", "x"}, {"note", "", "y"}},
		"a second file":         {{"file", "a.txt", "x"}, {"file", "b.txt", "y"}},
		"a part before":         {{"note", "", "y"}, {"file", "a.txt", "x"}},
		"file without a name":   {{"file", "", "x"}},
	}
	for name, parts := range cases {
		p := newRef()
		req, _ := multipartBody(t, parts)
		if w := serve(t, p, Options{}, req); w.Code != 400 || *p.calls != 0 {
			t.Errorf("%s: %d %s, %d calls", name, w.Code, w.Body, *p.calls)
		}
	}
	p := newRef()
	req, _ := multipartBody(t, []part{{"file", "a.txt", "hello"}})
	if w := serve(t, p, Options{}, req); w.Code != 200 {
		t.Errorf("one file part: %d %s", w.Code, w.Body)
	}
}

// TestUploadManyTinyParts sends about MaxUpload bytes as thousands of tiny
// parts, after or instead of the file part. The handler stops at the
// second part: time, memory and temporary files stay small.
func TestUploadManyTinyParts(t *testing.T) {
	const max = 1 << 20
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	tiny := make([]part, 0, 20000)
	for len(tiny) < 20000 {
		tiny = append(tiny, part{"n", "", "y"})
	}
	for name, parts := range map[string][]part{
		"file first": append([]part{{"file", "a.txt", "x"}}, tiny...),
		"file last":  append(append([]part{}, tiny...), part{"file", "a.txt", "x"}),
		"many files": func() []part {
			out := make([]part, 14000)
			for i := range out {
				out[i] = part{"file", "f", "y"}
			}
			return out
		}(),
	} {
		p := newRef()
		req, n := multipartBody(t, parts)
		if n < max/2 || n > max {
			t.Fatalf("%s: body of %d bytes", name, n)
		}
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		start := time.Now()
		w := serve(t, p, Options{MaxUpload: max}, req)
		d := time.Since(start)
		runtime.ReadMemStats(&after)
		if w.Code != 400 || *p.calls != 0 {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
		if d > 200*time.Millisecond {
			t.Errorf("%s: took %v", name, d)
		}
		if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 2*max {
			t.Errorf("%s: allocated %d bytes", name, alloc)
		}
		if left, _ := os.ReadDir(tmp); len(left) != 0 {
			t.Errorf("%s: %d temporary files left", name, len(left))
		}
	}
}
