package vectors

import "encoding/json"

// vectorEqual compares JSON values with an absent member equal to an empty
// one, as the vectors do.
func vectorEqual(a, b any) bool { return vectorJSON(a) == vectorJSON(b) }

func vectorJSON(v any) string {
	raw, _ := json.Marshal(v)
	var x any
	_ = json.Unmarshal(raw, &x)
	out, _ := json.Marshal(dropEmptyJSON(x))
	return string(out)
}

func dropEmptyJSON(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if e = dropEmptyJSON(e); e != nil {
				out[k] = e
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		if len(x) == 0 {
			return nil
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = dropEmptyJSON(e)
		}
		return out
	}
	return v
}
