package manifest

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// MaxRoute is the most steps of a fallback route (spec/manifest.md 6.3).
const MaxRoute = 4

// Fallback is one entry of a type's fallback list (spec/manifest.md 6).
type Fallback struct {
	To    string           `json:"to"`
	Label *Expr            `json:"label,omitempty"`
	Props map[string]*Expr `json:"props,omitempty"`
	Doc   string           `json:"doc,omitempty"`
}

// Expr is a fallback expression. Exactly one of Value, From, Template, Each
// and Object is set.
type Expr struct {
	Value    json.RawMessage            `json:"value,omitempty"`
	From     *string                    `json:"from,omitempty"`
	Map      map[string]json.RawMessage `json:"map,omitempty"`
	Else     json.RawMessage            `json:"else,omitempty"`
	Template *string                    `json:"template,omitempty"`
	Each     *string                    `json:"each,omitempty"`
	To       *Expr                      `json:"to,omitempty"`
	Object   map[string]*Expr           `json:"object,omitempty"`
}

// MarshalJSON writes the members that are set. An empty map or object
// stays, so the expression keeps its meaning.
func (e *Expr) MarshalJSON() ([]byte, error) {
	out := map[string]any{}
	if e.Value != nil {
		out["value"] = e.Value
	}
	if e.From != nil {
		out["from"] = *e.From
	}
	if e.Map != nil {
		out["map"] = e.Map
	}
	if e.Else != nil {
		out["else"] = e.Else
	}
	if e.Template != nil {
		out["template"] = *e.Template
	}
	if e.Each != nil {
		out["each"] = *e.Each
	}
	if e.To != nil {
		out["to"] = e.To
	}
	if e.Object != nil {
		out["object"] = e.Object
	}
	return json.Marshal(out)
}

// Eval evaluates the expression against in. ok is false when it gives
// nothing.
func (e *Expr) Eval(in any) (v any, ok bool) {
	switch {
	case e.Value != nil:
		return rawValue(e.Value)
	case e.From != nil:
		v, ok = Resolve(in, *e.From)
		if e.Map == nil {
			return v, ok
		}
		if s, isString := v.(string); ok && isString {
			if m, hit := e.Map[s]; hit {
				return rawValue(m)
			}
		}
		if e.Else != nil {
			return rawValue(e.Else)
		}
		return nil, false
	case e.Template != nil:
		s, _ := Template(*e.Template, in)
		return s, true
	case e.Each != nil:
		items, isList := deref(in, *e.Each).([]any)
		if !isList || e.To == nil {
			return nil, false
		}
		out := []any{}
		for _, item := range items {
			if x, good := e.To.Eval(item); good {
				out = append(out, x)
			}
		}
		return out, true
	case e.Object != nil:
		out := map[string]any{}
		for _, k := range sortedKeys(e.Object) {
			if x, good := e.Object[k].Eval(in); good {
				out[k] = x
			}
		}
		return out, true
	}
	return nil, false
}

func deref(in any, ptr string) any {
	v, _ := Resolve(in, ptr)
	return v
}

func rawValue(raw json.RawMessage) (any, bool) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return nil, false
	}
	return v, true
}

// Resolve returns the value at JSON pointer ptr (RFC 6901) in v. ok is false
// when the pointer is malformed or does not resolve. An array index is a
// decimal without leading zeros; "-" never resolves.
func Resolve(v any, ptr string) (any, bool) {
	if ptr == "" {
		return v, true
	}
	if ptr[0] != '/' {
		return nil, false
	}
	for tok := range strings.SplitSeq(ptr[1:], "/") {
		tok, ok := unescapeToken(tok)
		if !ok {
			return nil, false
		}
		switch x := v.(type) {
		case map[string]any:
			if v, ok = x[tok]; !ok {
				return nil, false
			}
		case []any:
			i, good := arrayIndex(tok)
			if !good || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, true
}

func unescapeToken(tok string) (string, bool) {
	if !strings.Contains(tok, "~") {
		return tok, true
	}
	var sb strings.Builder
	for i := 0; i < len(tok); i++ {
		if tok[i] != '~' {
			sb.WriteByte(tok[i])
			continue
		}
		if i+1 >= len(tok) {
			return "", false
		}
		switch tok[i+1] {
		case '0':
			sb.WriteByte('~')
		case '1':
			sb.WriteByte('/')
		default:
			return "", false
		}
		i++
	}
	return sb.String(), true
}

func arrayIndex(tok string) (int, bool) {
	if tok == "" || len(tok) > 9 || (len(tok) > 1 && tok[0] == '0') {
		return 0, false
	}
	n := 0
	for _, c := range tok {
		if c < '0' || c > '9' {
			return 0, false
		}
		n = n*10 + int(c-'0')
	}
	return n, true
}

// Template fills t from in (spec/manifest.md 6.2). ok is false when t is
// malformed: an unmatched brace.
func Template(t string, in any) (string, bool) {
	var sb strings.Builder
	for i := 0; i < len(t); i++ {
		c := t[i]
		switch {
		case c == '{' && i+1 < len(t) && t[i+1] == '{':
			sb.WriteByte('{')
			i++
		case c == '}' && i+1 < len(t) && t[i+1] == '}':
			sb.WriteByte('}')
			i++
		case c == '{':
			end := strings.IndexByte(t[i+1:], '}')
			if end < 0 {
				return sb.String(), false
			}
			v, _ := Resolve(in, t[i+1:i+1+end])
			sb.WriteString(TemplateText(v))
			i += end + 1
		case c == '}':
			return sb.String(), false
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String(), true
}

// TemplateText is the text of v in a template: a string as is, a number in
// ECMAScript form, a boolean as true or false, and anything else as "".
func TemplateText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		f, err := x.Float64()
		if err != nil {
			return ""
		}
		return formatNumber(f)
	case float64:
		return formatNumber(x)
	}
	return ""
}

// formatNumber writes f as ECMAScript Number::toString does, which is also
// what encoding/json writes for a float64.
func formatNumber(f float64) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return ""
	}
	if f == 0 {
		return "0"
	}
	b, _ := json.Marshal(f)
	return string(b)
}
