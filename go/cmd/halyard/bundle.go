package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

func runBundle(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("bundle", flag.ContinueOnError)
	fs.SetOutput(stderr)
	check := fs.Bool("check", false, "fail when OUT differs from the bundle instead of writing it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 2 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if err := bundle(fs.Arg(0), fs.Arg(1), *check); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// bundle writes the manifest at src as one document to out.
func bundle(src, out string, check bool) error {
	m, err := readManifest(src)
	if err != nil {
		return err
	}
	code, err := m.Bundle()
	if err != nil {
		return err
	}
	if len(code) > manifest.MaxSourceFile {
		// Indenting can make a bundle larger than its tree; no reader
		// would accept it.
		return fmt.Errorf("%s: the bundle is larger than %d bytes", src, manifest.MaxSourceFile)
	}
	if check {
		have, err := readLimited(out)
		if err != nil || !bytes.Equal(have, code) {
			return fmt.Errorf("%s is stale: run halyard bundle", out)
		}
		return nil
	}
	return replaceFile(out, code)
}

// replaceFile writes a temporary file next to path and renames it over
// path. A rename replaces a symbolic link at path instead of writing
// through it, and readers never see half a file.
func replaceFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".halyard-bundle-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
