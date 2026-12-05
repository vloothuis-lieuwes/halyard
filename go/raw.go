package halyard

import "errors"

// MaxRaw is the most characters a field's raw value may have (spec 17).
const MaxRaw = 64

// ErrMalformedRaw reports a raw value that does not match the form for its
// kind, or money without a well-formed currency. A client shows the
// field's value and reports it to developers (spec 17, 19).
var ErrMalformedRaw = errors.New("halyard: malformed raw value")

// RawValue is the typed value of a field (spec 17). Currency is empty
// unless Kind is money.
type RawValue struct {
	Kind     string `json:"kind"`
	Raw      string `json:"raw"`
	Currency string `json:"currency"`
}

// ParseRaw reads the typed value of a field from its kind, raw and
// currency members (spec 17). It answers ok false and a nil error when the
// field has no raw value: an empty or unknown kind, or an empty raw. It
// answers ErrMalformedRaw when raw or currency is not well formed.
func ParseRaw(kind, raw, currency string) (v RawValue, ok bool, err error) {
	if raw == "" {
		return RawValue{}, false, nil
	}
	var good bool
	switch kind {
	case "date":
		good = len(raw) == 10 && isDate(raw)
	case "instant":
		good = isInstant(raw)
	case "number":
		good = isNumber(raw)
	case "money":
		good = isNumber(raw) && isCurrency(currency)
	default:
		return RawValue{}, false, nil
	}
	if !good || len(raw) > MaxRaw {
		return RawValue{}, false, ErrMalformedRaw
	}
	if kind != "money" {
		currency = ""
	}
	return RawValue{Kind: kind, Raw: raw, Currency: currency}, true, nil
}

// digits reports whether s[i:i+n] is all ASCII digits, and their value.
func digits(s string, i, n int) (int, bool) {
	if i+n > len(s) {
		return 0, false
	}
	v := 0
	for _, c := range []byte(s[i : i+n]) {
		if c < '0' || c > '9' {
			return 0, false
		}
		v = v*10 + int(c-'0')
	}
	return v, true
}

// isDate checks the YYYY-MM-DD prefix of s: a real Gregorian date.
func isDate(s string) bool {
	y, okY := digits(s, 0, 4)
	m, okM := digits(s, 5, 2)
	d, okD := digits(s, 8, 2)
	if !okY || !okM || !okD || s[4] != '-' || s[7] != '-' || m < 1 || m > 12 || d < 1 {
		return false
	}
	days := [13]int{0, 31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}[m]
	if m == 2 && y%4 == 0 && (y%100 != 0 || y%400 == 0) {
		days = 29
	}
	return d <= days
}

// isInstant checks YYYY-MM-DDTHH:MM:SS[.f{1,9}](Z|±HH:MM), without -00:00.
func isInstant(s string) bool {
	if len(s) < 20 || !isDate(s) || s[10] != 'T' || s[13] != ':' || s[16] != ':' {
		return false
	}
	h, okH := digits(s, 11, 2)
	mi, okM := digits(s, 14, 2)
	se, okS := digits(s, 17, 2)
	if !okH || !okM || !okS || h > 23 || mi > 59 || se > 59 {
		return false
	}
	i := 19
	if s[i] == '.' {
		j := i + 1
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if n := j - i - 1; n < 1 || n > 9 {
			return false
		}
		i = j
	}
	rest := s[i:]
	if rest == "Z" {
		return true
	}
	if len(rest) != 6 || (rest[0] != '+' && rest[0] != '-') || rest[3] != ':' {
		return false
	}
	oh, okOH := digits(rest, 1, 2)
	om, okOM := digits(rest, 4, 2)
	return okOH && okOM && oh <= 23 && om <= 59 && rest != "-00:00"
}

// isNumber checks -?(0|[1-9][0-9]*)(\.[0-9]+)? without a negative zero.
func isNumber(s string) bool {
	i, neg := 0, false
	if i < len(s) && s[i] == '-' {
		i, neg = 1, true
	}
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	intPart := s[start:i]
	if intPart == "" || (len(intPart) > 1 && intPart[0] == '0') {
		return false
	}
	nonzero := intPart != "0"
	if i < len(s) {
		if s[i] != '.' {
			return false
		}
		i++
		fs := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			if s[i] != '0' {
				nonzero = true
			}
			i++
		}
		if i == fs || i != len(s) {
			return false
		}
	}
	return !neg || nonzero
}

func isCurrency(s string) bool {
	if len(s) != 3 {
		return false
	}
	for _, c := range []byte(s) {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}
