package server

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// TestCheckVectors runs the check cases of spec/vectors against Check.
func TestCheckVectors(t *testing.T) {
	for _, f := range []string{"check", "autosave", "marks"} {
		t.Run(f, func(t *testing.T) { checkVectors(t, f) })
	}
}

func checkVectors(t *testing.T, file string) {
	raw, err := os.ReadFile("../../spec/vectors/" + file + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var vf struct {
		Cases []struct {
			Name   string          `json:"name"`
			Op     string          `json:"op"`
			Page   *halyard.Page   `json:"page"`
			Submit *halyard.Submit `json:"submit"`
			Expect json.RawMessage `json:"expect"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &vf); err != nil {
		t.Fatal(err)
	}
	for _, c := range vf.Cases {
		if c.Op != "check" {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			var got any
			a, p := Check(c.Page, c.Submit)
			if p != nil {
				p.Detail = ""
				got = p
			} else {
				got = map[string]string{"action": a.ID}
			}
			gb, _ := json.Marshal(got)
			var g, w any
			_ = json.Unmarshal(gb, &g)
			_ = json.Unmarshal(c.Expect, &w)
			if !reflect.DeepEqual(g, w) {
				t.Errorf("got %s, want %s", gb, c.Expect)
			}
		})
	}
}
