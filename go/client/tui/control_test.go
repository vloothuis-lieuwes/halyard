package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// flips draws entries as cards: the label, then "front" or the text. The
// actions show on the back only.
func flips(r *Renderers) {
	back := func(it Item[baseline.EntryV1]) bool { b, _ := it.State.(bool); return b }
	Block(r, baseline.TypeEntryV1, baseline.DecodeEntryV1, func(it Item[baseline.EntryV1]) string {
		if back(it) {
			return it.Block.Label + " back " + it.Props.Text
		}
		return it.Block.Label + " front"
	}, WithControl(BlockControl[baseline.EntryV1]{
		Start: func(Item[baseline.EntryV1]) any { return false },
		Reset: func(it Item[baseline.EntryV1]) string { return it.Props.Text },
		// "q" and "j" are the app's own.
		Keys: func(Item[baseline.EntryV1]) []KeyHint {
			return []KeyHint{{Keys: []string{"enter", "space", "q", "j"}, Label: "flip"}}
		},
		Key: func(it Item[baseline.EntryV1], key string) any { return !back(it) },
		Offers: func(it Item[baseline.EntryV1], _ *halyard.Action) bool {
			if it.Props.Text == "panic" {
				panic("offers")
			}
			return back(it)
		},
	}))
}

// cardsPage has cards with the actions knew (key w) and later, which opens
// a page. A header around a card has the same actions in reach.
func cardsPage(cards ...halyard.Block) *halyard.Page {
	p := testPage("/cards", "Cards", cards...)
	for i := range p.Blocks {
		p.Blocks[i].Class = "card"
	}
	p.Classes = map[string]halyard.Class{"card": {Actions: []string{"knew", "later"}}}
	scope := halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{Selector: map[string]string{"class": "card"}}}
	p.Actions = []halyard.Action{
		{ID: "knew", Label: "Knew it", Kind: halyard.KindSubmit, Key: "w", Scope: scope},
		{ID: "later", Label: "Read more", Kind: halyard.KindOpen, To: "/more", Scope: scope},
	}
	return p
}

// cardLens draws its blocks with their views and keeps what it drew until
// its page changes.
type cardLens struct {
	testLens
	drawn string
}

func (l *cardLens) SetPage(p *LensPage) { l.testLens.SetPage(p); l.drawn = "" }

func (l *cardLens) View(width, _ int, _ LensState) string {
	if l.drawn == "" {
		for i := range l.p.Page.Blocks {
			l.drawn += l.env.Renderers.DrawBlock(&l.p.Page.Blocks[i], width, i == l.sel) + "\n"
		}
	}
	return l.drawn
}

func card(id, text string) halyard.Block {
	b := entry(id, "Card "+id)
	b.Props = halyard.Props{"text": text}
	return b
}

func cardsHarness(t *testing.T, p *halyard.Page) (*harness, *server) {
	t.Helper()
	s := &server{pages: map[string]*halyard.Page{"/cards": p, "/more": testPage("/more", "More")}}
	s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/cards"}
	r := NewRenderers()
	r.Vocabulary(testManifest)
	flips(r)
	Lens(r, "t.strip@1", func(p *halyard.Page) bool { return true }, func(env LensEnv) LensView {
		return &cardLens{testLens: testLens{env: env}}
	})
	h := newMulti(t, s, r)
	h.until("front")
	return h, s
}

// shows checks that the screen has want and none of not.
func shows(t *testing.T, h *harness, when, want string, not ...string) {
	t.Helper()
	screen := ansi.Strip(h.m.render())
	if !strings.Contains(screen, want) {
		t.Fatalf("%s: no %q:\n%s", when, want, screen)
	}
	for _, n := range not {
		if strings.Contains(screen, n) {
			t.Fatalf("%s: shows %q:\n%s", when, n, screen)
		}
	}
}

