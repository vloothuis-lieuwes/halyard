// Command halyard-demo serves a small task board over the Halyard HTTP
// binding, for the example apps. It keeps its data in memory. Every few
// seconds another user changes a task, so the stream has something to show.
//
//	go run ./cmd/halyard-demo [-addr 127.0.0.1:7730] [-chaos 4s] [-vanish 403|404]
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/server"
)

//go:embed tasks.json
var tasksManifest []byte

type task struct {
	id, title, status, priority, owner, due string
	version                                 int
	notes                                   []string
	related                                 []string
}

type store struct {
	mu       sync.Mutex
	position int
	next     int
	tasks    []*task
	hub      *server.Hub
	guess    string // the right answer given on the deck
}

var statuses = []struct{ id, label string }{{"todo", "To do"}, {"doing", "Doing"}, {"done", "Done"}}

var people = []string{"Ann", "Bo", "Chen", "Dita"}

func newStore(hub *server.Hub) *store {
	s := &store{hub: hub, position: 1}
	for _, t := range []task{
		{title: "Write the spec", status: "done", priority: "high", owner: "Ann", notes: []string{"Reviewed twice."}},
		{title: "Build the Swift client", status: "doing", priority: "high", owner: "Bo", due: "2026-12-10"},
		{title: "Draw the board", status: "doing", owner: "Chen"},
		{title: "Try magic move", status: "todo", priority: "low", notes: []string{"Needs match keys first."}},
		{title: "Ship it", status: "todo", owner: "Dita", due: "2027-01-15"},
	} {
		s.add(t)
	}
	s.tasks[3].related = []string{s.tasks[1].id}
	return s
}

func (s *store) add(t task) *task {
	s.next++
	t.id = fmt.Sprintf("T-%d", s.next)
	t.version = 1
	if t.priority == "" {
		t.priority = "normal"
	}
	s.tasks = append(s.tasks, &t)
	return &t
}

func (s *store) find(id string) *task {
	for _, t := range s.tasks {
		if t.id == id {
			return t
		}
	}
	return nil
}

// changed moves the position and wakes the streams. Call it with mu held.
func (s *store) changed() {
	s.position++
	s.hub.Notify()
}

type provider struct {
	s *store
	// vanish, when set, is what poster pages answer after SIGHUP, to try a
	// page that goes away under an open slideshow.
	vanish   error
	vanished *atomic.Bool
}

func (p provider) Shell(context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: halyard.Version, Title: "Tasks", Home: "/board", Nav: []halyard.NavItem{
		{Label: "Board", Path: "/board", Group: "Work"},
		{Label: "Gallery", Path: "/gallery", Group: "Showcase"},
		{Label: "Stories", Path: "/stories", Group: "Showcase"},
		{Label: "Deck", Path: "/deck", Group: "Showcase"},
		{Label: "About", Path: "/about", Group: "Help"},
	}}, nil
}

// Topics makes /about and the showcase pages static: they never change.
func (p provider) Topics(_ context.Context, path string) ([]string, error) {
	if path == "/about" || isShowcase(path) && !(p.vanish != nil && strings.HasPrefix(path, "/poster/")) {
		return nil, server.ErrStatic
	}
	return nil, nil
}

func (p provider) Page(_ context.Context, path string, caps manifest.Caps) (*halyard.Page, error) {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	switch {
	case path == "/board":
		return p.s.board(caps), nil
	case path == "/about":
		return about(), nil
	case path == "/deck":
		return p.s.deck(caps), nil
	case p.vanish != nil && p.vanished.Load() && strings.HasPrefix(path, "/poster/"):
		return nil, p.vanish
	case isShowcase(path):
		if p, ok := showcasePage(path, caps); ok {
			return p, nil
		}
	case strings.HasPrefix(path, "/task/"):
		if t := p.s.find(strings.TrimPrefix(path, "/task/")); t != nil {
			return p.s.item(t, caps), nil
		}
	}
	return nil, server.ErrNotFound
}

