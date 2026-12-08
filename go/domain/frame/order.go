package frame

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// FrameBlock returns the block with id in a frame: in page.blocks,
// patch.blocks, edit.blocks or the block of an insert op. A later entry
// wins, as when the frame is applied. It returns nil when there is none.
func FrameBlock(f *halyard.Frame, id string) *halyard.Block {
	if f == nil {
		return nil
	}
	last := func(bs []halyard.Block) *halyard.Block {
		var found *halyard.Block
		for i := range bs {
			if bs[i].ID == id {
				found = &bs[i]
			}
		}
		return found
	}
	switch {
	case f.Page != nil:
		return last(f.Page.Blocks)
	case f.Patch != nil:
		return last(f.Patch.Blocks)
	case f.Edit != nil:
		if b := last(f.Edit.Blocks); b != nil {
			return b
		}
		var inserted []halyard.Block
		for _, op := range f.Edit.Ops {
			if op.Op == "insert" && op.Block != nil {
				inserted = append(inserted, *op.Block)
			}
		}
		return last(inserted)
	}
	return nil
}

// FrameMarkup returns the markup with id in a frame, as FrameBlock does for
// blocks: in page.markup, patch.markup, edit.markup or the markup of an
// insert op. It returns nil when there is none.
func FrameMarkup(f *halyard.Frame, id string) *halyard.Markup {
	if f == nil {
		return nil
	}
	last := func(ms []halyard.Markup) *halyard.Markup {
		var found *halyard.Markup
		for i := range ms {
			if ms[i].ID == id {
				found = &ms[i]
			}
		}
		return found
	}
	switch {
	case f.Page != nil:
		return last(f.Page.Markup)
	case f.Patch != nil:
		return last(f.Patch.Markup)
	case f.Edit != nil:
		if m := last(f.Edit.Markup); m != nil {
			return m
		}
		var inserted []halyard.Markup
		for _, op := range f.Edit.Ops {
			if op.Op == "insert" && op.Markup != nil {
				inserted = append(inserted, *op.Markup)
			}
		}
		return last(inserted)
	}
	return nil
}
