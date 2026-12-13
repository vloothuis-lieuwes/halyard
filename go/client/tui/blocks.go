package tui

import (
	"strconv"
	"strings"

	"github.com/vloothuis-lieuwes/halyard/go/client/tui/internal/picture"
)

// imagesEnv picks how images are drawn: auto (the default), kitty, octants,
// sextants, quadrants or none. Another value counts as auto.
const imagesEnv = "HALYARD_IMAGES"

// imageBlocks is the finest kind of block characters that the terminal is
// known to draw itself, so no font needs them. A terminal it does not know
// gets quadrants.
func imageBlocks(getenv func(string) string) picture.Blocks {
	switch getenv(imagesEnv) {
	case "quadrants":
		return picture.Quadrants
	case "sextants":
		return picture.Sextants
	case "octants":
		return picture.Octants
	}
	// tmux and screen do not tell which terminal is around them.
	if getenv("TMUX") != "" || getenv("STY") != "" {
		return picture.Quadrants
	}
	program, version := getenv("TERM_PROGRAM"), getenv("TERM_PROGRAM_VERSION")
	// A terminal sets TERM itself, but may inherit TERM_PROGRAM from the
	// one it was started in.
	switch getenv("TERM") {
	case "xterm-ghostty":
		if program == "ghostty" && version != "" && !versionFrom(version, 1, 2) {
			return picture.Quadrants
		}
		return picture.Octants
	case "xterm-kitty":
		// Octants need a newer version, and kitty does not tell its version.
		return picture.Sextants
	case "xterm-256color":
		switch {
		case program == "ghostty" && versionFrom(version, 1, 2):
			return picture.Octants
		case program == "WezTerm", program == "iTerm.app" && versionFrom(version, 3, 6):
			return picture.Sextants
		}
	}
	return picture.Quadrants
}

// versionFrom reports whether version v, such as 1.2.3, is major.minor or
// later.
func versionFrom(v string, major, minor int) bool {
	a, rest, _ := strings.Cut(v, ".")
	b, _, _ := strings.Cut(rest, ".")
	x, errX := strconv.Atoi(a)
	y, errY := strconv.Atoi(b)
	return errX == nil && errY == nil && (x > major || x == major && y >= minor)
}
