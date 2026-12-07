//go:build unix

package tui

import "syscall"

// noFollow makes open refuse a symlink and not wait on a pipe.
const noFollow = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
