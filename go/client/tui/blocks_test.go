package tui

import (
	"testing"

	"github.com/vloothuis-lieuwes/halyard/go/client/tui/internal/picture"
)

func TestImageBlocks(t *testing.T) {
	const q, s, o = picture.Quadrants, picture.Sextants, picture.Octants
	for _, c := range []struct {
		term, program, version, tmux, set string
		want                              picture.Blocks
	}{
		{want: q},
		{term: "xterm-256color", want: q},
		{term: "xterm-ghostty", want: o},
		{term: "xterm-ghostty", program: "ghostty", version: "1.4.0", want: o},
		{term: "xterm-ghostty", program: "ghostty", version: "1.1.3", want: q},
		{term: "xterm-256color", program: "ghostty", version: "1.2.0", want: o},
		{term: "xterm-256color", program: "ghostty", want: q},
		{term: "xterm-kitty", program: "ghostty", version: "1.4.0", want: s},
		{term: "alacritty", program: "ghostty", version: "1.4.0", want: q},
		{term: "xterm-256color", program: "iTerm.app", version: "3.7.9", want: s},
		{term: "xterm-256color", program: "iTerm.app", version: "3.5.14", want: q},
		{term: "xterm-256color", program: "WezTerm", version: "20240203-110809-5046fc22", want: s},
		{term: "xterm-256color", program: "Apple_Terminal", version: "455", want: q},
		{term: "xterm-ghostty", tmux: "/tmp/tmux-501/default,1,0", want: q},
		{term: "tmux-256color", tmux: "/tmp/tmux-501/default,1,0", set: "octants", want: o},
		{term: "xterm-ghostty", set: "sextants", want: s},
		{term: "xterm-ghostty", set: "quadrants", want: q},
		{term: "xterm-ghostty", set: "\x1b[2J", want: o},
		{term: "xterm-ghostty", set: "auto", want: o},
		{term: "xterm-256color", set: "kitty", want: q},
	} {
		env := map[string]string{"TERM": c.term, "TERM_PROGRAM": c.program, "TERM_PROGRAM_VERSION": c.version, "TMUX": c.tmux, imagesEnv: c.set}
		if got := imageBlocks(func(k string) string { return env[k] }); got != c.want {
			t.Errorf("%v: got %v, want %v", c, got, c.want)
		}
	}
}
