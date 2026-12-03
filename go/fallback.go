package halyard

import "github.com/vloothuis-lieuwes/halyard/go/manifest"

// CapsFallbackPage returns p as a server sends it for caps. Without
// NavCap it applies NavFallbackPage (spec 10.1). Without SideCap it removes
// side (spec 10.2). Without ManyCap it removes many from actions, which
// stay single-block actions (spec 6.8). Without UploadCap it leaves out actions with a file input (spec
// 6.5.2). It returns p itself when nothing changes; otherwise a shallow
// copy. p is not changed.
func CapsFallbackPage(p *Page, caps manifest.Caps) *Page {
	if p == nil {
		return p
	}
	if !caps.Has(NavCap) {
		p = NavFallbackPage(p)
	}
	side, many, upload := caps.Has(SideCap), caps.Has(ManyCap), caps.Has(UploadCap)
	drop := func(a *Action) bool { return !upload && hasFileInput(a) }
	changed := !side && p.Side != ""
	for i := range p.Actions {
		changed = changed || drop(&p.Actions[i]) || !many && p.Actions[i].Many
	}
	if !changed {
		return p
	}
	c := *p
	if !side {
		c.Side = ""
	}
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

func hasFileInput(a *Action) bool {
	for i := range a.Form {
		if a.Form[i].Type == InputFile {
			return true
		}
	}
	return false
}

// CapsFallbackShell returns s as a server sends it for caps: without
// SideCap, side is removed (spec 10.2). s is not changed.
func CapsFallbackShell(s *Shell, caps manifest.Caps) *Shell {
	if s == nil || s.Side == "" || caps.Has(SideCap) {
		return s
	}
	c := *s
	c.Side = ""
	return &c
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
