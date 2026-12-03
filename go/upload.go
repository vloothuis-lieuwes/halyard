package halyard

import (
	"strings"
	"unicode/utf8"
)

// UploadCap is the caps name of a client that uploads files for file
// inputs (spec 6.5.2, 11.1).
const UploadCap = "upload@1"

// UploadHeader is the header an upload request carries, with the value
// "1" (spec 11.1). A browser sends it cross-origin only after a CORS
// preflight.
const UploadHeader = "Halyard-Upload"

// UploadPart is the multipart part that holds the file (spec 11.1).
const UploadPart = "file"

// Upload is the answer to an upload (spec 11.1).
type Upload struct {
	ID string `json:"id"`
}

// RelationPath returns the path a relation input with source fetches for
// the typed text (spec 6.5.2): source with the query q=text added as a
// query form adds it. It returns false when source is not a path a client
// may follow, holds #, or the result is longer than MaxPath; the client
// then treats the input as text.
func RelationPath(source, text string) (string, bool) {
	if !ValidPath(source) || strings.Contains(source, "#") || !utf8.ValidString(text) {
		return "", false
	}
	if text == "" {
		return source, len(source) <= MaxPath
	}
	if len(source)+len(text)+3 > MaxPath {
		return "", false
	}
	sep := "?"
	if strings.Contains(source, "?") {
		sep = "&"
	}
	out := source + sep + "q=" + Escape(text)
	return out, len(out) <= MaxPath
}
