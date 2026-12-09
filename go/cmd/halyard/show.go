package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/outline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// runShow prints one page as an annotated outline. It reads FILE, or
// standard input when FILE is absent or "-".
func runShow(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ranges := fs.Bool("ranges", false, "add a gutter with block indexes and markup ranges")
	props := fs.Bool("props", false, "print props as compact JSON")
	if err := fs.Parse(args); err != nil || fs.NArg() > 1 {
		fmt.Fprint(stderr, "usage: halyard show [-ranges] [-props] [FILE]\n")
		return 2
	}
	in := stdin
	if name := fs.Arg(0); name != "" && name != "-" {
		f, err := os.Open(name)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		defer f.Close()
		in = f
	}
	var p halyard.Page
	if err := json.NewDecoder(in).Decode(&p); err != nil {
		fmt.Fprintln(stderr, "decode page:", err)
		return 2
	}
	text, err := outline.Annotated(&p, outline.Options{Ranges: *ranges, Props: *props})
	fmt.Fprint(stdout, text)
	var inv *page.InvalidPage
	if errors.As(err, &inv) {
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	return 0
}
