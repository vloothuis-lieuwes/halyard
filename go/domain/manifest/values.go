package manifest

// Helpers for generated code. They read values from Result.Value, where each
// member already has the right type, and write values for encoding.

// String returns v as a string, or "".
func String(v any) string { s, _ := v.(string); return s }

// Int returns v as an int64, or 0.
func Int(v any) int64 { i, _ := v.(int64); return i }

// Float returns v as a float64, or 0.
func Float(v any) float64 { f, _ := v.(float64); return f }

// Bool returns v as a bool, or false.
func Bool(v any) bool { b, _ := v.(bool); return b }

// Object returns v as an object, or nil.
func Object(v any) map[string]any { m, _ := v.(map[string]any); return m }

// List converts a decoded list with f. It never returns nil.
func List[T any](v any, f func(any) T) []T {
	items, _ := v.([]any)
	out := make([]T, 0, len(items))
	for _, item := range items {
		out = append(out, f(item))
	}
	return out
}

// Optional converts a decoded struct with f, or returns nil when it is absent.
func Optional[T any](v any, f func(any) T) *T {
	if v == nil {
		return nil
	}
	x := f(v)
	return &x
}

// ListValue encodes a list with f. It never returns nil.
func ListValue[T, U any](xs []T, f func(T) U) []any {
	out := make([]any, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

// Self returns x. Generated code passes it to ListValue for scalars.
func Self[T any](x T) T { return x }

// EnumOr returns v, or def when v is empty. Generated encoders use it for
// optional enum members, so an unset member encodes as its default
// instead of an empty string that is not one of the values.
func EnumOr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
