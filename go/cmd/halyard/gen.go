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
	exOut, exModule             string
	swiftOut, swiftName         string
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
	fs.StringVar(&f.exOut, "ex", "", "write Elixir code to `FILE`")
	fs.StringVar(&f.exModule, "ex-module", "", "Elixir root module `NAME`")
	fs.StringVar(&f.swiftOut, "swift", "", "write Swift code to `FILE`")
	fs.StringVar(&f.swiftName, "swift-name", "", "Swift type `NAME`; default: the vocabulary name")
	fs.BoolVar(&f.check, "check", false, "fail when a file differs from the generated code instead of writing it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 || (f.goOut == "" && f.tsOut == "" && f.exOut == "" && f.swiftOut == "") ||
		(f.goOut != "" && f.pkg == "") || (f.exOut != "" && f.exModule == "") {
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
	if f.exOut != "" {
		code, err := gen.Elixir(m, f.exModule)
		errs = append(errs, emit(f.exOut, code, err, f.check))
	}
	if f.swiftOut != "" {
		code, err := gen.Swift(m, f.swiftName)
		errs = append(errs, emit(f.swiftOut, code, err, f.check))
	}
	return errors.Join(errs...)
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
