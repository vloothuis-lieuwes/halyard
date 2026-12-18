package explore

import (
	"context"
	"strings"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

func TestDirected(t *testing.T) {
	f := fixture{page: func(path string) *h.Page {
		if path == "/" {
			return pageAt(path, pageAction("other", h.KindOpen, "/other"), pageAction("via", h.KindOpen, "/form"))
		}
		return pageAt(path, pageAction("finish", h.KindOpen, "/end"))
	}}
	c := config(f)
	c.Model = Model{}
	_, err := c.Replay(t.Context(), Trace{Steps: []Step{{Action: "via"}, {Action: "finish"}}})
	if err != nil {
		t.Fatal(err)
	}
	c.Guide = Guidance{Action: "finish", Path: "/form"}
	for seed := range uint64(20) {
		r, err := c.Explore(t.Context(), seed, 2)
		if err != nil || r.Trace.Steps[0].Action != "via" || r.Trace.Steps[1].Action != "finish" {
			t.Fatal(r, err)
		}
	}
	c.Allow = func(_ *h.Page, s Step) bool { return s.Action != "via" }
	r, err := c.Explore(t.Context(), 3, 1)
	if err != nil || r.Trace.Steps[0].Action == "via" {
		t.Fatal(r, err)
	}
}

func TestDirectedCode(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("near", h.KindOpen, "/near")) }})
	corpus := Corpus{"code/a": {{Op: "refresh"}}, "code/b": {{Action: "near"}}}
	c.Guide.Distance = map[string]int{"a": 8, "b": 1, "unseen": 0}
	if _, err := c.Extend(t.Context(), corpus, 42, 2); err == nil {
		t.Fatal("missing feedback")
	}
	c.Feedback = func(context.Context) ([]string, error) { return []string{}, nil }
	r, err := c.Extend(t.Context(), corpus, 42, 2)
	if err != nil || r.Trace.Steps[0].Action != "near" {
		t.Fatal(r, err)
	}
}
func TestFollowIDs(t *testing.T) {
	f := fixture{page: func(path string) *h.Page {
		if path == "/" {
			return pageAt(path, pageAction("create", h.KindSubmit, ""))
		}
		return pageAt(path, pageAction("edit:i10", h.KindOpen, "/old"), pageAction("edit:i1", h.KindOpen, "/new"))
	}, submit: func(*h.Submit) *h.Outcome {
		return &h.Outcome{Outcome: h.Stored, To: "/list", Choice: &h.Choice{Value: "item:i1"}}
	}}
	c := config(f)
	c.Write = true
	c.Guide.Follow = true
	for seed := range uint64(20) {
		r, err := c.Extend(t.Context(), Corpus{"create": {{Action: "create"}}}, seed, 2)
		if err != nil || r.Trace.Steps[1].Action != "edit:i1" {
			t.Fatal(err, r.Trace)
		}
	}
	var refs references
	refs.observe(Step{Result: h.Refused, Choice: "bad"})
	if refs.matches(Step{Subject: "bad"}) {
		t.Fatal("refusal created a dependency")
	}
}
func TestRoleRules(t *testing.T) {
	viewer := fixture{page: func(path string) *h.Page { return pageAt(path) }}
	editor := fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("save", h.KindSubmit, "")) }, submit: func(*h.Submit) *h.Outcome { return &h.Outcome{Outcome: h.Stored} }}
	c := config(viewer)
	c.Clients = append(c.Clients, editor)
	c.Roles = []RoleRule{{Role: "reader", Path: "/", Action: "save", Hidden: true}, {Role: "editor", Actor: 1, Path: "/", Action: "save", Result: h.Stored}}
	r, err := c.Explore(t.Context(), 1, 0)
	if err != nil || len(r.Coverage.Roles) != 2 {
		t.Fatal(err, r)
	}
	c.Write = true
	trace := Trace{Steps: []Step{{Actor: 1, Action: "save"}}}
	r, err = c.Replay(t.Context(), trace)
	if err != nil || r.Coverage.Roles[c.Roles[1].key(1)] != 1 {
		t.Fatal(err, r)
	}
	c.Roles[1].Result = h.Refused
	r, err = c.Replay(t.Context(), trace)
	if err == nil || !strings.HasPrefix(r.Failure, "outcome/") {
		t.Fatal(err, r)
	}
	c.Clients[0] = editor
	c.Write = false
	r, err = c.Explore(t.Context(), 1, 0)
	if err == nil || !strings.HasPrefix(r.Failure, "visibility/") {
		t.Fatal(err, r)
	}
}

func TestDirectedReleasesTarget(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page {
		return pageAt(path, pageAction("goal", h.KindOpen, "/"), pageAction("other", h.KindOpen, "/"))
	}})
	c.Guide.Action = "goal"
	r, err := c.Explore(t.Context(), 42, 2)
	if err != nil || r.Trace.Steps[0].Action != "goal" || r.Trace.Steps[1].Action == "goal" {
		t.Fatal(r.Trace, err)
	}
}
