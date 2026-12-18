// Command halyard generates code from vocabulary manifests, bundles a
// manifest source tree into one document, checks that a new manifest
// version keeps its readers working, tests a live server against the HTTP
// binding, explores apps, replays traces and plays client scenarios.
//
//	halyard gen [-go FILE -package NAME] [-ts FILE -ts-import PATH] [-swift FILE -swift-name NAME] [-tui FILE -tui-types PATH [-tui-package NAME]] [-lit FILE -lit-types PATH] [-check] MANIFEST
//	halyard bundle [-check] MANIFEST OUT
//	halyard diff RELEASED CURRENT
//	halyard conform [-path PATH] [-fixture] [-token TOKEN] [-timeout D] [-budget D] [-load N] [-strict] BASE-URL
//	halyard explore [-steps N] [-seed N] [-actors N] [-write] [-trace FILE] BASE-URL
//	halyard replay [-write] TRACE BASE-URL
//	halyard scenarios [-addr ADDR] [-dir DIR] [-quiet D] [-step-timeout D]
package main

import (
	"fmt"
	"io"
	"os"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

const usage = `usage:
  halyard gen [-go FILE -package NAME] [-ts FILE -ts-import PATH] [-swift FILE -swift-name NAME] [-tui FILE -tui-types PATH [-tui-package NAME]] [-lit FILE -lit-types PATH] [-check] MANIFEST
  halyard bundle [-check] DIR OUT
  halyard diff RELEASED CURRENT
  halyard show [-ranges] [-props] [FILE]
  halyard conform [-path PATH] [-fixture] [-token TOKEN] [-timeout D] [-budget D] [-load N] [-strict] BASE-URL
  halyard explore [-steps N] [-seed N] [-actors N] [-write] [-trace FILE] BASE-URL
  halyard replay [-write] TRACE BASE-URL
  halyard scenarios [-addr ADDR] [-dir DIR] [-quiet D] [-step-timeout D]
`

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "explore", "replay":
		return runExplore(args[0], args[1:], stdout, stderr)
	case "gen":
		return runGen(args[1:], stderr)
	case "bundle":
		return runBundle(args[1:], stderr)
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "conform":
		return runConform(args[1:], stdout, stderr)
	case "scenarios":
		return runScenarios(args[1:], stdout, stderr)
	case "show":
		return runShow(args[1:], os.Stdin, stdout, stderr)
	}
	fmt.Fprint(stderr, usage)
	return 2
}