func (s *store) page(path, title string) *halyard.Page {
	return &halyard.Page{Halyard: halyard.Version, Path: path, Title: title, Position: fmt.Sprint(s.position)}
}

// block draws a task as tasks.task@1, or as halyard.entry@1 for a client without it.
func (t *task) block(caps manifest.Caps) halyard.Block {
	fields := []any{map[string]any{"field": "owner", "label": "Owner", "value": t.owner}}
	// The same key on the board and on the task's page pairs the two for a move.
	b := halyard.Block{ID: t.id, Label: t.title, Class: "task", Match: "task:" + t.id, V: map[string]string{
		"status": fmt.Sprint(t.version), "owner": fmt.Sprint(t.version),
	}}
	if caps.Has("tasks.task@1") {
		b.Type = "tasks.task@1"
		b.Props = halyard.Props{"status": t.status, "priority": t.priority, "due": t.due, "fields": fields}
		return b
	}
	fields = append(fields, map[string]any{"label": "Priority", "value": t.priority})
	if t.due != "" {
		fields = append(fields, map[string]any{"label": "Due", "value": t.due})
	}
	b.Type = "halyard.entry@1"
	b.Props = halyard.Props{"fields": fields}
	return b
}

var taskClasses = map[string]halyard.Class{"task": {Actions: []string{"move", "done", "remove"}, Edit: []string{"owner"}, Drop: []string{"*"}}}

func ownerAction() halyard.Action {
	return halyard.Action{ID: "owner", Label: "Change owner", Kind: halyard.KindSubmit, Optimistic: "set", Touches: []string{"owner"},
		Scope: halyard.Scope{Level: halyard.LevelField, Field: "owner"},
		Form:  []halyard.Input{{Name: "value", Label: "Owner", Type: "choice", Required: true, Choices: choices(people)}}}
}

func choices(values []string) []halyard.Choice {
	out := make([]halyard.Choice, len(values))
	for i, v := range values {
		out[i] = halyard.Choice{Value: v, Label: v}
	}
	return out
}

func (s *store) board(caps manifest.Caps) *halyard.Page {
	p := s.page("/board", "Board")
	for _, st := range statuses {
		m := halyard.Markup{ID: "lane:" + st.id, Kind: "halyard.section@1", Label: st.label}
		for _, t := range s.tasks {
			if t.status == st.id {
				p.Blocks = append(p.Blocks, t.block(caps))
				if m.Start == "" {
					m.Start = t.id
				}
				m.End = t.id
			}
		}
		p.Markup = append(p.Markup, m)
	}
	// An empty lane sits before the first block of the next lane that has one.
	for i := range p.Markup {
		for _, next := range p.Markup[i+1:] {
			if p.Markup[i].Start == "" && next.Start != "" {
				p.Markup[i].At = next.Start
				break
			}
		}
	}
	p.Actions = []halyard.Action{
		{ID: "open", Kind: halyard.KindOpen, Label: "Open", To: "/task/{id}", Prefetch: halyard.PrefetchVisible, Scope: halyard.Scope{Level: halyard.LevelBlock}},
		{ID: "move", Label: "Move to", Kind: halyard.KindSubmit, Optimistic: "move", Touches: []string{"status"},
			Scope: halyard.Scope{Level: halyard.LevelGesture, Gesture: halyard.GestureDrop,
				Target: &halyard.Target{Selector: map[string]string{"kind": "halyard.section@1"}}}},
		ownerAction(),
		{ID: "remove", Label: "Delete", Weight: "danger", Confirm: "Delete this task?", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelBlock}},
		{ID: "add", Label: "Add task", Weight: "main", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage},
			Form: []halyard.Input{
				{Name: "title", Label: "Title", Type: "text", Required: true},
				{Name: "priority", Label: "Priority", Type: "choice", Value: "normal", Choices: choices([]string{"low", "normal", "high"})},
				{Name: "due", Label: "Due", Type: "date"},
			}},
	}
	p.Classes = taskClasses
	return p
}

