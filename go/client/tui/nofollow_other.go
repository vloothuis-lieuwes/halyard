//go:build !unix

package tui

// noFollow is 0 where open has no such flag; the regular-file check on
// the opened file still applies.
const noFollow = 0
