package tui

import (
	"strings"

	"charm.land/lipgloss/v2"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// PassageLine is one line of a block's displayed text for a quote
// selection (spec 6.4): a paragraph, heading, list item, table row or code
// line. A wrap the app makes to fit adds no break; between lines a quote
// has "\n".
type PassageLine struct {
	// Lead is drawn before the line, such as "• " or "│ ". It is never
	// selected or sent.
	Lead string
	// Hang is drawn before each wrapped part of the line, such as spaces
	// as wide as a bullet, or "│ " again.
	Hang string
	Runs []PassageRun
	// Gap draws a blank line before the line, such as between paragraphs.
	// It is never selected or sent.
	Gap bool
}

// PassageRun is a piece of a passage line.
type PassageRun struct {
	Text string
	// Src is the code point offset of Text in the block's text prop, as
	// the app cleaned it, or -1. Marks (spec 3.1) are drawn on runs with
	// an offset, so a renderer sets -1 wherever marks must not be drawn.
	Src int
	// Extra is drawn but is not displayed text, such as a link's target
	// after its text. The cursor skips it and it is never sent.
	Extra bool
	// Style draws the run as the block view does, such as bold or a
	// heading. It is presentation only: the selection and the cursor are
	// drawn over it.
	Style lipgloss.Style
}

// BlockOption is an option of [Block].
type BlockOption[P any] func(*blockOpts[P])

type blockOpts[P any] struct {
	passage func(Item[P]) []PassageLine
	heading bool
	control *BlockControl[P]
}

// WithHeading says that the view draws the block's label as a heading over
// its body. A list page then draws a blank line before a block with a
// label, as before the header of markup, so each heading is set apart from
// the text above it.
func WithHeading[P any]() BlockOption[P] {
	return func(o *blockOpts[P]) { o.heading = true }
}

// WithPassage gives the displayed text of the block type for a quote
// selection (spec 6.4). It must be the text a user reads, without what
// the terminal adds, such as bullets (Lead) and link targets (Extra), so
// that the server can find a quote of it.
func WithPassage[P any](passage func(Item[P]) []PassageLine) BlockOption[P] {
	return func(o *blockOpts[P]) { o.passage = passage }
}

// passage returns the passage of b, or false when its type has none, its
// props do not decode, or the renderer panics.
func (r *Renderers) passage(b *halyard.Block) (lines []PassageLine, ok bool) {
	fn, ok := r.passages[b.Type]
	if !ok {
		return nil, false
	}
	defer func() {
		if p := recover(); p != nil {
			lines, ok = nil, false
			r.log.Error("passage panicked", "type", Line(b.Type))
		}
	}()
	return fn(b)
}

// TextPassage is the passage of plain text s: one line per "\n", each
// run's offset counted from start. Renderers of plain text use it.
func TextPassage(s string, start int) []PassageLine {
	var out []PassageLine
	at := start
	for _, ln := range strings.Split(s, "\n") {
		out = append(out, PassageLine{Runs: []PassageRun{{Text: ln, Src: at}}})
		at += len([]rune(ln)) + 1
	}
	return out
}

func entryPassage(it Item[baseline.EntryV1]) []PassageLine {
	s := it.Props.Text
	if len(s) > maxText {
		// The card shows the cut text; marks past the cut are not drawn.
		s = strings.TrimSuffix(clip(s, maxText), "…")
	}
	return TextPassage(s, 0)
}

// passageOpt is the decode-and-call wrapper of a registered passage.
func passageOpt[P any](decode func(map[string]any) (P, []manifest.Problem, bool), fn func(Item[P]) []PassageLine) func(*halyard.Block) ([]PassageLine, bool) {
	return func(b *halyard.Block) ([]PassageLine, bool) {
		p, _, ok := decode(b.Props)
		if !ok {
			return nil, false
		}
		return fn(Item[P]{Block: b, Props: p}), true
	}
}
