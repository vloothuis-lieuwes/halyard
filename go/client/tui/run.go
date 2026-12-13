// Package tui is a terminal client for Halyard, built with Bubble Tea. See
// DESIGN.md.
package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"reflect"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/vloothuis-lieuwes/halyard/go/client"
)

// Config configures [Run].
type Config struct {
	// Server is the base URL of the Halyard HTTP binding.
	Server string
	// Token, when set, is sent as a bearer token. Read it from the
	// environment, never from a command-line flag.
	Token string
	// Renderers are the types the app draws. Nil draws the baseline only.
	Renderers *Renderers
	// Insecure allows plain http to a host that is not loopback.
	Insecure bool
	// HTTP is the HTTP client. Nil uses a client that refuses redirects to
	// another origin.
	HTTP *http.Client
	// Start, when set, is the page opened first instead of the shell's
	// home. It must pass the core path rules.
	Start string
	// Lang is the language of the app's own text until the shell's lang
	// replaces it, and is sent as Accept-Language (spec 10). Empty uses
	// LC_ALL, LC_MESSAGES or LANG. The starting time zone is TZ.
	Lang string
	// Flat separates the columns with a rule. By default each column is
	// drawn in a box with its title in the top edge.
	Flat bool
	// NoImages leaves images as their alt text and fetches none, for
	// example for a screen reader.
	NoImages bool
	// Options are passed to Bubble Tea, for example for tests. With
	// tea.WithOutput to another writer than stdout, images are drawn with
	// block characters only (DESIGN.md 4.1.3).
	Options []tea.ProgramOption
	// out is the terminal, for tests. Nil is stdout.
	out io.Writer
}

// Run runs the app until the user quits or ctx ends.
func Run(ctx context.Context, cfg Config) error {
	base, err := checkServer(cfg.Server, cfg.Insecure)
	if err != nil {
		return err
	}
	if cfg.Renderers == nil {
		cfg.Renderers = NewRenderers()
	}
	hc := cfg.HTTP
	if hc == nil {
		hc = HTTPClient()
	}
	c, err := client.New(base.String(), hc, cfg.Token)
	if err != nil {
		return err
	}
	c.SetCaps(cfg.Renderers.Caps())
	lang := cfg.Lang
	if lang == "" {
		lang = envLang(os.Getenv)
	}
	c.SetLang(lang)
	setLocale(lang, "")
	// Bubble Tea does not handle a hangup, which ends the app as a quit does.
	ctx, cancel := signal.NotifyContext(ctx, syscall.SIGHUP)
	defer cancel()
	m := &model{ctx: ctx, c: c, r: cfg.Renderers, xfer: &transfer{base: base, hc: hc, token: cfg.Token}, start: cfg.Start, lang: lang,
		reviewDir: os.Getenv(reviewEnv), flat: cfg.Flat}
	if !cfg.NoImages && os.Getenv(imagesEnv) != "none" {
		m.useImages()
	}
	if cfg.out == nil {
		cfg.out = os.Stdout
	}
	p := tea.NewProgram(m, append([]tea.ProgramOption{tea.WithContext(ctx), tea.WithOutput(cfg.out)}, cfg.Options...)...)
	m.send = p.Send
	m.kitty.never = !writesTo(p, cfg.out)
	defer m.r.images.freeAll(cfg.out)
	// Unsent submits are dropped on exit; one in flight still gets its answer.
	defer func() {
		if m.q != nil {
			m.q.Close()
		}
		// Files of external edits still open when the app ends.
		for _, d := range m.tempDirs {
			os.RemoveAll(d)
		}
	}()
	_, err = p.Run()
	if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
		return nil
	}
	return err
}

// writesTo reports whether p writes to w, and not to the writer of an option
// in Config.Options. Bubble Tea does not tell, so this looks at its field; if
// that changes, the answer is no.
func writesTo(p *tea.Program, w io.Writer) bool {
	f := reflect.ValueOf(p).Elem().FieldByName("output")
	if !f.IsValid() || f.Kind() != reflect.Interface {
		return false
	}
	have, want := f.Elem(), reflect.ValueOf(w)
	return have.Kind() == reflect.Pointer && want.Kind() == reflect.Pointer && have.Type() == want.Type() && have.Pointer() == want.Pointer()
}

// checkServer parses the server URL. Plain http is allowed only for a
// loopback host, unless insecure is set.
func checkServer(raw string, insecure bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("tui: bad server URL %q", raw)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !insecure && !isLoopback(u.Hostname()) {
			return nil, errors.New("tui: plain http is allowed for loopback hosts only; use https or -insecure")
		}
	default:
		return nil, fmt.Errorf("tui: server URL must be http or https, not %q", u.Scheme)
	}
	u.RawQuery, u.Fragment = "", ""
	return u, nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// HTTPClient returns the HTTP client [Run] uses by default. It refuses
// redirects to another origin, so the token never goes to another host.
// It has no overall timeout, as streams stay open; it bounds connecting
// and waiting for headers instead.
func HTTPClient() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.ResponseHeaderTimeout = 30 * time.Second
	return &http.Client{Transport: t, CheckRedirect: sameOriginRedirect}
}

// sameOriginRedirect refuses a redirect to another origin.
func sameOriginRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("tui: too many redirects")
	}
	if !sameOrigin(req.URL, via[0].URL) {
		return errors.New("tui: redirect to another origin refused")
	}
	return nil
}

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && a.Hostname() == b.Hostname() && port(a) == port(b)
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}
