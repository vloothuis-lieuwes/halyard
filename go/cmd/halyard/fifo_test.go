//go:build unix

package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// TestFIFORefused checks that a FIFO or device, as a manifest or as the file a check
// compares, is refused instead of blocking the read.
func TestFIFORefused(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "m.json")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	tree := writeTree(t)
	for _, args := range [][]string{
		{"diff", fifo, tree},
		{"bundle", "-check", tree, fifo},
		{"gen", "-check", "-ts", fifo, tree},
		{"diff", "/dev/zero", tree},
	} {
		var stdout, errOut bytes.Buffer
		if code := run(args, &stdout, &errOut); code == 0 || !strings.Contains(errOut.String(), "not a regular file") && !strings.Contains(errOut.String(), "stale") {
			t.Errorf("%v: %d %q", args, code, errOut.String())
		}
	}
}
