package manifest

import (
	"bytes"
	"encoding/json"
	"slices"
)

// Finding is one difference between two versions of a manifest
// (spec/manifest.md 5).
type Finding struct {
	Breaking bool
	// Subject is "manifest", "struct <name>" or "<kind> <type name>".
	Subject string
	// Member is the member name, or empty.
	Member string
	Rule   string
}

// String formats the finding as one line: verdict, subject, member, rule.
func (f Finding) String() string {
	verdict := "ok"
	if f.Breaking {
		verdict = "breaking"
	}
	s := verdict + " " + f.Subject
	if f.Member != "" {
		s += " " + f.Member
	}
	return s + ": " + f.Rule
}

// Breaking reports whether any finding is breaking.
func Breaking(fs []Finding) bool {
	return slices.ContainsFunc(fs, func(f Finding) bool { return f.Breaking })
}

type differ struct {
	old, new *Manifest
	out      []Finding
}

// Diff compares a released manifest with its new version. Doc changes are
// not findings.
func Diff(released, current *Manifest) []Finding {
	d := &differ{old: released, new: current}
	d.top()
	d.structs()
	for _, k := range Kinds {
		d.types(k)
	}
	return d.out
}

func (d *differ) add(breaking bool, subject, member, rule string) {
	d.out = append(d.out, Finding{Breaking: breaking, Subject: subject, Member: member, Rule: rule})
}

func (d *differ) top() {
	if d.old.Vocabulary != d.new.Vocabulary {
		d.add(true, "manifest", "", "vocabulary name changed")
	}
	if d.old.HalyardManifest != d.new.HalyardManifest {
		d.add(true, "manifest", "", "manifest format version changed")
	}
	for _, r := range d.new.Requires {
		if !slices.Contains(d.old.Requires, r) {
			d.add(true, "manifest", "", "requires added: "+r)
		}
	}
	for _, r := range d.old.Requires {
		if !slices.Contains(d.new.Requires, r) {
			d.add(false, "manifest", "", "requires removed: "+r)
		}
	}
}

func (d *differ) structs() {
	for _, name := range unionKeys(d.old.Structs, d.new.Structs) {
		o, n := d.old.Structs[name], d.new.Structs[name]
		subject := "struct " + name
		switch {
		case n == nil:
			d.add(true, subject, "", "struct removed")
		case o == nil:
			d.add(false, subject, "", "struct added")
		default:
			d.members(subject, o.Members, n.Members, o.Reserved, n.Reserved)
		}
	}
}

func (d *differ) types(k Kind) {
	olds, news := d.old.TypesOf(k), d.new.TypesOf(k)
	for _, name := range unionKeys(olds, news) {
		o, n := olds[name], news[name]
		subject := string(k) + " " + d.new.Full(name)
		switch {
		case n == nil:
			d.add(true, subject, "", "type removed")
		case o == nil:
			d.add(false, subject, "", "type added")
		default:
			d.members(subject, o.Props, n.Props, o.Reserved, n.Reserved)
			d.lensLists(subject, o, n)
			d.appliesTo(subject, o, n)
			if !sameJSONValue(o.Fallback, n.Fallback) {
				d.add(false, subject, "", "fallback changed")
			}
		}
	}
}

// appliesTo judges a change of a decoration's targets: widening is ok,
// narrowing breaks. Absent appliesTo is every block and markup.
func (d *differ) appliesTo(subject string, o, n *Type) {
	if o.AppliesTo == nil && n.AppliesTo == nil {
		return
	}
	for _, a := range o.AppliesTo {
		if !d.covers(n.AppliesTo, a) {
			d.add(true, subject, "", "appliesTo narrowed: "+a+" removed")
		}
	}
	if o.AppliesTo == nil {
		d.add(true, subject, "", "appliesTo narrowed from every block and markup")
		return
	}
	for _, a := range n.AppliesTo {
		if !d.covers(o.AppliesTo, a) {
			d.add(false, subject, "", "appliesTo widened: "+a+" added")
		}
	}
	if n.AppliesTo == nil {
		d.add(false, subject, "", "appliesTo widened to every block and markup")
	}
}

