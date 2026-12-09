package main

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The schemas are copies of spec/schema; TestSchemaCopies keeps them equal.
//
//go:embed schema/*.json
var schemaFS embed.FS

// schemas validates JSON values against spec/schema. It supports the subset
// of JSON Schema 2020-12 those files use and reports any other keyword as a
// failure, so a schema change cannot pass unchecked.
type schemas struct {
	docs    map[string]any
	regexps map[string]*regexp.Regexp
}

func loadSchemas() (*schemas, error) {
	s := &schemas{docs: map[string]any{}, regexps: map[string]*regexp.Regexp{}}
	for _, name := range []string{"halyard.schema.json", "manifest.schema.json"} {
		b, err := schemaFS.ReadFile("schema/" + name)
		if err != nil {
			return nil, err
		}
		v, err := decodeJSON(b)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		s.docs[name] = v
	}
	return s, nil
}

func decodeJSON(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("data after the JSON value")
	}
	return v, nil
}

// validate checks v against the definition def of halyard.schema.json, such
// as "page". It returns one line per problem.
func (s *schemas) validate(def string, v any) []string {
	var out []string
	s.check("halyard.schema.json", map[string]any{"$ref": "#/$defs/" + def}, v, "", &out)
	return out
}

var annotations = map[string]bool{
	"$schema": true, "$id": true, "$defs": true, "$comment": true,
	"title": true, "description": true, "default": true, "examples": true,
}

func (s *schemas) check(doc string, schema any, v any, at string, out *[]string) {
	if len(*out) >= 20 {
		return
	}
	fail := func(format string, args ...any) {
		where := at
		if where == "" {
			where = "/"
		}
		*out = append(*out, where+": "+fmt.Sprintf(format, args...))
	}
	switch sc := schema.(type) {
	case bool:
		if !sc {
			fail("not allowed")
		}
		return
	case map[string]any:
		for _, k := range sortedKeys(sc) {
			kw := sc[k]
			switch k {
			case "$ref":
				refDoc, sub, err := s.resolve(doc, kw.(string))
				if err != nil {
					fail("%v", err)
					continue
				}
				s.check(refDoc, sub, v, at, out)
			case "type":
				var types []any
				if t, ok := kw.(string); ok {
					types = []any{t}
				} else {
					types = kw.([]any)
				}
				if !slices.ContainsFunc(types, func(t any) bool { return hasType(v, t.(string)) }) {
					fail("want type %v, got %s", kw, typeOf(v))
				}
			case "enum":
				if !slices.ContainsFunc(kw.([]any), func(e any) bool { return jsonEqual(e, v) }) {
					fail("not one of %v", kw)
				}
			case "const":
				if !jsonEqual(kw, v) {
					fail("want %v", kw)
				}
			case "required":
				if o, ok := v.(map[string]any); ok {
					for _, r := range kw.([]any) {
						if _, has := o[r.(string)]; !has {
							fail("missing %q", r)
						}
					}
				}
			case "dependentRequired":
				if o, ok := v.(map[string]any); ok {
					for p, deps := range kw.(map[string]any) {
						if _, has := o[p]; !has {
							continue
						}
						for _, d := range deps.([]any) {
							if _, has := o[d.(string)]; !has {
								fail("%q needs %q", p, d)
							}
						}
					}
				}
			case "properties":
				if o, ok := v.(map[string]any); ok {
					props := kw.(map[string]any)
					for _, p := range sortedKeys(props) {
						if pv, has := o[p]; has {
							s.check(doc, props[p], pv, at+"/"+p, out)
						}
					}
				}
			case "additionalProperties":
				if o, ok := v.(map[string]any); ok {
					props, _ := sc["properties"].(map[string]any)
					for _, p := range sortedKeys(o) {
						if _, declared := props[p]; !declared {
							s.check(doc, kw, o[p], at+"/"+p, out)
						}
					}
				}
			case "propertyNames":
				if o, ok := v.(map[string]any); ok {
					for _, p := range sortedKeys(o) {
						s.check(doc, kw, p, at+"/"+p, out)
					}
				}
			case "items":
				if a, ok := v.([]any); ok {
					for i, item := range a {
						s.check(doc, kw, item, fmt.Sprintf("%s/%d", at, i), out)
					}
				}
			case "minItems":
				if a, ok := v.([]any); ok && int64(len(a)) < intOf(kw) {
					fail("fewer than %v items", kw)
				}
			case "maxItems":
				if a, ok := v.([]any); ok && int64(len(a)) > intOf(kw) {
					fail("more than %v items", kw)
				}
			case "minProperties":
				if o, ok := v.(map[string]any); ok && int64(len(o)) < intOf(kw) {
					fail("fewer than %v properties", kw)
				}
			case "minimum", "maximum":
				if n, ok := v.(json.Number); ok {
					c := numCmp(n, kw)
					if k == "minimum" && c < 0 {
						fail("less than %v", kw)
					} else if k == "maximum" && c > 0 {
						fail("more than %v", kw)
					}
				}
			case "uniqueItems":
				if a, ok := v.([]any); ok && kw == true {
					for i := range a {
						for j := i + 1; j < len(a); j++ {
							if jsonEqual(a[i], a[j]) {
								fail("items %d and %d are equal", i, j)
							}
						}
					}
				}
			case "minLength":
				if str, ok := v.(string); ok && int64(utf8.RuneCountInString(str)) < intOf(kw) {
					fail("shorter than %v", kw)
				}
			case "maxLength":
				if str, ok := v.(string); ok && int64(utf8.RuneCountInString(str)) > intOf(kw) {
					fail("longer than %v", kw)
				}
			case "pattern":
				if str, ok := v.(string); ok {
					re, err := s.regexp(kw.(string))
					if err != nil {
						fail("%v", err)
					} else if !re.MatchString(str) {
						fail("%q does not match %s", str, kw)
					}
				}
			case "not":
				if s.passes(doc, kw, v) {
					fail("matches a schema it must not match")
				}
			case "anyOf":
				if !slices.ContainsFunc(kw.([]any), func(sub any) bool { return s.passes(doc, sub, v) }) {
					fail("matches none of anyOf")
				}
			case "allOf":
				for _, sub := range kw.([]any) {
					s.check(doc, sub, v, at, out)
				}
			case "oneOf":
				n := 0
				for _, sub := range kw.([]any) {
					if s.passes(doc, sub, v) {
						n++
					}
				}
				if n != 1 {
					fail("matches %d of oneOf, want 1", n)
				}
			case "if":
				then, hasThen := sc["then"]
				els, hasElse := sc["else"]
				switch {
				case s.passes(doc, kw, v):
					if hasThen {
						s.check(doc, then, v, at, out)
					}
				case hasElse:
					s.check(doc, els, v, at, out)
				}
			case "then", "else":
			default:
				if !annotations[k] {
					fail("schema keyword %q is not supported", k)
				}
			}
		}
	default:
		fail("bad schema %T", schema)
	}
}

