package frame

import (
	"encoding/json"
	"errors"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// ErrReload means the client must fetch the page again.
var ErrReload = errors.New("halyard: reload required")

// ApplyFrame returns the page after frame f (spec 9, 9.1). It returns
// ErrReload for a reload frame and for a patch or edit the page cannot take.
func ApplyFrame(p *halyard.Page, f *halyard.Frame) (*halyard.Page, error) {
	switch {
	case f.Gone != nil:
		return nil, ErrGone
	case f.Page != nil:
		return page.Clone(f.Page), nil
	case f.Edit != nil && !f.Reload:
		return applyEdit(p, f)
	case f.Reload || f.Patch == nil || f.Base != p.Position:
		return nil, ErrReload
	}
	out := page.Clone(p)
	if err := replace(out, f.Patch.Blocks, f.Patch.Markup, f.Patch.Classes); err != nil {
		return nil, err
	}
	out.Position = f.Position
	return page.Clone(out), nil
}

func sameStructure(a, b halyard.Markup) bool {
	return a.ID == b.ID && a.Parent == b.Parent && a.Start == b.Start && a.End == b.End && a.At == b.At
}

// Diff returns the frame that turns old into new by the diff rule (spec 9):
// a patch when the structure is unchanged, else the whole page.
func Diff(old, new *halyard.Page) *halyard.Frame {
	if !samePageStructure(old, new) || !onlyPatchable(old, new) {
		return &halyard.Frame{Position: new.Position, Page: page.Clone(new)}
	}
	patch := &halyard.Patch{}
	for i := range new.Blocks {
		if !jsonEqual(old.Blocks[i], new.Blocks[i]) {
			patch.Blocks = append(patch.Blocks, new.Blocks[i])
		}
	}
	for i := range new.Markup {
		if !jsonEqual(old.Markup[i], new.Markup[i]) {
			patch.Markup = append(patch.Markup, new.Markup[i])
		}
	}
	for k, c := range new.Classes {
		if oc, ok := old.Classes[k]; !ok || !jsonEqual(oc, c) {
			if patch.Classes == nil {
				patch.Classes = map[string]halyard.Class{}
			}
			patch.Classes[k] = c
		}
	}
	return &halyard.Frame{Position: new.Position, Base: old.Position, Patch: patch}
}

func samePageStructure(a, b *halyard.Page) bool {
	if len(a.Blocks) != len(b.Blocks) || len(a.Markup) != len(b.Markup) {
		return false
	}
	for i := range a.Blocks {
		if a.Blocks[i].ID != b.Blocks[i].ID {
			return false
		}
	}
	for i := range a.Markup {
		if !sameStructure(a.Markup[i], b.Markup[i]) {
			return false
		}
	}
	return true
}

// onlyPatchable reports whether everything outside blocks, markup and
// classes is equal, and no class was removed.
func onlyPatchable(a, b *halyard.Page) bool {
	ca, cb := *a, *b
	ca.Blocks, cb.Blocks, ca.Markup, cb.Markup = nil, nil, nil, nil
	ca.Classes, cb.Classes, ca.Position, cb.Position = nil, nil, "", ""
	if !jsonEqual(ca, cb) {
		return false
	}
	for k := range a.Classes {
		if _, ok := b.Classes[k]; !ok {
			return false
		}
	}
	return true
}

func jsonEqual(a, b any) bool {
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	return string(ja) == string(jb)
}

// ErrGone means the page is no longer available; see Frame.Gone.
var ErrGone = errors.New("halyard: page gone")
