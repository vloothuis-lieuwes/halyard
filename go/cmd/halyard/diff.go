package main

import (
	"fmt"
	"io"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

func runDiff(args []string, stdout, stderr io.Writer) int {
	if len(args) != 2 {
		fmt.Fprint(stderr, "usage: halyard diff RELEASED CURRENT\n")
		return 2
	}
	released, err := readManifest(args[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	current, err := readManifest(args[1])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	findings := manifest.Diff(released, current)
	for _, f := range findings {
		fmt.Fprintln(stdout, f)
	}
	if manifest.Breaking(findings) {
		return 1
	}
	return 0
}