func (s *schemas) passes(doc string, schema, v any) bool {
	var out []string
	s.check(doc, schema, v, "", &out)
	return len(out) == 0
}

func (s *schemas) resolve(doc, ref string) (string, any, error) {
	file, frag, _ := strings.Cut(ref, "#")
	if file != "" {
		doc = file
	}
	node, ok := s.docs[doc]
	if !ok {
		return "", nil, fmt.Errorf("unknown schema %q", ref)
	}
	if frag == "" {
		return doc, node, nil
	}
	for _, part := range strings.Split(strings.TrimPrefix(frag, "/"), "/") {
		m, ok := node.(map[string]any)
		if !ok {
			return "", nil, fmt.Errorf("bad $ref %q", ref)
		}
		if node, ok = m[part]; !ok {
			return "", nil, fmt.Errorf("bad $ref %q", ref)
		}
	}
	return doc, node, nil
}

func (s *schemas) regexp(p string) (*regexp.Regexp, error) {
	if re, ok := s.regexps[p]; ok {
		return re, nil
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return nil, err
	}
	s.regexps[p] = re
	return re, nil
}

func hasType(v any, t string) bool {
	switch t {
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		r, ok := new(big.Rat).SetString(n.String())
		return ok && r.IsInt()
	case "number":
		_, ok := v.(json.Number)
		return ok
	}
	return typeOf(v) == t
}

func typeOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return fmt.Sprintf("%T", v)
}

func intOf(v any) int64 {
	n, _ := v.(json.Number).Int64()
	return n
}

// numCmp compares the JSON number n with the schema number kw as float64,
// which parses in bounded time whatever the exponent. A number that does
// not parse compares equal, so it fails no bound.
func numCmp(n json.Number, kw any) int {
	a, err := n.Float64()
	if err != nil && !math.IsInf(a, 0) {
		return 0
	}
	b, _ := kw.(json.Number).Float64()
	return cmp.Compare(a, b)
}

// jsonEqual compares JSON values; numbers compare by value.
func jsonEqual(a, b any) bool {
	switch x := a.(type) {
	case json.Number:
		y, ok := b.(json.Number)
		if !ok {
			return false
		}
		rx, okx := new(big.Rat).SetString(x.String())
		ry, oky := new(big.Rat).SetString(y.String())
		return okx && oky && rx.Cmp(ry) == 0
	case []any:
		y, ok := b.([]any)
		return ok && slices.EqualFunc(x, y, jsonEqual)
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, xv := range x {
			yv, has := y[k]
			if !has || !jsonEqual(xv, yv) {
				return false
			}
		}
		return true
	}
	return a == b
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
