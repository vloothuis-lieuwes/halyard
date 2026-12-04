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
	mn := &menu{title: Line(clip(title, 256))}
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

// externalURL checks an address to open in the browser: an http or https
// URL with a host and no user info, or an absolute path, taken under the
// server's origin. Anything else is refused.
func (m *model) externalURL(raw string) (string, bool) {
	if strings.HasPrefix(raw, "/") && !strings.HasPrefix(raw, "//") {
		if m.xfer == nil || !halyard.ValidPath(raw) {
			return "", false
		}
		return m.xfer.base.Scheme + "://" + m.xfer.base.Host + raw, true
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", false
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f {
			return "", false
		}
	}
	return u.String(), true
}

// openURL shows the full address and asks before it opens it in the
// system browser. The address goes to the opener as one argument, never
// through a shell.
func (m *model) openURL(raw string) tea.Cmd {
	u, ok := m.externalURL(raw)
	if !ok {
		m.setError("The app does not open this address.")
		return nil
	}
	mn := &menu{title: "Open in the browser?", items: []menuItem{
		{label: "Cancel", run: func(*model) tea.Cmd { return nil }},
		{label: "Open " + Line(clip(u, 1024)), run: func(m *model) tea.Cmd {
			if err := openBrowser(u); err != nil {
				m.setError("Could not start the browser.")
			} else {
				m.setInfo("Opened in the browser.")
			}
			return nil
		}},
	}}
	return func() tea.Msg { return openMenuMsg{mn} }
}
