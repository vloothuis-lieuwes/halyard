package halyard

import (
	"reflect"
	"testing"
)

func TestNavRegionProblems(t *testing.T) {
	s := &Shell{
		Regions: []Region{{ID: "peek", Type: "x.pane@1"}},
		Nav: []NavItem{
			{Label: "A", Path: "/a"},
			{Label: "B", Path: "/b", Region: "peek"},
			{Label: "C", Path: "/c", Region: "Peek!"},
			{Label: "D", Path: "/d", Region: "detail"},
		},
	}
	want := []string{"nav: a region id breaks the grammar", "nav: a region names no region of the shell"}
	if got := NavRegionProblems(s); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := NavRegionProblems(nil); got != nil {
		t.Errorf("nil shell: %v", got)
	}
}
