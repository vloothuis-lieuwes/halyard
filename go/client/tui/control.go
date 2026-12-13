package tui

import (
	"slices"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// BlockControl makes the blocks of a type controls with a state of their
// own, such as a card that shows one of its two sides. The state is this
// client's: it is never sent. Each hook gets the block as its view does,
// with the state in [Item.State], but without a width. The cursor stops on
// such a block, in a list and in a lens that draws its blocks with
// [LensEnv.Renderers].
type BlockControl[P any] struct {
	// Start gives the state a block starts in.
	Start func(Item[P]) any
	// Reset names the content the state belongs to. The state starts again
	// when the name changes, before anything is drawn and before a key
	// runs. A block with another id has a state of its own.
	Reset func(Item[P]) string
	// Keys lists the keys the block takes now, for the key bar and the
	// help. Of the keys the app uses itself it can take only "enter" and
	// "space". A key listed here comes before an action's `key` and the
	// keys of a lens.
	Keys func(Item[P]) []KeyHint
	// Key returns the state after one of Keys. The block is then drawn
	// again.
	Key func(it Item[P], key string) any
	// Offers reports whether the block offers its action a in this state.
	// An action it does not offer is in no menu, key bar or help, and its
	// key does nothing. Nil offers every action.
	Offers func(it Item[P], a *halyard.Action) bool
}

// WithControl makes the blocks of the type controls with state c.
func WithControl[P any](c BlockControl[P]) BlockOption[P] {
	return func(o *blockOpts[P]) { o.control = &c }
}

// blockControl is a [BlockControl] for a block whose props are not decoded
// yet. ok is false when they do not decode: the block then shows as
// unsupported and has no control.
type blockControl struct {
	start  func(b *halyard.Block) (s controlState, ok bool)
	keys   func(b *halyard.Block, state any) []KeyHint
	key    func(b *halyard.Block, state any, key string) any
	offers func(b *halyard.Block, state any, a *halyard.Action) bool
}

// controlState is the state of one block and the content it belongs to.
type controlState struct {
	content string
	state   any
}

// controlOpt is the decode-and-call wrapper of a registered control.
func controlOpt[P any](decode func(map[string]any) (P, []manifest.Problem, bool), c BlockControl[P]) blockControl {
	item := func(b *halyard.Block, state any) (Item[P], bool) {
		p, _, ok := decode(b.Props)
		return Item[P]{Block: b, Props: p, State: state}, ok
	}
	return blockControl{
		start: func(b *halyard.Block) (controlState, bool) {
			it, ok := item(b, nil)
			if !ok {
				return controlState{}, false
			}
			return controlState{c.Reset(it), c.Start(it)}, true
		},
		keys: func(b *halyard.Block, state any) []KeyHint {
			it, _ := item(b, state)
			return c.Keys(it)
		},
		key: func(b *halyard.Block, state any, key string) any {
			it, _ := item(b, state)
			return c.Key(it, key)
		},
		offers: func(b *halyard.Block, state any, a *halyard.Action) bool {
			it, _ := item(b, state)
			return c.Offers == nil || c.Offers(it, a)
		},
	}
}

// forPage returns renderers for one page: r with the states of the block
// controls of that page.
func (r *Renderers) forPage() *Renderers {
	p := *r
	p.states = map[string]controlState{}
	return &p
}

// current returns the state of b, started again when b has other content.
// ok is false when b is no control.
func (r *Renderers) current(b *halyard.Block) (c blockControl, s controlState, ok bool) {
	if r == nil || b == nil {
		return blockControl{}, controlState{}, false
	}
	if c, ok = r.controls[b.Type]; !ok {
		return blockControl{}, controlState{}, false
	}
	first, ok := c.start(b)
	if !ok {
		return blockControl{}, controlState{}, false
	}
	if s, has := r.states[b.ID]; has && s.content == first.content {
		return c, s, true
	}
	if r.states != nil {
		r.states[b.ID] = first
	}
	return c, first, true
}

// state is [Item.State] of b.
func (r *Renderers) state(b *halyard.Block) any {
	_, s, _ := r.current(b)
	return s.state
}

// controlKeys are the keys a block control takes now: those with a label
// for the key bar, and all of them.
type controlKeys struct {
	hints []KeyHint
	takes map[string]bool
}

// controlOf returns the keys block b takes as a control. A hook that panics
// takes none.
func (pv *pageView) controlOf(b *halyard.Block) (out controlKeys) {
	defer pv.recoverControl(b, func() { out = controlKeys{} })
	c, s, ok := pv.rs.current(b)
	if !ok {
		return out
	}
	out.takes = map[string]bool{}
	for _, h := range c.keys(b, s.state) {
		var keys []string
		for _, k := range h.Keys {
			if !sendable(k) || out.takes[k] || slices.Contains(reserved, k) && k != "enter" && k != "space" {
				continue
			}
			out.takes[k] = true
			keys = append(keys, k)
		}
		if len(keys) > 0 && h.Label != "" {
			out.hints = append(out.hints, KeyHint{Keys: keys, Label: barLabel(h.Label)})
		}
	}
	return out
}

// selectedControl returns the keys of the control under the cursor.
func (pv *pageView) selectedControl() controlKeys {
	if r, ok := pv.selected(); ok {
		return pv.controlOf(r.block)
	}
	return controlKeys{}
}

// controlOffers returns those of acts, actions of block b, that its control
// offers now. A hook that panics offers none.
func (pv *pageView) controlOffers(b *halyard.Block, acts []*halyard.Action) (out []*halyard.Action) {
	defer pv.recoverControl(b, func() { out = nil })
	c, s, ok := pv.rs.current(b)
	if !ok {
		return acts
	}
	for _, a := range acts {
		if c.offers(b, s.state, a) {
			out = append(out, a)
		}
	}
	return out
}

// controlKey gives key k to the control under the cursor. It reports
// whether the control takes it.
func (m *model) controlKey(pv *pageView, k string) bool {
	r, ok := pv.selected()
	if !ok || !pv.controlOf(r.block).takes[k] {
		return false
	}
	func() {
		defer pv.recoverControl(r.block, func() {})
		c, s, _ := pv.rs.current(r.block)
		s.state = c.key(r.block, s.state, k)
		pv.rs.states[r.block.ID] = s
	}()
	pv.drawn = map[drawKey][]string{}
	if pv.lens != nil {
		// A lens keeps rows it drew, so it gets its page again.
		m.setLens(pv)
	}
	return true
}

// recoverControl, deferred around the hooks of a block control, recovers a
// panic and runs undo.
func (pv *pageView) recoverControl(b *halyard.Block, undo func()) {
	if recover() != nil {
		undo()
		pv.rs.log.Error("block control panicked", "type", Line(b.Type))
	}
}