// covers reports whether targets include target a: absent targets include
// everything, and a category includes the types of that kind that the new
// manifest or the baseline defines.
func (d *differ) covers(targets []string, a string) bool {
	if targets == nil || slices.Contains(targets, a) {
		return true
	}
	for _, src := range []*Manifest{d.new, d.old, Baseline()} {
		for _, k := range []Kind{KindBlock, KindMarkup} {
			if _, ok := src.Type(k, a); ok {
				return slices.Contains(targets, string(k))
			}
		}
	}
	return false
}

func (d *differ) lensLists(subject string, o, n *Type) {
	if !sameSet(o.Blocks, n.Blocks) || !sameSet(o.Markup, n.Markup) || !sameSet(o.Links, n.Links) {
		d.add(false, subject, "", "lens types changed")
	}
}

func (d *differ) members(subject string, olds, news map[string]*Member, oldRes, newRes []string) {
	for _, name := range unionKeys(olds, news) {
		o, n := olds[name], news[name]
		switch {
		case n == nil:
			d.removed(subject, name, o, newRes)
		case o == nil:
			d.added(subject, name, n, oldRes)
		default:
			d.member(subject, name, o, n)
		}
	}
	for _, r := range oldRes {
		if !slices.Contains(newRes, r) {
			d.add(true, subject, r, "reserved name removed")
		}
	}
}

func (d *differ) removed(subject, name string, o *Member, newRes []string) {
	switch {
	case o.Core():
		d.add(true, subject, name, "core member removed")
	case slices.Contains(newRes, name):
		d.add(false, subject, name, "optional member removed and reserved")
	default:
		d.add(true, subject, name, "optional member removed without reserving its name")
	}
}

func (d *differ) added(subject, name string, n *Member, oldRes []string) {
	switch {
	case slices.Contains(oldRes, name):
		d.add(true, subject, name, "reserved name reused")
	case n.Core():
		d.add(true, subject, name, "core member added")
	default:
		d.add(false, subject, name, "optional member added")
	}
}

func (d *differ) member(subject, name string, o, n *Member) {
	switch {
	case o.Core() && !n.Core():
		d.add(false, subject, name, "core member became optional")
	case !o.Core() && n.Core():
		d.add(true, subject, name, "optional member became core")
	}
	if d.typeChanged(subject, name, o, n) {
		return
	}
	d.enumValues(subject, name, o, n)
	if !o.Core() && !n.Core() && !sameJSON(o.Default, n.Default) {
		d.add(true, subject, name, "default changed")
	}
}

func (d *differ) typeChanged(subject, name string, o, n *Member) bool {
	ot, nt := qualify(d.old, o.Type), qualify(d.new, n.Type)
	if ot == nt {
		return false
	}
	op, _ := ParseMemberType(o.Type)
	np, _ := ParseMemberType(n.Type)
	rule := "type changed"
	if op.List && np.List {
		rule = "list element type changed"
	}
	d.add(true, subject, name, rule)
	return true
}

func (d *differ) enumValues(subject, name string, o, n *Member) {
	for _, v := range n.Values {
		if !slices.Contains(o.Values, v) {
			d.add(o.Core(), subject, name, "enum value "+v+" added")
		}
	}
	for _, v := range o.Values {
		if !slices.Contains(n.Values, v) {
			d.add(n.Core(), subject, name, "enum value "+v+" removed")
		}
	}
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return bytes.Equal(ja, jb)
}

func sameSet(a, b []string) bool {
	return slices.Equal(sortedSet(a), sortedSet(b))
}

func sortedSet(xs []string) []string {
	out := slices.Clone(xs)
	slices.Sort(out)
	return slices.Compact(out)
}

func unionKeys[V any](a, b map[string]V) []string {
	keys := sortedKeys(a)
	for _, k := range sortedKeys(b) {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func sameJSONValue(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}