// On the front, the actions are in no menu, key bar or help and their keys
// are dead. Enter and space change the state; then the actions work.
func TestBlockControl(t *testing.T) {
	for _, lens := range []string{"", "t.strip@1"} {
		t.Run("lens "+lens, func(t *testing.T) {
			p := cardsPage(card("a", "heart"), card("b", "lung"))
			p.Lens = lens
			h, s := cardsHarness(t, p)
			shows(t, h, "front", "Card a front", "heart", "Knew it", "Read more", "actions", "front ›")
			shows(t, h, "front", "enter/space flip")
			h.key("w")
			h.key("a")
			if h.m.menu != nil || len(s.submits) != 0 {
				t.Fatal("an action ran or showed on the front")
			}
			h.key("?")
			shows(t, h, "help on the front", "flip", "Knew it")
			h.key("esc")

			h.key("enter")
			shows(t, h, "back", "Card a back heart")
			shows(t, h, "back", "Card b front")
			shows(t, h, "back", "w Knew it · a actions · enter/space flip")
			h.key("a")
			shows(t, h, "menu", "Read more")
			h.key("esc")
			h.key("?")
			shows(t, h, "help on the back", "Knew it")
			h.key("esc")
			h.key("space")
			shows(t, h, "front again", "Card a front", "Knew it")
			h.key("space")
			h.key("w")
			h.feedUntil(func() bool { return s.lastSubmit().Action == "knew" })
			if got := s.lastSubmit().Subject; got != "a" {
				t.Fatalf("subject %q", got)
			}
		})
	}
}

// The state starts again for other content and for another id, before the
// card is drawn. The same page keeps it.
func TestBlockControlResets(t *testing.T) {
	h, s := cardsHarness(t, cardsPage(card("a", "heart")))
	load := func(p *halyard.Page) {
		t.Helper()
		s.mu.Lock()
		p.Position = fmt.Sprint(len(s.queries) + 10)
		s.pages["/cards"] = p
		s.mu.Unlock()
		pv := h.m.top()
		go func() { _ = pv.sess.Load(h.m.ctx) }()
		h.feedUntil(func() bool { return pv.page.Position == p.Position })
	}
	h.key("enter")
	shows(t, h, "flipped", "back heart")
	load(cardsPage(card("a", "heart")))
	shows(t, h, "same card", "back heart")
	// The action menu stays open over the next card: its action is dead.
	h.key("a")
	load(cardsPage(card("a", "lung")))
	h.key("enter")
	h.settle()
	if len(s.submits) != 0 || h.m.menu != nil {
		t.Fatalf("%d submits for a card on its front", len(s.submits))
	}
	shows(t, h, "other content", "Card a front", "a back")
	h.key("enter")
	shows(t, h, "flipped", "back lung")
	load(cardsPage(card("b", "lung")))
	shows(t, h, "other id", "Card b front", "b back")
	if pv := h.m.top(); pv.selectedID() != "b" || len(pv.rs.states) != 1 {
		t.Fatalf("selected %q, states %v", pv.selectedID(), pv.rs.states)
	}
}

// A header never shows an action that its only card holds back.
func TestBlockControlHeader(t *testing.T) {
	p := cardsPage(card("a", "heart"))
	p.Markup = []halyard.Markup{{ID: "s", Kind: baseline.TypeSectionV1, Label: "Round 1", Start: "a", End: "a"}}
	p.Actions = append(p.Actions, halyard.Action{ID: "read", Label: "Read this", Kind: halyard.KindOpen, To: "/more",
		Scope: halyard.Scope{Level: halyard.LevelMarkup, Target: &halyard.Target{Selector: map[string]string{"kind": baseline.TypeSectionV1}}}})
	h, _ := cardsHarness(t, p)
	shows(t, h, "front", "Round 1", "Read this")
}

// A panic in a hook offers no action, and the app goes on.
func TestBlockControlPanics(t *testing.T) {
	h, s := cardsHarness(t, cardsPage(card("a", "panic")))
	h.key("enter")
	h.key("w")
	h.settle()
	shows(t, h, "after a panic", "back panic", "Knew it")
	if len(s.submits) != 0 {
		t.Fatal("an action ran")
	}
}

// The keys of a control leave out those of the app, so the user can always
// leave it. Removing the type removes its control.
func TestBlockControlKeys(t *testing.T) {
	r := NewRenderers()
	flips(r)
	b := card("a", "heart")
	pv := &pageView{rs: r.forPage()}
	got := pv.controlOf(&b)
	if len(got.hints) != 1 || !slices.Equal(got.hints[0].Keys, []string{"enter", "space"}) || len(got.takes) != 2 {
		t.Fatalf("keys %+v", got)
	}
	bad := entry("x", "Bad")
	bad.Type = "t.unknown@1"
	if len(pv.controlOf(&bad).takes) != 0 || len(pv.controlOf(nil).takes) != 0 {
		t.Fatal("keys without a control")
	}
	r.Remove(baseline.TypeEntryV1)
	if len(pv.controlOf(&b).takes) != 0 {
		t.Fatal("a removed type keeps its control")
	}
}
