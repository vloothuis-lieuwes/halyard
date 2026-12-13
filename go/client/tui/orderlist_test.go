package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// newOrder opens pickPage with its list as an order.
func newOrder(t *testing.T, s *submits, auto bool, props halyard.Props, answer func(*halyard.Submit) *halyard.Outcome) *harness {
	t.Helper()
	h := newHarness(t, pickPage(auto, props), func(x *halyard.Submit) *halyard.Outcome {
		s.add(x)
		return answer(x)
	})
	addPick(h.m.r)
	Input(h.m.r, "acme.pick", InputControl{Choices: true, Ordered: true})
	h.until(question)
	return h
}

// listed are the drawn rows of the list, without the cursor's marks.
func listed(h *harness) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(h.m.render()), "\n") {
		for _, c := range []string{"Progesterone", "Testosterone", "Oestrogen", "Nothing placed yet."} {
			if strings.Contains(l, c) {
				out = append(out, strings.Join(strings.Fields(strings.NewReplacer("│", "", "▌", "").Replace(l)), " "))
			}
		}
	}
	return out
}

func TestParseOrder(t *testing.T) {
	cs := []choice{{"a", "A"}, {"b", "B"}, {"", "None"}, {"a", "A again"}, {"c", "C"}}
	for v, want := range map[string][]int{"": nil, " , ": nil, "c,a": {4, 0}, " c , b,": {4, 1}, "a,x,a,b": {0, 1}, "\x1b,c": {4}} {
		if got := parseOrder(v, cs); !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", v, got, want)
		}
	}
}

// Enter and space place the choice under the cursor at the end, or take a
// placed one back. Each change is sent at once. An unknown and a repeated
// value of the page are left out.
func TestOrderList(t *testing.T) {
	s := &submits{}
	h := newOrder(t, s, true, halyard.Props{"value": "c, zz ,c"}, func(x *halyard.Submit) *halyard.Outcome {
		out := showing(pickPage(true, halyard.Props{"value": x.Values["q"]}))
		out.Frame.Position = fmt.Sprint(len(s.all()) + 1)
		out.Frame.Page.Position = out.Frame.Position
		return out
	})
	check := func(when string, n int, value string, want ...string) {
		t.Helper()
		h.feedUntil(func() bool { return len(s.all()) == n && h.m.top().fields["q"].pending == 0 })
		h.settle()
		if got := listed(h); !slices.Equal(got, want) {
			t.Fatalf("%s: drew %q, want %q", when, got, want)
		}
		if got := s.all(); len(got) != n || n > 0 && !maps.Equal(got[n-1].Values, map[string]any{"q": value}) {
			t.Fatalf("%s: %d submits, last %+v, want %d with %q", when, len(got), got, n, value)
		}
	}
	check("start", 0, "", "1. Oestrogen", "› · Progesterone", "· Testosterone")
	if !strings.Contains(h.footer(), "enter place") {
		t.Fatalf("footer %q", h.footer())
	}
	h.key("down")
	h.key("enter")
	check("placed b", 1, "c,b", "1. Oestrogen", "2. Testosterone", "› · Progesterone")
	h.key("space")
	check("placed a", 2, "c,b,a", "1. Oestrogen", "2. Testosterone", "› 3. Progesterone")
	if !strings.Contains(h.footer(), "enter take back") {
		t.Fatalf("footer %q", h.footer())
	}
	h.key("up")
	h.key("enter")
	check("took b back", 3, "c,a", "1. Oestrogen", "› 2. Progesterone", "· Testosterone")
	h.key("enter")
	check("took a back", 4, "c", "› 1. Oestrogen", "· Progesterone", "· Testosterone")
	h.key("enter")
	check("emptied", 5, "", "› · Progesterone", "· Testosterone", "· Oestrogen")
}

// A refused order stays in view as not saved; esc puts the page's back.
func TestOrderListRefused(t *testing.T) {
	s := &submits{}
	h := newOrder(t, s, true, halyard.Props{"value": "a"}, func(*halyard.Submit) *halyard.Outcome {
		return &halyard.Outcome{Outcome: halyard.Refused, Refused: []halyard.Problem{{Code: halyard.CodeInvalid, Path: "/values/q", Detail: "Try later"}}}
	})
	h.key("enter")
	h.feedUntil(func() bool { return len(s.all()) == 1 && h.m.top().fields["q"].pending == 0 })
	if got := listed(h); got[1] != "2. Testosterone" || !strings.Contains(ansi.Strip(h.m.render()), "Try later") {
		t.Fatalf("drew %q", got)
	}
	h.key("esc")
	if got := listed(h); got[0] != "1. Progesterone" || !strings.Contains(got[1], "· Testosterone") {
		t.Fatalf("after esc %q", got)
	}
}

// Read-only, only the order shows, and it is no cursor stop.
func TestOrderListReadonly(t *testing.T) {
	for value, want := range map[string][]string{"c,a": {"1. Oestrogen", "2. Progesterone"}, "": {"Nothing placed yet."}} {
		h := newOrder(t, &submits{}, true, halyard.Props{"value": value, "readonly": true}, nil)
		if got := listed(h); !slices.Equal(got, want) {
			t.Errorf("%q: drew %q, want %q", value, got, want)
		}
		if id := h.m.top().selectedID(); id != "n" {
			t.Errorf("selected %q, want n", id)
		}
	}
}

// In a box the list works the same, and a required order needs a choice.
func TestOrderListBox(t *testing.T) {
	r := NewRenderers()
	Input(r, "acme.pick", InputControl{Choices: true, Ordered: true})
	f := newForm("Edit", []input{{Name: "q", Label: "Steps", Type: "acme.pick", Required: true, Choices: []choice{{"a", "Alpha\x1b[2J"}, {"b", "Beta"}}}}, 80, nil)
	fd := f.fields[0].setApp(r)
	if _, problem := fd.value(true); problem == "" {
		t.Error("an empty required order passes")
	}
	m := &model{}
	for _, k := range []rune{tea.KeyDown, tea.KeyEnter, tea.KeyEnter} {
		f.update(m, tea.KeyPressMsg{Code: k})
	}
	if v, _ := fd.value(true); v != "b,a" || !fd.dirty() {
		t.Errorf("value %v", v)
	}
	out := f.view(40, 20)
	if strings.Contains(out, "\x1b[2J") || !strings.Contains(ansi.Strip(out), "› 2. Alpha") {
		t.Errorf("box:\n%s", out)
	}
	if !strings.Contains(f.hint(), "place") {
		t.Errorf("hint %q", f.hint())
	}
}
