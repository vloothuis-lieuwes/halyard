//go:build unix

package tui

import (
	"os"
	"syscall"
	"testing"
)

// A hangup ends the app as a quit does: no image stays behind.
func TestKittyHangup(t *testing.T) {
	f, _, _ := runOn(t, 90, 30, nil, entry("e0", "Entry 0"))
	f.until("an image", func() bool { return f.sent > 0 })
	if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	f.until("the end", func() bool { return !f.alt && len(f.images)+len(f.main) == 0 })
}
