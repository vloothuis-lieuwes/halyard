package tui

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

func factsPage() *halyard.Page {
	return &halyard.Page{
		Halyard: halyard.Version, Path: "/p", Title: "Personeelsadministratie", Position: "1",
		Blocks: []halyard.Block{{ID: "b", Type: "halyard.entry@1", Label: "Entry"}},
		Facts: halyard.FactList{
			{Label: "Status", Value: "In review", Tone: halyard.ToneWaiting, Action: "status"},
			{Label: "Deadline", Value: "3 dec. 2026", Kind: "date", Raw: "2026-12-03"},
		},
		Actions: []halyard.Action{{ID: "status", Label: "Change status", Kind: halyard.KindOpen, To: "/p/status",
			Scope: halyard.Scope{Level: halyard.LevelPage}}},
	}
}

// screenLines returns the plain lines of the screen.
func screenLines(h *harness) []string {
	return strings.Split(plain(h.m.render()), "\n")
}

// mainCol is the part of a framed screen line inside the main column, the
// rightmost box, without its padding.
func mainCol(line string) string {
	parts := strings.Split(line, "│")
	if len(parts) < 3 {
		return ""
	}
	return strings.TrimSpace(parts[len(parts)-2])
}

func TestFactsOnSecondHeaderLine(t *testing.T) {
	h := newHarness(t, factsPage(), nil)
	h.untilStatic()
	lines := screenLines(h)
	// Line 0 is the top border of the frames; the header starts on line 1.
	if title := mainCol(lines[1]); !strings.HasSuffix(title, "Personeelsadministratie") || strings.Contains(title, "In review") {
		t.Fatalf("title line %q", lines[1])
	}
	if got := mainCol(lines[2]); got != "[In review]  Deadline 3 dec. 2026" {
		t.Fatalf("facts line %q", lines[2])
	}
	if !strings.HasPrefix(mainCol(lines[3]), "───") {
		t.Fatalf("rule not under the facts: %q", lines[3])
	}
	if len(lines) != 30 {
		t.Fatalf("screen has %d lines, want 30", len(lines))
	}
	// The header takes no focus: the fact's action is in the page menu,
	// which opens below the facts and the rule.
	h.key("p")
	h.until("Change status")
	lines = screenLines(h)
	if mainCol(lines[2]) != "[In review]  Deadline 3 dec. 2026" || !strings.HasPrefix(mainCol(lines[3]), "───") {
		t.Fatalf("menu covers the facts:\n%s", strings.Join(lines[:8], "\n"))
	}
	if !strings.Contains(lines[4], "╭") || !strings.Contains(strings.Join(lines[5:8], "\n"), "Change status") {
		t.Fatalf("menu not under the rule:\n%s", strings.Join(lines[:8], "\n"))
	}
}

