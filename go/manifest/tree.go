package manifest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxSourceFile is the largest manifest document in bytes. It also bounds
// the sum of the files of a source tree, so a tree holds no more than a
// document.
const MaxSourceFile = 1 << 20

// vocabularyFile is the file of a source tree that holds the top-level
// members.
const vocabularyFile = "vocabulary.json"

// ParseFS reads and validates the manifest source tree at the root of fsys
// (spec/manifest.md section 7). Each type is one file, such as
// blocks/entry@1.json. Unknown entries, symbolic links and other
// non-regular files are errors; entries whose name starts with a dot are
// skipped.
//
// fsys must not follow links out of the tree: on disk, pass the FS of an
// os.Root, not os.DirFS.
func ParseFS(fsys fs.FS) (*Manifest, error) {
	m, err := parseFS(fsys)
	if err != nil {
		return nil, escapeError(err)
	}
	return m, nil
}

func parseFS(fsys fs.FS) (*Manifest, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	var m Manifest
	budget := MaxSourceFile
	top := false
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		switch name {
		case vocabularyFile:
			if !e.Type().IsRegular() {
				return nil, fmt.Errorf("manifest: %s: not a regular file", name)
			}
			var v struct {
				HalyardManifest int      `json:"halyardManifest"`
				Vocabulary      string   `json:"vocabulary"`
				Requires        []string `json:"requires,omitempty"`
				Doc             string   `json:"doc,omitempty"`
			}
			if err := readSource(fsys, name, &v, &budget); err != nil {
				return nil, err
			}
			m.HalyardManifest, m.Vocabulary, m.Requires, m.Doc = v.HalyardManifest, v.Vocabulary, v.Requires, v.Doc
			top = true
		case "structs":
			err = readKind(fsys, e, &m.Structs, &budget)
		case "blocks":
			err = readKind(fsys, e, &m.Blocks, &budget)
		case "markup":
			err = readKind(fsys, e, &m.Markup, &budget)
		case "links":
			err = readKind(fsys, e, &m.Links, &budget)
		case "lenses":
			err = readKind(fsys, e, &m.Lenses, &budget)
		case "decorations":
			err = readKind(fsys, e, &m.Decorations, &budget)
		case "actions":
			err = readKind(fsys, e, &m.Actions, &budget)
		case "regions":
			err = readKind(fsys, e, &m.Regions, &budget)
		default:
			err = fmt.Errorf("manifest: %s: unknown entry", name)
		}
		if err != nil {
			return nil, err
		}
	}
	if !top {
		return nil, fmt.Errorf("manifest: %s is missing", vocabularyFile)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// readKind reads the directory of one kind: one file per map entry, named
// by its key.
func readKind[V any](fsys fs.FS, dir fs.DirEntry, out *map[string]V, budget *int) error {
	if dir.Type() != fs.ModeDir {
		return fmt.Errorf("manifest: %s: not a directory", dir.Name())
	}
	entries, err := fs.ReadDir(fsys, dir.Name())
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	for _, e := range entries {
		name := e.Name()
		p := path.Join(dir.Name(), name)
		if strings.HasPrefix(name, ".") {
			continue
		}
		key, ok := strings.CutSuffix(name, ".json")
		if !ok || key == "" || !e.Type().IsRegular() {
			return fmt.Errorf("manifest: %s: unknown entry", p)
		}
		var v V
		if err := readSource(fsys, p, &v, budget); err != nil {
			return err
		}
		if *out == nil {
			*out = map[string]V{}
		}
		(*out)[key] = v
	}
	return nil
}

// readSource decodes the file name into v. budget is the number of bytes
// the tree may still read.
func readSource(fsys fs.FS, name string, v any, budget *int) error {
	f, err := fsys.Open(name)
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, int64(*budget)+1))
	if err != nil {
		return fmt.Errorf("manifest: %s: %w", name, err)
	}
	if len(data) > *budget {
		return fmt.Errorf("manifest: %s: the tree is larger than %d bytes", name, MaxSourceFile)
	}
	*budget -= len(data)
	if err := decodeStrict(data, v); err != nil {
		return fmt.Errorf("manifest: %s: %w", name, err)
	}
	return nil
}

// decodeStrict decodes one JSON value into v. Unknown members, invalid
// UTF-8, content after the value, and input over MaxSourceFile are errors.
func decodeStrict(data []byte, v any) error {
	if len(data) > MaxSourceFile {
		return fmt.Errorf("larger than %d bytes", MaxSourceFile)
	}
	if !utf8.Valid(data) {
		return errors.New("invalid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("content after the JSON value")
	}
	return nil
}

// escapeError returns err with control and other non-printing characters
// of its text escaped, since file names and member names in it are
// untrusted and may reach a terminal.
func escapeError(err error) error {
	msg := err.Error()
	if safe := escapeControl(msg); safe != msg {
		return errors.New(safe)
	}
	return err
}

// escapeControl writes each rune of s that does not print, such as ESC,
// U+0085 or U+2028, as a \u escape. Newlines stay, because joined errors
// use them.
func escapeControl(s string) string {
	if !strings.ContainsFunc(s, needsEscape) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if needsEscape(r) {
			fmt.Fprintf(&b, "\\u%04x", r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func needsEscape(r rune) bool {
	return r != '\n' && r != ' ' && !unicode.IsPrint(r)
}

// Bundle returns the manifest as a document file: indented by two spaces,
// map keys sorted, HTML characters not escaped, with a final newline. The
// same manifest always gives the same bytes. JSON is the compact form.
func (m *Manifest) Bundle() ([]byte, error) {
	return marshal(m, "  ")
}

// marshal encodes v without escaping HTML characters, so type names such
// as list<field> stay readable. A non-empty indent indents the output and
// ends it with a newline.
func marshal(v any, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	if indent == "" {
		return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
	}
	return b.Bytes(), nil
}