func (s *store) item(t *task, caps manifest.Caps) *halyard.Page {
	p := s.page("/task/"+t.id, t.title)
	p.Subject = t.id
	p.Blocks = []halyard.Block{t.block(caps)}
	for i, n := range t.notes {
		b := halyard.Block{ID: fmt.Sprintf("%s/note/%d", t.id, i), Label: "Note"}
		if caps.Has("tasks.note@1") {
			b.Type = "tasks.note@1"
			b.Props = halyard.Props{"text": n, "author": "Ann", "pinned": i == 0}
		} else {
			b.Type = "halyard.entry@1"
			b.Props = halyard.Props{"text": n}
		}
		p.Blocks = append(p.Blocks, b)
	}
	if len(t.notes) > 0 {
		p.Markup = []halyard.Markup{{ID: "notes", Kind: "halyard.section@1", Label: "Notes",
			Start: p.Blocks[1].ID, End: p.Blocks[len(p.Blocks)-1].ID}}
	}
	for _, id := range t.related {
		if r := s.find(id); r != nil {
			b := r.block(caps)
			b.Class = ""
			p.Blocks = append(p.Blocks, b)
			p.Links = append(p.Links, halyard.Link{ID: "rel:" + id, Kind: "halyard.related@1", From: t.id, To: id})
		}
	}
	p.Actions = []halyard.Action{
		{ID: "done", Label: "Mark done", Weight: "main", Kind: halyard.KindSubmit, Touches: []string{"status"},
			Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: t.id}}},
		ownerAction(),
		{ID: "note", Label: "Add note", Kind: halyard.KindSubmit, Scope: halyard.Scope{Level: halyard.LevelPage},
			Form: []halyard.Input{{Name: "text", Label: "Note", Type: "longtext", Required: true}}},
		{ID: "delete", Label: "Delete task", Weight: "danger", Confirm: "Delete this task?", Kind: halyard.KindSubmit,
			Scope: halyard.Scope{Level: halyard.LevelPage}},
	}
	if t.status == "done" {
		p.Actions = p.Actions[1:]
	}
	p.Classes = taskClasses
	return p
}

// deck is a short presentation, with one question that changes the page.
func (s *store) deck(caps manifest.Caps) *halyard.Page {
	p := s.page("/deck", "Deck")
	entry := func(id, label, text string) halyard.Block {
		return halyard.Block{ID: id, Type: "halyard.entry@1", Label: label, Props: halyard.Props{"text": text}}
	}
	result := "Nobody has answered yet."
	if s.guess != "" {
		result = "Right: " + s.guess + "."
	}
	p.Blocks = []halyard.Block{
		entry("welcome", "Welcome", "Use Next, or the arrow keys."),
		entry("question", "Question", "Which rope raises a sail? Choose Answer."),
		entry("result", "Result", result),
	}
	p.Markup = []halyard.Markup{
		{ID: "intro", Kind: "halyard.section@1", Label: "Introduction", Start: "welcome", End: "welcome"},
		{ID: "quiz", Kind: "halyard.section@1", Label: "Quiz", Start: "question", End: "question"},
	}
	p.Actions = []halyard.Action{{ID: "answer", Label: "Answer", Weight: "main", Kind: halyard.KindSubmit,
		Scope: halyard.Scope{Level: halyard.LevelPage},
		Form:  []halyard.Input{{Name: "text", Label: "Your answer", Type: "text", Required: true}}}}
	if caps.Has("tasks.deck@1") {
		p.Lens = "tasks.deck@1"
	}
	return p
}

func about() *halyard.Page {
	return &halyard.Page{Halyard: halyard.Version, Path: "/about", Title: "About", Position: "1", Blocks: []halyard.Block{
		{ID: "what", Type: "halyard.entry@1", Label: "What this is", Props: halyard.Props{
			"text": "A Halyard demo server. The board changes by itself every few seconds."}},
		{ID: "static", Type: "halyard.entry@1", Label: "This page", Props: halyard.Props{
			"text": "This page is static: the server answers its stream with 204."}},
	}}
}

