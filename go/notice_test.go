package halyard

import (
	"strings"
	"testing"
)

func TestCleanNotice(t *testing.T) {
	for in, want := range map[string]string{
		"Created TKT-9.":   "Created TKT-9.",
		"Closed‮ TKT-1\a.": "Closed  TKT-1 .",
		"a\nb\x1b[31m":     "a b [31m",
		"⁧x⁩‏":             " x  ",
	} {
		if got := CleanNotice(in); got != want {
			t.Errorf("CleanNotice(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanNotice(strings.Repeat("\u202e\x00", 500)); got != strings.Repeat(" ", MaxNotice) {
		t.Errorf("controls: %q", got)
	}
	long := strings.Repeat("é", 300)
	if got := CleanNotice(long); len([]rune(got)) != MaxNotice {
		t.Errorf("length %d", len([]rune(got)))
	}
}

func TestNoticeOf(t *testing.T) {
	if NoticeOf(&Outcome{Outcome: Refused, Notice: "x"}) != "" {
		t.Error("refused outcome has a notice")
	}
	if NoticeOf(&Outcome{Outcome: Stored, Notice: "x"}) != "x" {
		t.Error("stored notice lost")
	}
	if NoticeOf(nil) != "" {
		t.Error("nil")
	}
}
