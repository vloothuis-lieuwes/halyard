package server

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// menuProvider serves a shell with menu "/_menu" and a menu page with
// main main entries, labelled unless bare is set.
type menuProvider struct {
	main int
	bare bool
}

func (menuProvider) Shell(context.Context) (*halyard.Shell, error) {
	return &halyard.Shell{Halyard: "2.1", Title: "App", Menu: "/_menu"}, nil
}

func (p menuProvider) Page(_ context.Context, path string, _ manifest.Caps) (*halyard.Page, error) {
	pg := &halyard.Page{Halyard: "2.1", Path: path, Title: "Menu", Position: "1"}
	for i := range p.main {
		id := fmt.Sprint("e", i)
		b := halyard.Block{ID: id, Type: "halyard.entry@1", Label: "Entry " + id}
		if p.bare {
			b.Label = ""
		}
		pg.Blocks = append(pg.Blocks, b)
		pg.Actions = append(pg.Actions, halyard.Action{ID: "go" + id, Kind: halyard.KindOpen, Label: "Open", To: "/" + id, Weight: "main",
			Scope: halyard.Scope{Level: halyard.LevelBlock, Target: &halyard.Target{ID: id}}})
	}
	return pg, nil
}

func (menuProvider) Submit(context.Context, *halyard.Submit, manifest.Caps) (*halyard.Outcome, error) {
	return &halyard.Outcome{Outcome: halyard.Stored}, nil
}

// The strict check reports a shell's menu page with more than 3 main
// entries (spec 10.6), also with another query; another page with as many
// passes.
func TestStrictMenuMainEntries(t *testing.T) {
	for _, tc := range []struct {
		main int
		path string
		code int
	}{{3, "/_menu", 200}, {4, "/_menu", 500}, {4, "/_menu?all=1", 500}, {4, "/board", 200}} {
		w := serve(t, menuProvider{main: tc.main}, Options{Validate: true}, httptest.NewRequest("GET", "/page?path="+url.QueryEscape(tc.path), nil))
		if w.Code != tc.code {
			t.Errorf("%d main entries on %s: %d %s", tc.main, tc.path, w.Code, w.Body)
		}
	}
}

// The strict check reports a menu entry without a label: a client leaves
// it out, since an id is never shown (spec 3, 10.6).
func TestStrictMenuEntryWithoutLabel(t *testing.T) {
	w := serve(t, menuProvider{main: 1, bare: true}, Options{Validate: true}, httptest.NewRequest("GET", "/page?path=%2F_menu", nil))
	if w.Code != 500 {
		t.Errorf("unlabelled entry: %d %s", w.Code, w.Body)
	}
}

func TestCheckMenuPaths(t *testing.T) {
	cat := manifest.BaselineCatalog()
	if got, want := CheckShell(cat, manifest.Caps{}, &halyard.Shell{Menu: "//evil.example"}), []string{"shell: menu breaks the path rules"}; !reflect.DeepEqual(got, want) {
		t.Errorf("shell: got %v, want %v", got, want)
	}
	if got := CheckShell(cat, manifest.Caps{}, &halyard.Shell{Menu: "/_menu"}); got != nil {
		t.Errorf("good shell menu: %v", got)
	}
	p := &halyard.Page{Halyard: halyard.Version, Path: "/p", Position: "1", Blocks: []halyard.Block{}, Menu: "/\\x"}
	if got, want := CheckPage(cat, manifest.Caps{}, p), []string{"page: menu breaks the path rules"}; !reflect.DeepEqual(got, want) {
		t.Errorf("page: got %v, want %v", got, want)
	}
	p.Menu = "/s/x/_menu"
	if got := CheckPage(cat, manifest.Caps{}, p); got != nil {
		t.Errorf("good page menu: %v", got)
	}
}
