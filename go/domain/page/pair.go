package page

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// MaxMatch is the longest match key in characters (spec 4.5).
const MaxMatch = 128

// WellFormedMatch reports whether v is a match key: a string of 1 to 128
// printable ASCII characters (spec 4.5).
func WellFormedMatch(v any) bool {
	s, ok := v.(string)
	if !ok || len(s) == 0 || len(s) > MaxMatch {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

type pairItem struct {
	id    string
	match any
}

func pairItems(p *halyard.Page) (blocks, markup []pairItem) {
	for _, b := range p.Blocks {
		blocks = append(blocks, pairItem{b.ID, b.Match})
	}
	for _, m := range p.Markup {
		markup = append(markup, pairItem{m.ID, m.Match})
	}
	return
}

// usableMatches returns each usable key of the items: well formed and on
// exactly one item.
func usableMatches(items []pairItem) map[string]string {
	count := map[string]int{}
	owner := map[string]string{}
	for _, it := range items {
		if WellFormedMatch(it.match) {
			k := it.match.(string)
			count[k]++
			owner[k] = it.id
		}
	}
	out := map[string]string{}
	for k, n := range count {
		if n == 1 {
			out[k] = owner[k]
		}
	}
	return out
}

// idPairable reports whether two items of the same id may pair within one
// page: both have no match, or both have the same well-formed one.
func idPairable(a, b any) bool {
	_, as := a.(string)
	_, bs := b.(string)
	if !as && !bs {
		return true
	}
	return WellFormedMatch(a) && WellFormedMatch(b) && a.(string) == b.(string)
}

// Pair returns the pairs of old id and new id of two pages (spec 4.5): by
// usable match key, and when same, which says the pages are two states of
// one page, by id. Pairs are in the order of the new items: blocks, then
// markup. An invalid page gives no pairs.
func Pair(old, next *halyard.Page, same bool) [][2]string {
	if Validate(old) != nil || Validate(next) != nil {
		return nil
	}
	ob, om := pairItems(old)
	nb, nm := pairItems(next)
	oldKeys := usableMatches(append(append([]pairItem{}, ob...), om...))
	newKeys := usableMatches(append(append([]pairItem{}, nb...), nm...))
	usedOld := map[string]bool{}
	pairOf := map[int]string{} // index into next blocks then markup
	newAll := append(append([]pairItem{}, nb...), nm...)
	for i, it := range newAll {
		if !WellFormedMatch(it.match) {
			continue
		}
		k := it.match.(string)
		if newKeys[k] != it.id {
			continue
		}
		if o, ok := oldKeys[k]; ok && !usedOld[o] {
			usedOld[o] = true
			pairOf[i] = o
		}
	}
	if same {
		step := func(olds []pairItem, offset int, news []pairItem) {
			byID := map[string]pairItem{}
			for _, it := range olds {
				byID[it.id] = it
			}
			for j, it := range news {
				i := offset + j
				if _, done := pairOf[i]; done {
					continue
				}
				o, ok := byID[it.id]
				if ok && !usedOld[o.id] && idPairable(o.match, it.match) {
					usedOld[o.id] = true
					pairOf[i] = o.id
				}
			}
		}
		step(ob, 0, nb)
		step(om, len(nb), nm)
	}
	var out [][2]string
	for i, it := range newAll {
		if o, ok := pairOf[i]; ok {
			out = append(out, [2]string{o, it.id})
		}
	}
	return out
}