func (p provider) Submit(ctx context.Context, sub *halyard.Submit, caps manifest.Caps) (*halyard.Outcome, error) {
	page, err := p.Page(ctx, sub.Path, caps)
	if err != nil {
		return nil, err
	}
	a, problem := server.Check(page, sub)
	if problem != nil {
		return refused(*problem), nil
	}
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	t := p.s.find(sub.Subject)
	if t == nil && sub.Subject != "" {
		return refused(halyard.Problem{Code: halyard.CodeNotFound, Detail: "The task is gone."}), nil
	}
	for _, token := range sub.Preconditions {
		if t != nil && token != fmt.Sprint(t.version) {
			return refused(halyard.Problem{Code: halyard.CodeStale, Subject: t.id, Detail: "Someone changed this task. Look again."}), nil
		}
	}
	text := func(name string) string { s, _ := sub.Values[name].(string); return strings.TrimSpace(s) }
	out := &halyard.Outcome{Outcome: "stored"}
	switch a.ID {
	case "move":
		lane := strings.TrimPrefix(sub.Target, "lane:")
		if t == nil || !slices.ContainsFunc(statuses, func(s struct{ id, label string }) bool { return s.id == lane }) {
			return refused(halyard.Problem{Code: halyard.CodeInvalid, Detail: "Pick a lane."}), nil
		}
		t.status = lane
	case "done", "owner":
		if t == nil {
			return refused(halyard.Problem{Code: halyard.CodeInvalid, Detail: "Pick a task."}), nil
		}
		if a.ID == "done" {
			t.status = "done"
			break
		}
		if !slices.Contains(people, text("value")) {
			return refused(halyard.Problem{Code: halyard.CodeInvalid, Detail: "Pick one of the people."}), nil
		}
		t.owner = text("value")
	case "add":
		if text("title") == "" {
			return refused(halyard.Problem{Code: halyard.CodeInvalid, Path: "/values/title", Detail: "A task needs a title."}), nil
		}
		priority := text("priority")
		if !slices.Contains([]string{"low", "normal", "high"}, priority) {
			priority = "normal"
		}
		n := p.s.add(task{title: text("title"), status: "todo", priority: priority, due: text("due")})
		out.Focus = n.id
	case "answer":
		if !strings.EqualFold(text("text"), "halyard") {
			return refused(halyard.Problem{Code: halyard.CodeInvalid, Detail: "Not that one. Look at the name of the protocol."}), nil
		}
		p.s.guess = "halyard"
		out.Focus = "result"
	case "note":
		if text("text") == "" {
			return refused(halyard.Problem{Code: halyard.CodeInvalid, Detail: "The note is empty."}), nil
		}
		if t = p.s.find(page.Subject); t == nil {
			return refused(halyard.Problem{Code: halyard.CodeNotFound, Detail: "The task is gone."}), nil
		}
		t.notes = append(t.notes, text("text"))
	case "remove":
		if t == nil {
			return refused(halyard.Problem{Code: halyard.CodeInvalid, Detail: "Pick a task."}), nil
		}
		p.s.tasks = slices.DeleteFunc(p.s.tasks, func(x *task) bool { return x == t })
		t = nil
	case "delete":
		if p.s.find(page.Subject) == nil {
			return refused(halyard.Problem{Code: halyard.CodeNotFound, Detail: "The task is gone."}), nil
		}
		p.s.tasks = slices.DeleteFunc(p.s.tasks, func(x *task) bool { return x.id == page.Subject })
		out.To = "/board"
	default:
		return refused(halyard.Problem{Code: halyard.CodeUnknownAction}), nil
	}
	if t != nil {
		t.version++
	}
	p.s.changed()
	return out, nil
}

