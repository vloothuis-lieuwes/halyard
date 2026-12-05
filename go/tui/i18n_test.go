package tui

import (
	"testing"
	"time"
)

func TestLocale(t *testing.T) {
	t.Cleanup(func() { setLocale("", "") })
	setLocale("nl", "Europe/Amsterdam")
	if got := T("Cancel"); got != "Annuleren" {
		t.Errorf("nl Cancel = %q", got)
	}
	if got, _ := formatInstant("2026-12-03T14:00:00Z"); got != "2026-12-03 15:00" {
		t.Errorf("instant in Amsterdam = %q", got)
	}
	setLocale("nl-BE", "")
	if got := T("Loading…"); got != "Laden…" {
		t.Errorf("nl-BE Loading = %q", got)
	}
	setLocale("en-GB", "Not/AZone")
	if got := T("Cancel"); got != "Cancel" {
		t.Errorf("en-GB Cancel = %q", got)
	}
	if curZone.Load() != time.Local {
		t.Errorf("bad zone gives %v, want local", curZone.Load())
	}
	if _, ok := formatInstant("yesterday"); ok {
		t.Error("formatInstant accepted a non-instant")
	}
}

func TestPickLang(t *testing.T) {
	for tag, want := range map[string]string{"nl": "nl", "NL-nl": "nl", "en-GB": "en", "fr": "en", "": "en"} {
		if got := pickLang(tag); got != want {
			t.Errorf("pickLang(%q) = %q, want %q", tag, got, want)
		}
	}
}

func TestNLComplete(t *testing.T) {
	for k, v := range nl {
		if v == "" {
			t.Errorf("nl %q is empty", k)
		}
	}
}
