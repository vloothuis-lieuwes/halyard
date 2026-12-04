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
	"unicode/utf8"
)

// MaxSourceFile is the largest manifest file, or file of a source tree, in
// bytes.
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
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	var m Manifest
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
				HalyardManifest int    `json:"halyardManifest"`
				Vocabulary      string `json:"vocabulary"`
				Doc             string `json:"doc,omitempty"`
			}
			if err := readSource(fsys, name, &v); err != nil {
				return nil, err
			}
			m.HalyardManifest, m.Vocabulary, m.Doc = v.HalyardManifest, v.Vocabulary, v.Doc
			top = true
		case "structs":
			err = readKind(fsys, e, &m.Structs)
		case "blocks":
			err = readKind(fsys, e, &m.Blocks)
		case "markup":
			err = readKind(fsys, e, &m.Markup)
		case "links":
			err = readKind(fsys, e, &m.Links)
		case "lenses":
			err = readKind(fsys, e, &m.Lenses)
		case "decorations":
			err = readKind(fsys, e, &m.Decorations)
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
func readKind[V any](fsys fs.FS, dir fs.DirEntry, out *map[string]V) error {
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
		if err := readSource(fsys, p, &v); err != nil {
			return err
		}
		if *out == nil {
			*out = map[string]V{}
		}
		(*out)[key] = v
	}
	return nil
}

func readSource(fsys fs.FS, name string, v any) error {
	f, err := fsys.Open(name)
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSourceFile+1))
	if err != nil {
		return fmt.Errorf("manifest: %s: %w", name, err)
	}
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
