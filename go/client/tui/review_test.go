package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func (h *harness) ctrl(r rune) {
	_, cmd := h.m.Update(tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl})
	h.run(cmd)
}

func (h *harness) typeText(s string) {
	for _, r := range s {
		_, cmd := h.m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		h.run(cmd)
	}
}

// captures returns the capture folders in dir.
func captures(t *testing.T, dir string) []string {
	t.Helper()
	es, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var out []string
	for _, e := range es {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func readCapture(t *testing.T, folder string) (map[string]any, []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(folder, "capture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	txt, err := os.ReadFile(filepath.Join(folder, "screen.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return rec, strings.Split(string(txt), "\n")
}

func capturePage() *halyard.Page {
	p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"))
	p.Markup = []halyard.Markup{{ID: "s", Kind: "halyard.section@1", Label: "Today", Start: "a", End: "b"}}
	p.Actions = []halyard.Action{nav("open", "/other?id={id}")}
	return p
}

func TestReviewCaptureOfAListRow(t *testing.T) {
	h := newHarness(t, capturePage(), nil)
	dir := filepath.Join(t.TempDir(), "review")
	h.m.reviewDir = dir
	h.until("Beta")
	h.key("j")
	h.key("j")
	h.ctrl('o')
	h.until("Review note:")
	h.typeText("Too tight")
	h.key("enter")
	h.until("Review saved")
	folders := captures(t, dir)
	if len(folders) != 1 {
		t.Fatalf("%d captures", len(folders))
	}
	rec, lines := readCapture(t, folders[0])
	target := rec["target"].(map[string]any)
	if rec["format"] != "halyard.review@1" || rec["note"] != "Too tight" || target["kind"] != "block" || target["id"] != "b" {
		t.Fatalf("record %v", rec)
	}
	if b := target["block"].(map[string]any); b["label"] != "Beta" || b["type"] != "halyard.entry@1" {
		t.Fatalf("block %v", b)
	}
	if acts := target["actions"].([]any); len(acts) != 1 || acts[0].(map[string]any)["id"] != "open" {
		t.Fatalf("actions %v", acts)
	}
	anc := rec["ancestors"].([]any)
	if len(anc) != 1 || anc[0].(map[string]any)["id"] != "s" || anc[0].(map[string]any)["type"] != "halyard.section@1" {
		t.Fatalf("ancestors %v", anc)
	}
	pg := rec["page"].(map[string]any)
	if pg["path"] != "/p" || pg["position"] != "1" || pg["halyard"] != halyard.Version {
		t.Fatalf("page %v", pg)
	}
	cl := rec["client"].(map[string]any)
	if cl["name"] != "halyard-tui" || cl["window"].(map[string]any)["width"] != 100.0 {
		t.Fatalf("client %v", cl)
	}
	// The rect points at the row on the plain screen.
	r := rec["rect"].(map[string]any)
	y, x := int(r["y"].(float64)), int(r["x"].(float64))
	if r["unit"] != "cell" || r["height"] != 1.0 || y >= len(lines) {
		t.Fatalf("rect %v", r)
	}
	if row := ansi.Cut(lines[y], x, x+int(r["width"].(float64))); !strings.Contains(row, "Beta") {
		t.Fatalf("rect %v covers %q", r, row)
	}
	ansiScreen, _ := os.ReadFile(filepath.Join(folders[0], "screen.ansi"))
	if strings.Contains(string(ansiScreen), reviewMarker) || strings.Contains(strings.Join(lines, "\n"), "\x1b") {
		t.Fatal("marker or escapes left in the saved screen")
	}
	// The screen is the one at the key press, without the note line.
	if strings.Contains(string(ansiScreen), "Review note") {
		t.Fatal("note line in the screen")
	}
	for _, f := range []string{"capture.json", "screen.txt", "screen.ansi"} {
		st, err := os.Stat(filepath.Join(folders[0], f))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", f, err, st)
		}
	}
	if st, _ := os.Stat(dir); st.Mode().Perm() != 0o700 {
		t.Fatalf("folder mode %v", st.Mode())
	}
	if ig, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(ig) != "*\n" {
		t.Fatalf(".gitignore %q", ig)
	}
}

func TestReviewCaptureEscDropsAndKeyIsInertWithoutFolder(t *testing.T) {
	h := newHarness(t, capturePage(), nil)
	h.until("Beta")
	h.ctrl('o')
	if h.m.note != nil {
		t.Fatal("capture without a review folder")
	}
	dir := t.TempDir()
	h.m.reviewDir = dir
	h.ctrl('o')
	h.until("Review note:")
	h.typeText("x")
	h.key("esc")
	h.until("Review capture dropped.")
	if f := captures(t, dir); len(f) != 0 {
		t.Fatalf("captures %v", f)
	}
	// esc closed the note only: the page is still shown, not left.
	if len(h.m.stack) != 1 {
		t.Fatalf("stack %d", len(h.m.stack))
	}
}

// linesLens is testLens on its own line per block, reporting its lines.
type linesLens struct{ testLens }

func (l *linesLens) View(width, height int, st LensState) string {
	var out []string
	for i, b := range l.p.Page.Blocks {
		mark := "  "
		if i == l.sel {
			mark = "> "
		}
		out = append(out, mark+b.Name())
	}
	return strings.Join(out, "\n")
}

func (l *linesLens) SelectedLines() (int, int, bool) { return l.sel, 1, true }

func TestReviewCaptureInALens(t *testing.T) {
	for _, reports := range []bool{true, false} {
		p := testPage("/p", "P", entry("a", "Alpha"), entry("b", "Beta"))
		p.Lens = "t.strip@1"
		s := &server{pages: map[string]*halyard.Page{"/p": p}}
		s.shell = halyard.Shell{Halyard: halyard.Version, Title: "S", Home: "/p"}
		r := NewRenderers()
		r.Vocabulary(testManifest)
		Lens(r, "t.strip@1", func(*halyard.Page) bool { return true }, func(env LensEnv) LensView {
			if reports {
				return &linesLens{testLens{env: env}}
			}
			return &testLens{env: env}
		})
		h := newMulti(t, s, r)
		dir := t.TempDir()
		h.m.reviewDir = dir
		if reports {
			h.until("> Alpha")
		} else {
			h.until("{Alpha}")
		}
		h.key("right")
		h.ctrl('o')
		h.key("enter")
		h.until("Review saved")
		rec, lines := readCapture(t, captures(t, dir)[0])
		if tg := rec["target"].(map[string]any); tg["id"] != "b" || tg["kind"] != "block" {
			t.Fatalf("target %v", tg)
		}
		rect, has := rec["rect"].(map[string]any)
		if has != reports {
			t.Fatalf("reports %v: rect %v", reports, rec["rect"])
		}
		if reports {
			y, x := int(rect["y"].(float64)), int(rect["x"].(float64))
			if row := ansi.Cut(lines[y], x, x+int(rect["width"].(float64))); !strings.HasPrefix(row, "> Beta") {
				t.Fatalf("rect covers %q", row)
			}
		}
	}
}

func TestReviewCaptureOfTheMenu(t *testing.T) {
	h := newHarness(t, capturePage(), nil)
	// Wide enough for the menu column (menuColumnWidth).
	h.m.Update(tea.WindowSizeMsg{Width: 160, Height: 30})
	dir := t.TempDir()
	h.m.reviewDir = dir
	h.until("Beta")
	h.until("Home")
	h.key("tab")
	if h.m.focus != menuID {
		t.Fatalf("focus %q", h.m.focus)
	}
	h.ctrl('o')
	h.key("enter")
	h.until("Review saved")
	rec, lines := readCapture(t, captures(t, dir)[0])
	tg := rec["target"].(map[string]any)
	// The menu is a page like any other: the target is its selected entry.
	if tg["kind"] != "block" || tg["id"] != "m0" || rec["page"].(map[string]any)["path"] != "/_menu" {
		t.Fatalf("target %v, page %v", tg, rec["page"])
	}
	rect := rec["rect"].(map[string]any)
	if y := int(rect["y"].(float64)); !strings.Contains(lines[y], "Home") {
		t.Fatalf("rect %v on %q", rect, lines[y])
	}
}

func TestWriteReviewNamesByTimeAndCounts(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 7, 10, 11, 12, 345e6, time.FixedZone("x", 3600))
	var got []string
	for range 3 {
		out, err := writeReview(dir, at, map[string][]byte{"capture.json": []byte("{}")})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, filepath.Base(out))
	}
	want := []string{"20261207T091112.345Z", "20261207T091112.345Z-2", "20261207T091112.345Z-3"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("names %v", got)
	}
}
