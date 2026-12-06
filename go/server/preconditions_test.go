package server

import (
	"reflect"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func preconditionPage() *halyard.Page {
	return &halyard.Page{Halyard: halyard.Version, Path: "/b", Position: "1", Subject: "board",
		Blocks: []halyard.Block{
			{ID: "t1", Type: "halyard.entry@1", V: map[string]string{"status": "s1", "priority": "p1", "a/b": "x1"}},
			{ID: "t2", Type: "halyard.entry@1"},
		},
		Markup: []halyard.Markup{{ID: "lane", Kind: "halyard.section@1", Start: "t1", End: "t2"}},
	}
}

func stale(subject, path, detail string) halyard.Problem {
	return halyard.Problem{Code: halyard.CodeStale, Path: path, Subject: subject, Detail: detail}
}

func missing(subject, path string) halyard.Problem {
	return halyard.Problem{Code: halyard.CodeInvalid, Path: path, Subject: subject, Detail: "Missing version for this field."}
}

func notBlock(subject string) []halyard.Problem {
	return []halyard.Problem{{Code: halyard.CodeInvalid, Subject: subject, Detail: "Preconditions need a block or form subject."}}
}

func TestCheckPreconditions(t *testing.T) {
	const changed = "Changed by someone else."
	cases := []struct {
		name    string
		subject string
		pre     map[string]string
		want    []halyard.Problem
	}{
		{"none", "t1", nil, nil},
		{"match", "t1", map[string]string{"status": "s1", "priority": "p1"}, nil},
		{"mismatch", "t1", map[string]string{"status": "s0"}, []halyard.Problem{stale("t1", "/fields/status", changed)}},
		{"all mismatches sorted", "t1", map[string]string{"status": "s0", "priority": "p0"},
			[]halyard.Problem{stale("t1", "/fields/priority", changed), stale("t1", "/fields/status", changed)}},
		{"no current token", "t1", map[string]string{"owner": "o1"}, []halyard.Problem{stale("t1", "/fields/owner", changed)}},
		{"block without v", "t2", map[string]string{"status": "s1"}, []halyard.Problem{stale("t2", "/fields/status", changed)}},
		{"markup subject", "lane", map[string]string{"status": "s1"}, notBlock("lane")},
		{"no subject", "", map[string]string{"status": "s1"}, notBlock("")},
		{"gone subject", "t9", map[string]string{"status": "s1"}, notBlock("t9")},
		{"none on markup", "lane", nil, nil},
		{"pointer escape", "t1", map[string]string{"a/b": "x0"}, []halyard.Problem{stale("t1", "/fields/a~1b", changed)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &halyard.Submit{Path: "/b", Action: "move", Subject: tc.subject, Preconditions: tc.pre}
			if got := CheckPreconditions(preconditionPage(), s); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRequirePreconditions(t *testing.T) {
	a := &halyard.Action{ID: "move", Kind: halyard.KindSubmit, Touches: []string{"status", "owner", "priority", "status"}}
	cases := []struct {
		name    string
		subject string
		pre     map[string]string
		want    []halyard.Problem
	}{
		{"all sent", "t1", map[string]string{"status": "s1", "priority": "p1"}, nil},
		{"stale token still counts as sent", "t1", map[string]string{"status": "s0", "priority": "p0"}, nil},
		{"none sent", "t1", nil,
			[]halyard.Problem{missing("t1", "/fields/priority"), missing("t1", "/fields/status")}},
		{"one missing", "t1", map[string]string{"status": "s1"}, []halyard.Problem{missing("t1", "/fields/priority")}},
		{"block without v", "t2", nil, nil},
		{"markup subject", "lane", nil, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &halyard.Submit{Path: "/b", Action: "move", Subject: tc.subject, Preconditions: tc.pre}
			if got := RequirePreconditions(preconditionPage(), a, s); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := RequirePreconditions(preconditionPage(), &halyard.Action{ID: "x"}, &halyard.Submit{Subject: "t1"}); got != nil {
		t.Fatalf("no touches: %+v", got)
	}
	bad := preconditionPage()
	bad.Blocks = append(bad.Blocks, bad.Blocks[0])
	if got := RequirePreconditions(bad, a, &halyard.Submit{Subject: "t1"}); len(got) != 1 || got[0].Code != halyard.CodeInvalid {
		t.Fatalf("invalid page: %+v", got)
	}
}

func TestBulkPreconditions(t *testing.T) {
	p := preconditionPage()
	p.Blocks = append(p.Blocks, halyard.Block{ID: "t3", Type: "halyard.entry@1", V: map[string]string{"status": "s3"}})
	p.Markup[0].End = "t3"
	s := &halyard.Submit{Action: "close", Subjects: []string{"t3", "t1"}, SubjectPreconditions: map[string]map[string]string{
		"t1": {"status": "old"},
		"t3": {"status": "s3"},
	}}
	want := []halyard.Problem{stale("t1", "/fields/status", "Changed by someone else.")}
	if got := CheckPreconditions(p, s); !reflect.DeepEqual(got, want) {
		t.Fatalf("CheckPreconditions = %v, want %v", got, want)
	}
	a := &halyard.Action{ID: "close", Kind: halyard.KindSubmit, Touches: []string{"status"}}
	s.SubjectPreconditions = map[string]map[string]string{"t1": {"status": "s1"}}
	want = []halyard.Problem{missing("t3", "/fields/status")}
	if got := RequirePreconditions(p, a, s); !reflect.DeepEqual(got, want) {
		t.Fatalf("RequirePreconditions = %v, want %v", got, want)
	}
}
