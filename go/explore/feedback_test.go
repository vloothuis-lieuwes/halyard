package explore

import (
	"context"
	"errors"
	"reflect"
	"testing"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

func TestFeedback(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("open", h.KindOpen, "/item")) }})
	samples := [][]string{{"startup"}, {"startup", "first", "first"}, {"second", "first"}, {"first", "startup", "second"}}
	pos := 0
	c.Reset = func(context.Context) error { pos = 0; return nil }
	c.Feedback = func(context.Context) ([]string, error) { pos++; return samples[pos-1], nil }
	corpus := Corpus{}
	r, err := c.Extend(t.Context(), corpus, 42, 3)
	if err != nil || !reflect.DeepEqual(r.Coverage.Code, map[string]int{"first": 1, "second": 2}) ||
		len(corpus["code/first"]) != 1 || len(corpus["code/second"]) != 2 || corpus["code/startup"] != nil {
		t.Fatal(err, r, corpus)
	}
	replay, err := c.Replay(t.Context(), r.Trace)
	if err != nil || !reflect.DeepEqual(replay, r) {
		t.Fatal(err, replay)
	}
	fail := errors.New("sample unavailable")
	c.Feedback = func(context.Context) ([]string, error) {
		pos++
		if pos == 3 {
			return nil, fail
		}
		if pos == 2 {
			return []string{"new"}, nil
		}
		return nil, nil
	}
	r, err = c.Extend(t.Context(), corpus, 1, 3)
	if !errors.Is(err, fail) || corpus["code/new"] != nil || r.Failure != "" {
		t.Fatal(err, r, corpus)
	}
}

func TestFeedbackGuidesNextWalk(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("open", h.KindOpen, "/item")) }})
	corpus := Corpus{"code/a": {{Action: "missing"}}}
	if _, err := c.Extend(t.Context(), corpus, 1, 2); err != nil {
		t.Fatal(err)
	}
	c.Feedback = func(context.Context) ([]string, error) { return []string{}, nil }
	samples := func(duplicates bool) []bool {
		var picks []bool
		for seed := range uint64(40) {
			entries := Corpus{"code/a": {{Action: "missing"}}, "code/b": {{Action: "open"}}, "action/test": {{Action: "open"}}}
			if duplicates {
				entries["code/c"] = entries["code/a"]
			}
			_, err := c.Extend(t.Context(), entries, seed, 2)
			if err != nil && !errors.Is(err, ErrDiverged) {
				t.Fatal(err)
			}
			picks = append(picks, err != nil)
		}
		return picks
	}
	a, b := samples(false), samples(true)
	if !reflect.DeepEqual(a, b) {
		t.Fatal(a, b)
	}
	for _, picked := range a {
		if picked {
			return
		}
	}
	t.Fatal("no code prefix replayed")
}
