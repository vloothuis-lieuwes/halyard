package manifest

import (
	"fmt"
	"strings"
)

// fallbacks checks a type's fallback list on its own (spec/manifest.md 6.1).
// The catalog checks targets, members and cycles across manifests.
func (v *validator) fallbacks(k Kind, name, where string, t *Type) {
	if t.Fallback == nil {
		return
	}
	if k != KindBlock && k != KindMarkup && k != KindLink && k != KindRegion {
		v.fail(where, "only a block type, markup kind, link kind or region type has a fallback")
		return
	}
	if len(t.Fallback) == 0 {
		v.fail(where, "fallback is empty; leave it out")
	}
	if len(t.Fallback) > MaxFallbackEntries {
		v.fail(where, "fallback has more than %d entries", MaxFallbackEntries)
	}
	seen := map[string]bool{}
	for i, f := range t.Fallback {
		at := fmt.Sprintf("%s: fallback %d", where, i)
		if f == nil {
			v.fail(at, "null")
			continue
		}
		switch {
		case !isCanonical(f.To):
			v.fail(at, "to %q is not a type name name@major", f.To)
		case f.To == name:
			v.fail(at, "to names the type itself")
		case seen[f.To]:
			v.fail(at, "to %q is listed twice", f.To)
		}
		seen[f.To] = true
		if f.Label != nil {
			v.expr(at+": label", f.Label, false)
		}
		for _, m := range sortedKeys(f.Props) {
			if !memberPattern.MatchString(m) {
				v.fail(at, "bad member name %q", m)
			}
			v.expr(at+": "+m, f.Props[m], false)
		}
	}
}

func (v *validator) expr(where string, e *Expr, inEach bool) {
	if e == nil {
		v.fail(where, "null expression")
		return
	}
	n := 0
	for _, set := range []bool{e.Value != nil, e.From != nil, e.Template != nil, e.Each != nil, e.Object != nil} {
		if set {
			n++
		}
	}
	if n != 1 {
		v.fail(where, "an expression has exactly one of value, from, template, each and object")
		return
	}
	if (e.Map != nil || e.Else != nil) && e.From == nil {
		v.fail(where, "map and else belong to from")
	}
	if e.Else != nil && e.Map == nil {
		v.fail(where, "else needs map")
	}
	if e.To != nil && e.Each == nil {
		v.fail(where, "to belongs to each")
	}
	switch {
	case e.From != nil:
		v.pointer(where, *e.From)
	case e.Template != nil:
		v.template(where, *e.Template)
	case e.Each != nil:
		v.pointer(where, *e.Each)
		if inEach {
			v.fail(where, "each inside each")
		}
		if e.To == nil {
			v.fail(where, "each needs to")
			return
		}
		v.expr(where+": to", e.To, true)
	case e.Object != nil:
		for _, m := range sortedKeys(e.Object) {
			v.expr(where+": "+m, e.Object[m], inEach)
		}
	}
}

func (v *validator) pointer(where, p string) {
	if !validPointer(p) {
		v.fail(where, "bad JSON pointer %q", p)
	}
}

func validPointer(p string) bool {
	if p == "" {
		return true
	}
	if p[0] != '/' {
		return false
	}
	for tok := range strings.SplitSeq(p[1:], "/") {
		if _, ok := unescapeToken(tok); !ok {
			return false
		}
	}
	return true
}

func (v *validator) template(where, t string) {
	for i := 0; i < len(t); i++ {
		switch {
		case (t[i] == '{' || t[i] == '}') && i+1 < len(t) && t[i+1] == t[i]:
			i++
		case t[i] == '{':
			end := strings.IndexByte(t[i+1:], '}')
			if end < 0 {
				v.fail(where, "template has an unclosed {")
				return
			}
			v.pointer(where, t[i+1:i+1+end])
			i += end + 1
		case t[i] == '}':
			v.fail(where, "template has a lone }; write }}")
			return
		}
	}
}