func refused(p halyard.Problem) *halyard.Outcome {
	return &halyard.Outcome{Outcome: "refused", Refused: []halyard.Problem{p}}
}

// chaos changes a random task as another user would.
func (s *store) chaos(every time.Duration) {
	for range time.Tick(every) {
		s.mu.Lock()
		if len(s.tasks) > 0 {
			t := s.tasks[rand.IntN(len(s.tasks))]
			switch rand.IntN(3) {
			case 0:
				t.owner = people[rand.IntN(len(people))]
			case 1:
				t.priority = []string{"low", "normal", "high"}[rand.IntN(3)]
			default:
				// Move it to another lane, at the end, so a live page shows a move.
				t.status = statuses[rand.IntN(len(statuses))].id
				s.tasks = append(slices.DeleteFunc(s.tasks, func(x *task) bool { return x == t }), t)
			}
			t.version++
			s.changed()
		}
		s.mu.Unlock()
	}
}

func main() {
	addr := flag.String("addr", "127.0.0.1:7730", "listen `address`")
	every := flag.Duration("chaos", 4*time.Second, "change a task this often; 0: never")
	vanish := flag.Int("vanish", 0, "test switch: after SIGHUP, poster pages answer this `status` (403 or 404)")
	flag.Parse()
	if *vanish != 0 && *vanish != http.StatusForbidden && *vanish != http.StatusNotFound {
		fmt.Fprintln(os.Stderr, "-vanish takes 403 or 404")
		os.Exit(2)
	}
	var opts []func(*provider)
	if *vanish != 0 {
		opts = append(opts, vanishOnHangup(*vanish))
	}
	if err := run(*addr, *every, opts...); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// vanishOnHangup makes SIGHUP take the poster pages away.
func vanishOnHangup(status int) func(*provider) {
	return func(p *provider) {
		p.vanish = server.ErrNotFound
		if status == http.StatusForbidden {
			p.vanish = server.ErrForbidden
		}
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, syscall.SIGHUP)
		vanished, hub := p.vanished, p.s.hub
		go func() {
			for range signals {
				vanished.Store(true)
				hub.Notify()
			}
		}()
	}
}

func run(addr string, every time.Duration, opts ...func(*provider)) error {
	h, s, err := newHandler(opts...)
	if err != nil {
		return err
	}
	if every > 0 {
		go s.chaos(every)
	}
	slog.Info("halyard demo", "addr", "http://"+addr)
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// newHandler serves the demo under /halyard, with strict checks of every page.
func newHandler(opts ...func(*provider)) (http.Handler, *store, error) {
	tasks, err := manifest.Parse(tasksManifest)
	if err != nil {
		return nil, nil, err
	}
	catalog, err := manifest.NewCatalog(tasks)
	if err != nil {
		return nil, nil, err
	}
	hub := &server.Hub{}
	s := newStore(hub)
	pr := provider{s: s, vanished: &atomic.Bool{}}
	for _, o := range opts {
		o(&pr)
	}
	h, err := server.Handler(pr, server.Options{Hub: hub, Catalog: catalog, Validate: true, Heartbeat: 10 * time.Second})
	if err != nil {
		return nil, nil, err
	}
	return localOnly(http.StripPrefix("/halyard", h)), s, nil
}

// localOnly refuses requests that a web page could send from another site.
// The demo has no authentication, so it must not answer DNS rebinding (a
// foreign Host), cross-site requests (a foreign Origin), or a submit sent as
// a simple form (a body that is not JSON).
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r.Host) {
			http.Error(w, "Forbidden host.", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			if err != nil || !loopback(u.Host) {
				http.Error(w, "Forbidden origin.", http.StatusForbidden)
				return
			}
		}
		if r.Method == http.MethodPost {
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
				http.Error(w, "Send JSON.", http.StatusUnsupportedMediaType)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// loopback reports whether host, with or without a port, names this machine.
func loopback(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
