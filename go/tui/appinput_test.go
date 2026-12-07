package tui

import (
	"strings"
	"testing"
)

func TestAppInputControl(t *testing.T) {
	r := NewRenderers()
	Input(r, "acme.color", InputControl{Placeholder: "#rrggbb", Swatch: func(v string) (string, bool) { return v, true }})
	fd := newField(input{Name: "c", Type: "acme.color", Value: "#3366cc", Pattern: "#[0-9a-f]{6}"}, 40).setApp(r)
	if fd.in.Type != "text" || fd.text.Placeholder != "#rrggbb" {
		t.Fatalf("type %q placeholder %q", fd.in.Type, fd.text.Placeholder)
	}
	if !strings.Contains(fd.swatch(), "██") {
		t.Errorf("no swatch for a colour")
	}
	fd.text.SetValue("red\x1b]0;x\x07")
	if fd.swatch() != "" {
		t.Errorf("swatch for a value that is no colour")
	}
	if _, msg := fd.value(false); msg == "" {
		t.Errorf("the pattern hint is not checked on an app type")
	}
	plain := newField(input{Name: "c", Type: "other.color"}, 40).setApp(r)
	if plain.app != nil || plain.swatch() != "" {
		t.Errorf("an unregistered app type has a control")
	}
}

func TestInputRefusesCoreTypes(t *testing.T) {
	for _, typ := range []string{"text", "date", "halyard.color", "a.b.c"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: no panic", typ)
				}
			}()
			Input(NewRenderers(), typ, InputControl{})
		}()
	}
}