func TestFactLinesWrapAndStyle(t *testing.T) {
	facts := []halyard.Fact{
		{Label: "Status", Value: "In review", Tone: halyard.ToneDanger},
		{Label: "Owner", Value: "Ada Lovelace"},
		{Label: "Key", Value: "TKT-42"},
		{Label: "Note", Value: strings.Repeat("word ", 12)},
	}
	got := factLines(facts, 24)
	want := []string{
		"[In review]",
		"Owner Ada Lovelace",
		"Key TKT-42",
		"Note word word word word",
		"word word word word word",
		"word word word",
	}
	for i := range got {
		got[i] = strings.TrimRight(plain(got[i]), " ")
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if wide := factLines(facts[:3], 80); len(wide) != 1 {
		t.Fatalf("facts that fit take one line: %q", wide)
	}
	if s := drawFact(facts[0]); !strings.Contains(s, "\x1b[") {
		t.Fatalf("toned fact not coloured: %q", s)
	}
	if s := drawFact(halyard.Fact{Label: "X", Value: "y", Tone: "sparkly"}); plain(s) != "X y" {
		t.Fatalf("unknown tone not neutral: %q", plain(s))
	}
}

func TestFactsShrinkTheBody(t *testing.T) {
	p := factsPage()
	for i := range 40 {
		p.Blocks = append(p.Blocks, halyard.Block{ID: "x" + string(rune('a'+i)), Type: "halyard.entry@1", Label: "Row"})
	}
	h := newHarness(t, p, nil)
	h.untilStatic()
	with := strings.Count(plain(h.m.render()), "Row")
	h.m.top().facts = nil
	without := strings.Count(plain(h.m.render()), "Row")
	if with >= without {
		t.Fatalf("rows shown with facts %d, without %d", with, without)
	}
	h.m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if n := len(screenLines(h)); n != 30 {
		t.Fatalf("screen has %d lines", n)
	}
}

func TestFactProblemsAreLogged(t *testing.T) {
	p := factsPage()
	p.Facts = append(p.Facts,
		halyard.Fact{Label: "Owner", Value: "Ada", Action: "nope"},
		halyard.Fact{Label: "Empty", Value: ""},
		halyard.Fact{Label: "Evil", Value: "v" + evil},
		halyard.Fact{Label: "Extra", Value: "x"})
	h := newHarness(t, p, nil)
	var buf bytes.Buffer
	h.m.r.SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	screen := h.untilStatic()
	if n := strings.Count(buf.String(), "code=budget"); n != 1 {
		t.Errorf("budget logged %d times", n)
	}
	for _, want := range []string{"at=/facts/2/action code=value", "at=/facts/3/value code=value", "at=/facts code=budget"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, buf.String())
		}
	}
	if strings.Contains(screen, "Empty") {
		t.Fatal("fact with an empty value drawn")
	}
	if !strings.Contains(plain(screen), "Owner Ada") || !strings.Contains(plain(screen), "Evil v") {
		t.Fatalf("kept facts not drawn:\n%s", plain(screen))
	}
	if strings.Contains(screen, "\x1b]52") || strings.Contains(screen, "\x1b[2J") || strings.ContainsAny(screen, "\a\u009b\u202e\u2028") {
		t.Fatalf("escape sequence from a fact reached the screen:\n%q", screen)
	}
}

// Within the server budget every fact shows, however many lines it takes.
// Over it, the header keeps at most max(2, height/3) lines of facts, ends
// the last with "…" and logs that once.
func TestFactsClipOnlyOverBudget(t *testing.T) {
	long := func(n int) halyard.FactList {
		var l halyard.FactList
		for i := range n {
			l = append(l, halyard.Fact{Label: "Fact" + string(rune('A'+i)), Value: strings.Repeat("word ", 5) + "end"})
		}
		return l
	}
	factLinesOf := func(h *harness) []string {
		// Line 0 is the top border, line 1 the title line.
		lines := screenLines(h)
		var out []string
		for _, l := range lines[2:] {
			c := mainCol(l)
			if strings.HasPrefix(c, "───") {
				break
			}
			out = append(out, c)
		}
		return out
	}

	// 116 code points: within the budget, on 4 lines of 40 columns.
	p := factsPage()
	p.Facts = halyard.FactList{
		{Label: "Note", Value: strings.TrimSpace(strings.Repeat("word ", 19))},
		{Label: "Key", Value: "TKT-42"},
		{Label: "Due", Value: "3 dec."},
	}
	h := newHarness(t, p, nil)
	h.untilStatic()
	h.m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	within := factLinesOf(h)
	if got := strings.Join(within, "\n"); len(within) <= 3 || strings.Contains(got, "…") || !strings.Contains(got, "Due 3 dec.") {
		t.Fatalf("facts within the budget clipped:\n%s", got)
	}

	p = factsPage()
	p.Facts = long(6)
	h = newHarness(t, p, nil)
	var buf bytes.Buffer
	h.m.r.SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
	h.untilStatic()
	h.m.Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	over := factLinesOf(h)
	if len(over) != 3 || !strings.HasSuffix(over[2], "…") {
		t.Fatalf("facts over the budget not clipped to 3 lines:\n%s", strings.Join(over, "\n"))
	}
	if n := len(screenLines(h)); n != 10 {
		t.Fatalf("screen has %d lines", n)
	}
	h.m.render()
	if n := strings.Count(buf.String(), "page facts clipped"); n != 1 {
		t.Fatalf("clip logged %d times:\n%s", n, buf.String())
	}
}
