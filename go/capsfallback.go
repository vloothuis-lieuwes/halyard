package halyard

import (
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// CapsFallbackPage returns p as a server sends it for caps. Without
// NavCap it applies NavFallbackPage (spec 10.1). It removes region entries
// whose type is not in caps (spec 10.2.2); a list that becomes empty stays
// empty, so the page still declares no regions. Without ManyCap it removes many from actions, which
// stay single-block actions (spec 6.8). Without UploadCap it leaves out the form actions of forms that hold a file input (spec
// 6.5.2). It returns p itself when nothing changes; otherwise a shallow
// copy. p is not changed.
func CapsFallbackPage(p *Page, caps manifest.Caps) *Page {
	if p == nil {
		return p
	}
	if !caps.Has(NavCap) {
		p = NavFallbackPage(p)
	}
	many, upload := caps.Has(ManyCap), caps.Has(UploadCap)
	var fileForms *Resolver
	if !upload {
		fileForms, _ = NewResolver(p)
	}
	drop := func(a *Action) bool { return fileForms != nil && fileForms.onFileForm(a) }
	regions, cut := capsRegions(p.Regions, caps)
	changed := cut
	for i := range p.Actions {
		changed = changed || drop(&p.Actions[i]) || !many && p.Actions[i].Many
	}
	if !changed {
		return p
	}
	c := *p
	c.Regions = regions
	c.Actions = nil
	for i := range p.Actions {
		if !drop(&p.Actions[i]) {
			a := p.Actions[i]
			if !many {
				a.Many = false
			}
			c.Actions = append(c.Actions, a)
		}
	}
	return &c
}

// onFileForm reports whether a is a form action on a form that holds a
// file input (spec 6.5.2).
func (r *Resolver) onFileForm(a *Action) bool {
	if !r.targetsForm(a) {
		return false
	}
	for id, m := range r.markup {
		if !IsForm(m) || !r.matchMarkup(a.Scope.Target, m) {
			continue
		}
		for _, b := range r.FormInputs(id) {
			if in, _, _ := baseline.DecodeInputV1(b.Props); in.Input == InputFile {
				return true
			}
		}
	}
	return false
}

// CapsFallbackShell returns s as a server sends it for caps: region
// entries whose type is not in caps are removed (spec 10.2.2). s is not
// changed.
func CapsFallbackShell(s *Shell, caps manifest.Caps) *Shell {
	if s == nil {
		return s
	}
	regions, cut := capsRegions(s.Regions, caps)
	if !cut {
		return s
	}
	c := *s
	c.Regions = regions
	return &c
}

// capsRegions returns the entries of rs whose type is in caps, and whether
// any was removed. A nil list stays nil.
func capsRegions(rs []Region, caps manifest.Caps) ([]Region, bool) {
	keep := true
	for _, r := range rs {
		keep = keep && caps.Has(r.Type)
	}
	if keep {
		return rs, false
	}
	out := []Region{}
	for _, r := range rs {
		if caps.Has(r.Type) {
			out = append(out, r)
		}
	}
	return out, true
}

// CapsFallbackFrame applies CapsFallbackPage to a page frame. f is not
// changed.
func CapsFallbackFrame(f *Frame, caps manifest.Caps) *Frame {
	if f == nil || f.Page == nil {
		return f
	}
	p := CapsFallbackPage(f.Page, caps)
	if p == f.Page {
		return f
	}
	c := *f
	c.Page = p
	return &c
}
