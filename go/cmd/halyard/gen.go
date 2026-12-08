package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/gen"
)

type genFlags struct {
	goOut, pkg, tsOut, tsImport string
	swiftOut, swiftName         string
	tuiOut, tuiPkg, tuiTypes    string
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
	fs.StringVar(&f.swiftOut, "swift", "", "write Swift code to `FILE`")
	fs.StringVar(&f.swiftName, "swift-name", "", "Swift type `NAME`; default: the vocabulary name")
	fs.StringVar(&f.tuiOut, "tui", "", "write a terminal renderer scaffold to `FILE`; never overwrites")
	fs.StringVar(&f.tuiPkg, "tui-package", "main", "Go package `NAME` of the scaffold")
	fs.StringVar(&f.tuiTypes, "tui-types", "", "import `PATH` of the package -go wrote for the manifest")
	fs.StringVar(&f.litOut, "lit", "", "write a web renderer scaffold to `FILE`; never overwrites")
	fs.StringVar(&f.litTypes, "lit-types", "", "module `PATH` of the code -ts wrote, as the scaffold imports it")
	fs.StringVar(&f.litImport, "lit-import", gen.LitImport, "module `PATH` of the halyard web client")
	fs.BoolVar(&f.check, "check", false, "fail when a file differs from the generated code instead of writing it")
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 || (f.goOut == "" && f.tsOut == "" && f.swiftOut == "" && f.tuiOut == "" && f.litOut == "") ||
		(f.goOut != "" && f.pkg == "") || (f.tuiOut != "" && f.tuiTypes == "") || (f.litOut != "" && f.litTypes == "") {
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
	if f.swiftOut != "" {
		code, err := gen.Swift(m, f.swiftName)
		errs = append(errs, emit(f.swiftOut, code, err, f.check))
	}
	if f.tuiOut != "" && !f.check {
		code, err := gen.TUI(m, f.tuiPkg, f.tuiTypes)
		errs = append(errs, create(f.tuiOut, code, err))
	}
	if f.litOut != "" && !f.check {
		code, err := gen.Lit(m, f.litTypes, f.litImport)
		errs = append(errs, create(f.litOut, code, err))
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
	have, err := readLimited(path)
	if err != nil || !bytes.Equal(have, code) {
		return fmt.Errorf("%s is stale: run halyard gen", path)
	}
	return nil
}

// readManifest reads a manifest document or source tree.
func readManifest(path string) (*manifest.Manifest, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		// A root refuses paths that leave the tree, also through links
		// swapped in after ParseFS checked the entry.
		root, err := os.OpenRoot(path)
		if err != nil {
			return nil, err
		}
		defer root.Close()
		m, err := manifest.ParseFS(root.FS())
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		return m, nil
	}
	data, err := readLimited(path)
	if err != nil {
		return nil, err
	}
	m, err := manifest.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, nil
}

// readLimited reads a regular file of at most manifest.MaxSourceFile
// bytes. A FIFO or device, which could block or never end, is an error.
// Residual: a FIFO swapped in between the Stat and the Open blocks.
func readLimited(path string) ([]byte, error) {
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, manifest.MaxSourceFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > manifest.MaxSourceFile {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, manifest.MaxSourceFile)
	}
	return data, nil
}

// create writes a new file. The scaffold is the developer's code once
// written, so it never replaces one.
func create(path string, code []byte, err error) error {
	if err != nil {
		return err
	}
	fh, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("%s exists; the scaffold is yours to edit, so halyard gen leaves it", path)
		}
		return err
	}
	if _, err := fh.Write(code); err != nil {
		fh.Close()
		// A partial scaffold would block every later run.
		os.Remove(path)
		return err
	}
	return fh.Close()
}
