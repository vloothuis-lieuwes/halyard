package tui

import (
	"net/url"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// Choice is one item a lens offers with [LensEnv.Choose].
type Choice struct {
	Label string
	Run   func() tea.Cmd
}

// choose shows a menu of choices.
func (m *model) choose(title string, cs []Choice) tea.Cmd {
	if len(cs) == 0 {
		return nil
	}
	mn := &menu{title: Line(clip(title, 256)), typeahead: true}
	for _, c := range cs {
		run := c.Run
		mn.items = append(mn.items, menuItem{label: Line(clip(c.Label, 512)), run: func(*model) tea.Cmd { return run() }})
	}
	return func() tea.Msg { return openMenuMsg{mn} }
}

// openBrowser opens u in the system browser. Tests replace it.
var openBrowser = func(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// maxURL is the longest address the app opens; the user must be able to
// read all of it before confirming.
const maxURL = 2048

// externalURL checks an address to open in the browser: an http or https
// URL with a host and no user info, or an absolute path, taken under the
// server's origin. The address must be printable ASCII without spaces or
// quotes, so what the user reads is what opens: no control, bidi or other
// non-ASCII characters (the server percent-encodes them). Anything else is
// refused.
func (m *model) externalURL(raw string) (string, bool) {
	if !plainASCII(raw) {
		return "", false
	}
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		if m.xfer == nil || !halyard.ValidPath(raw) {
			return "", false
		}
		u := m.xfer.base.Scheme + "://" + m.xfer.base.Host + raw
		return u, plainASCII(u)
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	s := u.String()
	return s, plainASCII(s)
}

// plainASCII reports whether s is 1 to maxURL bytes of printable ASCII
// other than space and the double quote.
func plainASCII(s string) bool {
	if s == "" || len(s) > maxURL {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; c <= ' ' || c >= 0x7f || c == '"' {
			return false
		}
	}
	return true
}

// openURL shows the full address and asks before it opens it in the
// system browser. The address goes to the opener as one argument, never
// through a shell.
func (m *model) openURL(raw string) tea.Cmd {
	u, ok := m.externalURL(raw)
	if !ok {
		m.setError(T("The app does not open this address."))
		return nil
	}
	// The whole address is shown, wrapped; externalURL bounds its length.
	mn := &menu{title: T("Open in the browser?"), body: u, items: []menuItem{
		{label: T("Cancel"), run: func(*model) tea.Cmd { return nil }},
		{label: T("Open"), run: func(m *model) tea.Cmd {
			if err := openBrowser(u); err != nil {
				m.setError(T("Could not start the browser."))
			} else {
				m.setInfo(T("Opened in the browser."))
			}
			return nil
		}},
	}}
	return func() tea.Msg { return openMenuMsg{mn} }
}
