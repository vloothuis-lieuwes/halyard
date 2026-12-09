package manifest

import (
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// Problem codes of tolerant decoding (spec/manifest.md 4.1).
const (
	CodeMissing = "missing"
	CodeType    = "type"
	CodeValue   = "value"
)

// Problem is one finding of tolerant decoding.
type Problem struct {
	// Path is a JSON pointer into the props.
	Path string `json:"path"`
	Code string `json:"code"`
}

// Result is the outcome of decoding props.
type Result struct {
	// Value has every declared member, with defaults for missing or bad
	// optional members. Integers are int64 and numbers float64. Members
	// that take the same default share one value, so do not modify it.
	Value map[string]any `json:"value"`
	// Problems are in decoding order.
	Problems []Problem `json:"problems"`
	// OK is false when a core member is missing or bad.
	OK bool `json:"ok"`
}

const maxSafeInteger = 1 << 53

// Decode decodes props against the type of kind k named name (spec/manifest.md
// 4). found is false when the manifest has no such type.
func (m *Manifest) Decode(k Kind, name string, props any) (r Result, found bool) {
	t, ok := m.Type(k, name)
	if !ok {
		return Result{}, false
	}
	return m.decode(t, props, nil), true
}

// DecodeStruct decodes v against the struct of the manifest named name, as
// a member of that struct type would decode (spec/manifest.md 4). Problem
// paths are relative to v. OK is false when v is not an object or a core
// member is missing or bad. found is false when the manifest has no such
// struct.
func (m *Manifest) DecodeStruct(name string, v any) (r Result, found bool) {
	s, ok := m.Structs[name]
	if !ok || s == nil {
		return Result{}, false
	}
	d := &decoder{m: m, problems: []Problem{}, defaults: map[*Member]decodedDefault{}}
	obj, isObj := normalize(v).(map[string]any)
	if !isObj {
		d.add("", CodeType)
		return Result{Problems: d.problems}, true
	}
	value, valid := d.members(s.Members, obj, "")
	return Result{Value: value, Problems: d.problems, OK: valid}, true
}

func (m *Manifest) decode(t *Type, props any, find finder) Result {
	d := &decoder{m: m, find: find, problems: []Problem{}, defaults: map[*Member]decodedDefault{}}
	obj, _ := normalize(props).(map[string]any)
	value, valid := d.members(t.Props, obj, "")
	return Result{Value: value, Problems: d.problems, OK: valid}
}

type decoder struct {
	m        *Manifest
	find     finder
	problems []Problem
	// defaults holds each default once it is decoded, so a default that
	// many objects take costs its size once per Decode, not once per object.
	defaults map[*Member]decodedDefault
}

type decodedDefault struct {
	v  any
	ok bool
}

func (d *decoder) add(path, code string) {
	d.problems = append(d.problems, Problem{Path: path, Code: code})
}

func (d *decoder) members(ms map[string]*Member, obj map[string]any, path string) (map[string]any, bool) {
	out := map[string]any{}
	valid := true
	for _, name := range sortedKeys(ms) {
		mem := ms[name]
		p := path + "/" + escapePointer(name)
		raw, present := obj[name]
		var v any
		good := false
		if present {
			v, good = d.value(mem, raw, p)
		} else if mem.Core() {
			d.add(p, CodeMissing)
		}
		switch {
		case good:
			out[name] = v
		case mem.Core():
			valid = false
		default:
			if def, ok := d.defaultOf(mem); ok {
				out[name] = def
			}
		}
	}
	return out, valid
}

func (d *decoder) defaultOf(mem *Member) (any, bool) {
	if mem.Default == nil {
		return nil, false
	}
	if c, ok := d.defaults[mem]; ok {
		return c.v, c.ok
	}
	var raw any
	if err := json.Unmarshal(mem.Default, &raw); err != nil {
		return nil, false
	}
	quiet := &decoder{m: d.m, find: d.find, defaults: d.defaults}
	v, ok := quiet.value(mem, normalize(raw), "")
	if d.defaults != nil {
		d.defaults[mem] = decodedDefault{v, ok}
	}
	return v, ok
}

func (d *decoder) value(mem *Member, v any, path string) (any, bool) {
	t, err := ParseMemberType(mem.Type)
	if err != nil {
		d.add(path, CodeType)
		return nil, false
	}
	if !t.List {
		return d.single(t.Base, mem.Values, v, path)
	}
	items, ok := v.([]any)
	if !ok {
		d.add(path, CodeType)
		return nil, false
	}
	out := []any{}
	for i, item := range items {
		if x, good := d.single(t.Base, mem.Values, item, path+"/"+strconv.Itoa(i)); good {
			out = append(out, x)
		}
	}
	return out, true
}

func (d *decoder) single(base string, values []string, v any, path string) (any, bool) {
	var out any
	ok := false
	switch base {
	case TypeString:
		out, ok = v.(string)
	case TypeInteger:
		out, ok = asInteger(v)
	case TypeNumber:
		out, ok = asNumber(v)
	case TypeBoolean:
		out, ok = v.(bool)
	case TypeEnum:
		return d.enum(values, v, path)
	default:
		return d.structValue(base, v, path)
	}
	if !ok {
		d.add(path, CodeType)
	}
	return out, ok
}

func (d *decoder) enum(values []string, v any, path string) (any, bool) {
	s, ok := v.(string)
	switch {
	case !ok:
		d.add(path, CodeType)
	case !slices.Contains(values, s):
		d.add(path, CodeValue)
		ok = false
	}
	return s, ok
}

func (d *decoder) structValue(base string, v any, path string) (any, bool) {
	s, owner, _, found := d.m.structIn(base, d.find)
	obj, ok := v.(map[string]any)
	if !found || s == nil || !ok {
		d.add(path, CodeType)
		return nil, false
	}
	// Member types of a struct are relative to the manifest that defines it.
	saved := d.m
	d.m = owner
	defer func() { d.m = saved }()
	return d.members(s.Members, obj, path)
}

func asInteger(v any) (int64, bool) {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, i >= -maxSafeInteger && i <= maxSafeInteger
		}
		f, err := x.Float64()
		return floatInteger(f, err == nil)
	case float64:
		return floatInteger(x, true)
	}
	return 0, false
}

func floatInteger(f float64, ok bool) (int64, bool) {
	if !ok || f != math.Trunc(f) || math.Abs(f) > maxSafeInteger {
		return 0, false
	}
	return int64(f), true
}

func asNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		return f, err == nil && !math.IsInf(f, 0)
	case float64:
		return x, true
	}
	return 0, false
}

// pointerEscaper is built once: building a Replacer per call dominated
// decoding large pages.
var pointerEscaper = strings.NewReplacer("~", "~0", "/", "~1")

func escapePointer(s string) string {
	if !strings.ContainsAny(s, "~/") {
		return s
	}
	return pointerEscaper.Replace(s)
}

// normalize turns any Go value into plain JSON values: string, bool, nil,
// float64 or json.Number, []any and map[string]any.
func normalize(v any) any {
	switch x := v.(type) {
	case nil, string, bool, float64, json.Number:
		return x
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[k] = normalize(e)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = normalize(e)
		}
		return out
	}
	return normalizeOther(v)
}

func normalizeOther(v any) any {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return json.Number(strconv.FormatInt(rv.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return json.Number(strconv.FormatUint(rv.Uint(), 10))
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	var out any
	if dec.Decode(&out) != nil {
		return nil
	}
	return out
}
