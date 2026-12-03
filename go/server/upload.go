package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"sync"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// ErrTooLarge, returned by Uploader.Upload, answers 413: the file is over
// the application's own limit.
var ErrTooLarge = errors.New("halyard: upload too large")

// ErrUploadRefused, returned by Uploader.Upload, answers 400 with code
// invalid: the application does not take this file, for example its type.
var ErrUploadRefused = errors.New("halyard: upload refused")

// Uploader is an optional Provider extension that takes files for file
// inputs (spec 6.5.2, 11.1). With it, the handler serves POST /upload: it
// checks the Halyard-Upload header, the media type and Options.MaxUpload,
// then calls Upload with the part named "file".
type Uploader interface {
	// Upload stores one file for the user of the request in ctx and
	// returns its upload id. The id must be random with at least 128 bits
	// (NewUploadID), bound to the user, and expire when no submit has used
	// it within an hour (UploadTokens does all three). name and
	// contentType come from the client and are not to be trusted. size is
	// the file's size in bytes. Return ErrForbidden, ErrTooLarge or
	// ErrUploadRefused to refuse.
	Upload(ctx context.Context, name, contentType string, body io.Reader, size int64) (id string, err error)
}

type uploadHandler struct {
	up  Uploader
	max int64
	log *slog.Logger
}

const uploadMemory = 1 << 20

func (u *uploadHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bad := func(code int, c, detail string) {
		writeJSON(w, code, halyard.Problem{Code: c, Detail: detail})
	}
	if r.Header.Get(halyard.UploadHeader) != "1" {
		bad(http.StatusBadRequest, halyard.CodeInvalid, "Upload needs the Halyard-Upload header.")
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "multipart/form-data" {
		bad(http.StatusBadRequest, halyard.CodeInvalid, "Upload needs multipart/form-data.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, u.max+uploadMemory)
	if err := r.ParseMultipartForm(uploadMemory); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			bad(http.StatusRequestEntityTooLarge, halyard.CodeInvalid, "The file is too large.")
			return
		}
		bad(http.StatusBadRequest, halyard.CodeInvalid, "Malformed upload.")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	files := r.MultipartForm.File[halyard.UploadPart]
	if len(files) == 0 {
		bad(http.StatusBadRequest, halyard.CodeInvalid, "Upload needs a file part.")
		return
	}
	fh := files[0]
	if fh.Size > u.max {
		bad(http.StatusRequestEntityTooLarge, halyard.CodeInvalid, "The file is too large.")
		return
	}
	f, err := fh.Open()
	if err != nil {
		bad(http.StatusBadRequest, halyard.CodeInvalid, "Malformed upload.")
		return
	}
	defer f.Close()
	id, err := u.up.Upload(r.Context(), fh.Filename, fh.Header.Get("Content-Type"), f, fh.Size)
	switch {
	case errors.Is(err, ErrForbidden):
		bad(http.StatusForbidden, halyard.CodeForbidden, "You may not upload.")
	case errors.Is(err, ErrTooLarge):
		bad(http.StatusRequestEntityTooLarge, halyard.CodeInvalid, "The file is too large.")
	case errors.Is(err, ErrUploadRefused):
		bad(http.StatusBadRequest, halyard.CodeInvalid, "The file was refused.")
	case err != nil || id == "":
		u.log.Error("halyard upload", "err", err)
		bad(http.StatusInternalServerError, halyard.CodeUnavailable, "The server failed.")
	default:
		writeJSON(w, http.StatusOK, halyard.Upload{ID: id})
	}
}

// NewUploadID returns a random upload id with 128 bits from crypto/rand,
// base64url-encoded (spec 11.1).
func NewUploadID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// UploadTTL is how long an upload id lives without a submit using it
// (spec 11.1).
const UploadTTL = time.Hour

// UploadTokens maps upload ids to values the application keeps, such as
// the id of a stored attachment. Each id is random, bound to an owner and
// expires UploadTTL after Put unless Take used it. The zero value is ready
// to use. It is safe for concurrent use.
type UploadTokens[V any] struct {
	mu  sync.Mutex
	m   map[string]uploadToken[V]
	now func() time.Time
}

type uploadToken[V any] struct {
	owner   string
	value   V
	expires time.Time
}

func (t *UploadTokens[V]) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// Put stores value for owner and returns a new upload id. It also drops
// expired ids.
func (t *UploadTokens[V]) Put(owner string, value V) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.clock()
	if t.m == nil {
		t.m = map[string]uploadToken[V]{}
	}
	for id, e := range t.m {
		if !now.Before(e.expires) {
			delete(t.m, id)
		}
	}
	id := NewUploadID()
	t.m[id] = uploadToken[V]{owner: owner, value: value, expires: now.Add(UploadTTL)}
	return id
}

// Take returns the value of id and removes it, when id exists, has not
// expired and belongs to owner. Otherwise it returns false and keeps id,
// so another user cannot use up someone else's upload. Refuse all three
// cases with the same problem (spec 11.1).
func (t *UploadTokens[V]) Take(owner, id string) (V, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var zero V
	e, ok := t.m[id]
	if !ok || e.owner != owner {
		return zero, false
	}
	if !t.clock().Before(e.expires) {
		delete(t.m, id)
		return zero, false
	}
	delete(t.m, id)
	return e.value, true
}
