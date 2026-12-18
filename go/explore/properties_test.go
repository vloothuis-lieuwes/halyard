package explore

import (
	h "github.com/vloothuis-lieuwes/halyard/go"
	"reflect"
	"testing"
)

func TestPropertyCoverage(t *testing.T) {
	c := config(fixture{page: func(path string) *h.Page {
		return pageAt(path, pageAction("go", h.KindOpen, "/next"), pageAction("other", h.KindOpen, "/other"))
	}})
	c.Properties = func() []Property {
		return []Property{ExpectResult("go", "navigate"), ExpectResult("other", "navigate")}
	}
	trace := Trace{Steps: []Step{{Action: "go"}}}
	r, err := c.Replay(t.Context(), trace)
	if err != nil {
		t.Fatal(err)
	}
	cov := r.Coverage
	if !reflect.DeepEqual(cov.Uncovered(), []string{"other expects navigate"}) || cov.Properties["go expects navigate"] != (CheckCounts{1, 1, 1}) || len(cov.Offered) != 3 {
		t.Fatal(cov)
	}
	for k := range cov.Actions {
		if cov.Outcomes[k]["navigate"] != 1 {
			t.Fatal(cov)
		}
	}
	c.Properties = func() []Property { return []Property{ExpectResult("go", "stored")} }
	r, err = c.Replay(t.Context(), trace)
	if err == nil || r.Coverage.Properties["go expects stored"] != (CheckCounts{1, 1, 0}) {
		t.Fatal(r, err)
	}
}
