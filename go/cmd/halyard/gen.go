package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/vloothuis-lieuwes/halyard/go/gen"
	"github.com/vloothuis-lieuwes/halyard/go/manifest"
)

type genFlags struct {
	goOut, pkg, tsOut, tsImport string
	litOut, litTypes, litImport string
	check                       bool
}

func runGen(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("gen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var f genFlags
	fs.StringVar(&f.goOut, "go", "", "write Go code to `FILE`")
	fs.StringVar(&f.pkg, "package", "", "Go package `NAME`")
	fs.StringVar(&f.tsOut, "ts", "", "write TypeScript code to `FILE`")
	fs.StringVar(&f.tsImport, "ts-import", "@sourcehaven/halyard", "module `PATH` of the halyard TypeScript runtime")
	fs.StringVar(&f.litOut, "lit", "", "write a web renderer scaffold to `FILE`; never overwrites")
	fs.StringVar(&f.litTypes, "lit-types", "", "module `PATH` of the code -ts wrote, as the scaffold imports it")
	fs.StringVar(&f.litImport, "lit-import", gen.LitImport, "module `PATH` of the halyard web client")
	fs.BoolVar(&f.check, "check", false, "fail when a file differs from the generated code instead of writing it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 || (f.goOut == "" && f.tsOut == "" && f.litOut == "") ||
		(f.goOut != "" && f.pkg == "") || (f.litOut != "" && f.litTypes == "") {
		fmt.Fprint(stderr, usage)
		return 2
	}
	if err := generate(fs.Arg(0), f); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func generate(path string, f genFlags) error {
	m, err := readManifest(path)
	if err != nil {
		return err
	}
	var errs []error
	if f.goOut != "" {
		code, err := gen.Go(m, f.pkg)
		errs = append(errs, emit(f.goOut, code, err, f.check))
	}
	if f.tsOut != "" {
		code, err := gen.TS(m, f.tsImport)
		errs = append(errs, emit(f.tsOut, code, err, f.check))
	}
	if f.litOut != "" && !f.check {
		code, err := gen.Lit(m, f.litTypes, f.litImport)
		errs = append(errs, scaffold(f.litOut, code, err))
	}
	return errors.Join(errs...)
}

// scaffold writes a file the developer edits afterwards. It refuses to
// overwrite one.
func scaffold(path string, code []byte, err error) error {
	if err != nil {
		return err
	}
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s exists: a scaffold is never overwritten", path)
		}
		return err
	}
	if _, err := fh.Write(code); err != nil {
		fh.Close()
		os.Remove(path)
		return err
	}
	return fh.Close()
}

func emit(path string, code []byte, err error, check bool) error {
	if err != nil {
		return err
	}
	if !check {
		return os.WriteFile(path, code, 0o644)
	}
	have, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(have, code) {
		return fmt.Errorf("%s is stale: run halyard gen", path)
	}
	return nil
}

func readManifest(path string) (*manifest.Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return manifest.Parse(data)
}
