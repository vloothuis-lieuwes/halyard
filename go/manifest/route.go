package manifest

import "fmt"

// checkFallbacks checks fallback targets across the set (spec/manifest.md
// 6.1): a target in the set is of the source's kind, the props name its
// members and cover its core members, and no fallback cycle exists.
func (c *Catalog) checkFallbacks() error {
	for _, m := range c.manifests {
		for _, k := range []Kind{KindBlock, KindMarkup, KindLink, KindRegion} {
			for _, name := range sortedKeys(m.TypesOf(k)) {
				for _, f := range m.TypesOf(k)[name].Fallback {
					if err := c.checkFallback(k, name, f); err != nil {
						return err
					}
				}
			}
		}
	}
	for _, ref := range c.Types() {
		if c.cyclic(ref.Name, map[string]bool{}) {
			return fmt.Errorf("manifest: %s %s: fallback cycle", ref.Kind, ref.Name)
		}
	}
	return nil
}

func (c *Catalog) checkFallback(k Kind, name string, f *Fallback) error {
	where := fmt.Sprintf("manifest: %s %s: fallback to %s", k, name, f.To)
	o, ok := c.owner[f.To]
	if !ok {
		return fmt.Errorf("%s: target is not in the set", where)
	}
	if o.kind != k {
		return fmt.Errorf("%s: target is a %s", where, o.kind)
	}
	for _, p := range sortedKeys(f.Props) {
		if o.t.Props[p] == nil {
			return fmt.Errorf("%s: %s is not a member of the target", where, p)
		}
	}
	for _, p := range sortedKeys(o.t.Props) {
		if o.t.Props[p].Core() && f.Props[p] == nil {
			return fmt.Errorf("%s: core member %s is not given", where, p)
		}
	}
	return nil
}

func (c *Catalog) cyclic(name string, path map[string]bool) bool {
	if path[name] {
		return true
	}
	o, ok := c.owner[name]
	if !ok {
		return false
	}
	path[name] = true
	defer delete(path, name)
	for _, f := range o.t.Fallback {
		if c.cyclic(f.To, path) {
			return true
		}
	}
	return false
}

// MaxApplications is the most entry applications per item
// (spec/manifest.md 6.4).
const MaxApplications = 8

// Step is one step of a route: the source type, the target type and the
// manifest entry.
type Step struct {
	From, To string
	Entry    *Fallback
}

// MaxFallbackEntries is the most entries a type's fallback list may have
// (spec/manifest.md 6.1).
const MaxFallbackEntries = 8

// Candidates returns the first MaxApplications candidate routes of the type
// named name for caps, in the order a server tries them (spec/manifest.md
// 6.4). A server never tries more, since each route has at least one step.
// It is nil when caps render the type or it has no fallback.
func (c *Catalog) Candidates(name string, caps Caps) [][]Step {
	name = Canonical(name)
	if caps.Has(name) {
		return nil
	}
	return c.candidates(name, caps, MaxRoute, MaxApplications)
}

// candidates returns at most limit candidate routes of name within budget
// steps. With at most MaxFallbackEntries entries per type, it visits at
// most 8+8^2+8^3+8^4 entries.
func (c *Catalog) candidates(name string, caps Caps, budget, limit int) [][]Step {
	o, ok := c.owner[name]
	if budget == 0 || !ok || limit == 0 {
		return nil
	}
	var out [][]Step
	for _, f := range o.t.Fallback {
		if caps.Has(f.To) && len(out) < limit {
			out = append(out, []Step{{From: name, To: f.To, Entry: f}})
		}
	}
	for _, f := range o.t.Fallback {
		if caps.Has(f.To) || len(out) >= limit {
			continue
		}
		for _, rest := range c.candidates(f.To, caps, budget-1, limit-len(out)) {
			out = append(out, append([]Step{{From: name, To: f.To, Entry: f}}, rest...))
		}
	}
	return out
}

// Declares reports whether the manifest declares the step from -> to and
// both types are of kind k.
func (c *Catalog) Declares(k Kind, from, to string) bool {
	o, ok := c.owner[Canonical(from)]
	if !ok || o.kind != k {
		return false
	}
	for _, f := range o.t.Fallback {
		if f.To == Canonical(to) {
			return true
		}
	}
	return false
}

// EvalStep evaluates a manifest step's expressions on an item. in is the
// expression input: {"label": effective label, "props": decoded props}. It
// returns the raw props and the label, with ok false when the label
// expression gives a non-string. A label expression that gives nothing
// returns the input label.
func EvalStep(s Step, in map[string]any) (label string, props map[string]any, ok bool) {
	label, _ = in["label"].(string)
	props = map[string]any{}
	for _, m := range sortedKeys(s.Entry.Props) {
		if v, good := s.Entry.Props[m].Eval(in); good {
			props[m] = v
		}
	}
	if s.Entry.Label != nil {
		if v, good := s.Entry.Label.Eval(in); good {
			l, isString := v.(string)
			if !isString {
				return "", nil, false
			}
			label = l
		}
	}
	return label, props, true
}
