package explore

import (
	"context"
	"encoding/json"
	"errors"
	h "github.com/vloothuis-lieuwes/halyard/go"
	"reflect"
	"testing"
)

func TestExtend(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("open", h.KindOpen, "/item")) }})
	c.Properties = func() []Property { return []Property{ExpectResult("open", "navigate")} }
	corpus := Corpus{}
	r, err := c.Extend(t.Context(), corpus, 42, 12)
	if err != nil || len(corpus["property/open expects navigate"]) == 0 {
		t.Fatal(err, r, corpus)
	}
	data, _ := json.Marshal(corpus)
	var copy Corpus
	if err = json.Unmarshal(data, &copy); err != nil {
		t.Fatal(err)
	}
	a, err := c.Extend(t.Context(), corpus, 19, 15)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Extend(t.Context(), copy, 19, 15)
	if err != nil || len(a.Trace.Steps) != 15 || !reflect.DeepEqual(a, b) {
		t.Fatal(err, a, b)
	}
	if _, err = c.Replay(t.Context(), a.Trace); err != nil {
		t.Fatal(err)
	}
	bad := Corpus{"disabled": {{Action: "submit"}}}
	if _, err = c.Extend(t.Context(), bad, 1, 2); !errors.Is(err, ErrDiverged) || len(bad) != 1 {
		t.Fatal(err, bad)
	}
}

func TestShrinkText(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page { return pageAt(path, pageAction("save", h.KindSubmit, "")) }, submit: func(*h.Submit) *h.Outcome { return &h.Outcome{Outcome: h.Stored} }})
	c.Write = true
	c.Reset = func(context.Context) error { return nil }
	c.Properties = func() []Property {
		return []Property{{Name: "text", Check: func(_ context.Context, e Event) error {
			if e.Step.Values["text"] != "" {
				return errors.New("injected")
			}
			return nil
		}}}
	}
	original := Trace{Steps: []Step{{Action: "save", Values: map[string]any{"text": "🐦 long"}}}}
	report, err := c.Replay(t.Context(), original)
	if err == nil {
		t.Fatal("missing failure")
	}
	reduced, err := c.Shrink(t.Context(), report)
	if err != nil || reduced.Steps[0].Values["text"] != "🐦" || original.Steps[0].Values["text"] != "🐦 long" {
		t.Fatal(err, reduced, original)
	}
}
