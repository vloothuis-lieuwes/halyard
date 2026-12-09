//go:build unix

package tui

import (
	"context"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO is neither listed nor opened: opening one blocks until it has a
// writer.
func TestFIFOIsNoFile(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skip(err)
	}
	if got := readFolder(1, dir); len(got.files)+len(got.dirs) != 0 {
		t.Fatalf("listed %v %v", got.dirs, got.files)
	}
	done := make(chan error, 1)
	go func() {
		_, err := (&transfer{}).upload(context.Background(), nil, fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if err != errNotFile {
			t.Fatalf("upload of a FIFO: %v", err)
		}
	case <-time.After(5 * time.Second):
		os.Remove(fifo)
		t.Fatal("upload of a FIFO hangs")
	}
}
