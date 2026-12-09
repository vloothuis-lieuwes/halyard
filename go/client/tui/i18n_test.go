package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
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
	if got := Zone().String(); got != "Europe/Amsterdam" {
		t.Errorf("Zone() = %q", got)
	}
	setLocale("nl-BE", "")
	if got := T("Loading…"); got != "Laden…" {
		t.Errorf("nl-BE Loading = %q", got)
	}
	setLocale("en-GB", "Not/AZone")
	if got := T("Cancel"); got != "Cancel" {
		t.Errorf("en-GB Cancel = %q", got)
	}
	if Zone() != time.Local {
		t.Errorf("bad zone gives %v, want local", Zone())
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

func TestEnvLang(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"LANG": "nl_NL.UTF-8"}, "nl-NL"},
		{map[string]string{"LANG": "en_US.UTF-8", "LC_MESSAGES": "nl_BE"}, "nl-BE"},
		{map[string]string{"LC_ALL": "de_DE@euro", "LC_MESSAGES": "nl_BE", "LANG": "en"}, "de-DE"},
		{map[string]string{"LANG": "C.UTF-8"}, ""},
		{map[string]string{"LC_ALL": "POSIX", "LANG": "nl"}, ""},
		{map[string]string{}, ""},
	} {
		if got := envLang(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("envLang(%v) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestStartLang(t *testing.T) {
	// The device zone stands for TZ, which Go reads once at start.
	ny, _ := time.LoadLocation("America/New_York")
	local := deviceZone.Swap(ny)
	t.Cleanup(func() { deviceZone.Store(local); setLocale("", "") })
	var gotLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotLang = r.Header.Get("Accept-Language")
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c, _ := client.New(srv.URL, nil, "")
	c.SetLang("nl-NL")
	setLocale("nl-NL", "")
	m := &model{ctx: context.Background(), c: c, r: NewRenderers(), lang: "nl-NL"}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	if got := m.View().Content; !strings.Contains(got, "Laden…") {
		t.Errorf("before the shell: %q", got)
	}
	// The first command of Init asks for the shell.
	m.Update(m.Init()().(tea.BatchMsg)[0]())
	if gotLang != "nl-NL" {
		t.Errorf("Accept-Language = %q", gotLang)
	}
	if !strings.HasPrefix(m.status, "Kon de shell niet laden: ") {
		t.Errorf("shell error = %q", m.status)
	}
	if got, _ := formatInstant("2026-12-03T14:00:00Z"); got != "2026-12-03 09:00" {
		t.Errorf("instant before the shell = %q, want TZ", got)
	}

	m.Update(shellMsg{shell: &halyard.Shell{Halyard: halyard.Version, Title: "T", Lang: "en", TimeZone: "Asia/Tokyo"}})
	if got := T("Cancel"); got != "Cancel" {
		t.Errorf("shell lang en: Cancel = %q", got)
	}
	if got, _ := formatInstant("2026-12-03T14:00:00Z"); got != "2026-12-03 23:00" {
		t.Errorf("instant in shell zone = %q", got)
	}
	m.Update(shellMsg{shell: &halyard.Shell{Halyard: halyard.Version, Title: "T", TimeZone: "Not/AZone"}})
	if got := T("Cancel"); got != "Annuleren" {
		t.Errorf("shell without lang: Cancel = %q", got)
	}
	if got, _ := formatInstant("2026-12-03T14:00:00Z"); got != "2026-12-03 09:00" {
		t.Errorf("instant for a bad shell zone = %q, want TZ", got)
	}

	for _, bad := range []string{"nl\r\nX-Evil: 1", "nl\u2028", "nl\u0085", "nl;q=1", "ñl"} {
		c.SetLang(bad)
		c.Shell(context.Background())
		if gotLang != "" {
			t.Errorf("bad tag %q sent as %q", bad, gotLang)
		}
	}
}
