package server

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strings"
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

// ErrTooManyUploads answers 429 with code unavailable: the user, or all
// users together, hold too many upload ids that no submit has used yet
// (spec 11.1). UploadTokens returns it; Uploader.Upload and
// UploadAuthorizer.AuthorizeUpload may return it.
var ErrTooManyUploads = errors.New("halyard: too many pending uploads")

// Uploader is an optional Provider extension that takes files for file
// inputs (spec 6.5.2, 11.1). A Provider that implements it must also
// implement UploadAuthorizer; Handler returns an error otherwise. The
// handler serves POST /upload: it checks the Halyard-Upload header, the
// media type and the Content-Length, calls AuthorizeUpload, and only then
// reads the body. The body must hold exactly one part, the file part
// "file"; it is streamed to a temporary file, cut off at
// Options.MaxUpload, and passed to Upload.
type Uploader interface {
	// Upload stores one file for the user of the request in ctx and
	// returns its upload id. The id must be random with at least 128 bits
	// (NewUploadID), bound to the user, and expire when no submit has used
	// it within an hour (UploadTokens does all three). name and
	// contentType come from the client and are not to be trusted. size is
	// the file's size in bytes. Return ErrForbidden, ErrTooLarge,
	// ErrTooManyUploads or ErrUploadRefused to refuse. When it refuses
	// after it stored the file, it deletes the file.
	Upload(ctx context.Context, name, contentType string, body io.Reader, size int64) (id string, err error)
}

// UploadAuthorizer authorizes an upload before any of the request body is
// read, so a user who may not upload cannot make the server read, parse
// or store a body (spec 11.1, 15). Every Uploader must implement it. r is
// the request; do not read its body. Return nil to go on, ErrForbidden
// (403) or ErrTooManyUploads (429) to refuse, for example after
// UploadTokens.Room. Any other error answers 500 and is logged.
type UploadAuthorizer interface {
	AuthorizeUpload(ctx context.Context, r *http.Request) error
}

type uploadHandler struct {
	up   Uploader
	auth UploadAuthorizer
	max  int64
	log  *slog.Logger
}

// uploadMemory is the room for multipart framing and headers on top of
// the file size limit.
const uploadMemory = 1 << 20

// uploadHeaderOK reports whether the request carries exactly one
// Halyard-Upload header with the value 1 (spec 11.1).
func uploadHeaderOK(h http.Header) bool {
	v := h.Values(halyard.UploadHeader)
	return len(v) == 1 && v[0] == "1"
}

func (u *uploadHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bad := func(code int, c, detail string) {
		writeJSON(w, code, halyard.Problem{Code: c, Detail: detail})
	}
	refuse := func(err error) {
		switch {
		case errors.Is(err, ErrForbidden):
			bad(http.StatusForbidden, halyard.CodeForbidden, "You may not upload.")
		case errors.Is(err, ErrTooLarge):
			bad(http.StatusRequestEntityTooLarge, halyard.CodeInvalid, "The file is too large.")
		case errors.Is(err, ErrTooManyUploads):
			bad(http.StatusTooManyRequests, halyard.CodeUnavailable, "Too many uploads wait for a submit.")
		case errors.Is(err, ErrUploadRefused):
			bad(http.StatusBadRequest, halyard.CodeInvalid, "The file was refused.")
		default:
			u.log.Error("halyard upload", "err", err)
			bad(http.StatusInternalServerError, halyard.CodeUnavailable, "The server failed.")
		}
	}
	if !uploadHeaderOK(r.Header) {
		bad(http.StatusBadRequest, halyard.CodeInvalid, "Upload needs the Halyard-Upload header.")
		return
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "multipart/form-data" {
		bad(http.StatusBadRequest, halyard.CodeInvalid, "Upload needs multipart/form-data.")
		return
	}
	// A declared length over the limit is refused before any read. A
	// missing length (chunked) is capped by MaxBytesReader below.
	if r.ContentLength > u.max+uploadMemory {
		refuse(ErrTooLarge)
		return
	}
	if err := u.auth.AuthorizeUpload(r.Context(), r); err != nil {
		refuse(err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, u.max+uploadMemory)
	f, name, ctype, size, err := u.readFile(r)
	if f != nil {
		defer func() {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}()
	}
	if err != nil {
		var tooBig *http.MaxBytesError
		var bu badUpload
		var fsErr *fs.PathError
		switch {
		case errors.As(err, &tooBig) || errors.Is(err, ErrTooLarge):
			refuse(ErrTooLarge)
		case errors.As(err, &bu):
			u.refuseBad(w, string(bu))
		case errors.As(err, &fsErr):
			refuse(err)
		default:
			u.refuseBad(w, "Malformed upload.")
		}
		return
	}
	id, err := u.up.Upload(r.Context(), name, ctype, f, size)
	switch {
	case err != nil:
		refuse(err)
	case id == "":
		refuse(errors.New("empty upload id"))
	default:
		writeJSON(w, http.StatusOK, halyard.Upload{ID: id})
	}
}

type badUpload string

func (b badUpload) Error() string { return string(b) }

func (u *uploadHandler) refuseBad(w http.ResponseWriter, detail string) {
	writeJSON(w, http.StatusBadRequest, halyard.Problem{Code: halyard.CodeInvalid, Detail: detail})
}

// readFile streams the body: the first part must be the file part, and no
// part may follow it (spec 11.1). The file goes to a temporary file, cut
// off at u.max, which the caller closes and removes. Nothing else is
// buffered, so a body of many small parts costs one part's headers.
func (u *uploadHandler) readFile(r *http.Request) (f *os.File, name, ctype string, size int64, err error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, "", "", 0, badUpload("Malformed upload.")
	}
	part, err := mr.NextPart()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, "", "", 0, badUpload("Upload needs a file part.")
		}
		return nil, "", "", 0, err
	}
	if part.FormName() != halyard.UploadPart || part.FileName() == "" {
		return nil, "", "", 0, badUpload("Upload needs a file part.")
	}
	name, ctype = part.FileName(), part.Header.Get("Content-Type")
	f, err = os.CreateTemp("", "halyard-upload-*")
	if err != nil {
		return nil, "", "", 0, err
	}
	size, err = io.Copy(f, io.LimitReader(part, u.max+1))
	if err != nil {
		return f, "", "", 0, err
	}
	if size > u.max {
		return f, "", "", 0, ErrTooLarge
	}
	switch _, err = mr.NextPart(); {
	case errors.Is(err, io.EOF):
	case err == nil:
		return f, "", "", 0, badUpload("Upload takes one file part only.")
	default:
		return f, "", "", 0, err
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		return f, "", "", 0, err
	}
	return f, name, ctype, size, nil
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

// Default caps of UploadTokens.
const (
	DefaultUploadsPerOwner = 50
	DefaultUploadsTotal    = 10000
)

// UploadTokens maps upload ids to values the application keeps, such as
// the id of a stored attachment. Each id is random, bound to an owner and
// expires UploadTTL after Store unless Take used it. The zero value is
// ready to use. It is safe for concurrent use.
//
// The store is in memory. Ids do not survive a restart and are not shared
// between server instances: route a user's upload and submit to the same
// instance, or keep ids in a shared store with the same rules. Files whose
// ids were lost that way are not reported to OnExpire; the application
// deletes stored files older than UploadTTL that no submit claimed.
type UploadTokens[V any] struct {
	// PerOwner caps the pending ids of one owner. Zero:
	// DefaultUploadsPerOwner.
	PerOwner int
	// Total caps the pending ids of all owners. Zero: DefaultUploadsTotal.
	Total int
	// OnExpire, when set, is called once for each id that expires before a
	// submit took it, with the owner and value, so the application can
	// delete the stored file (spec 11.1). It runs in the goroutine of the
	// Store, Room, Take or Sweep call that noticed the expiry, without the
	// store's lock held.
	OnExpire func(owner string, value V)

	mu     sync.Mutex
	m      map[string]uploadToken[V]
	owners map[string]int
	// queue holds ids in order of expiry, from head on. Taken ids stay
	// in it until they would have expired, or until compaction.
	queue []queuedToken
	head  int
	now   func() time.Time
}

type uploadToken[V any] struct {
	owner   string
	value   V
	expires time.Time
}

type queuedToken struct {
	id      string
	expires time.Time
}

func (t *UploadTokens[V]) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

func (t *UploadTokens[V]) caps() (perOwner, total int) {
	perOwner, total = t.PerOwner, t.Total
	if perOwner <= 0 {
		perOwner = DefaultUploadsPerOwner
	}
	if total <= 0 {
		total = DefaultUploadsTotal
	}
	return perOwner, total
}

// sweep drops expired ids from the front of the queue and returns them.
// Each id enters and leaves the queue once, so the cost is amortized
// constant per Store. The caller holds mu.
func (t *UploadTokens[V]) sweep(now time.Time) []uploadToken[V] {
	var out []uploadToken[V]
	for t.head < len(t.queue) {
		q := t.queue[t.head]
		if now.Before(q.expires) {
			break
		}
		t.queue[t.head] = queuedToken{}
		t.head++
		if e, ok := t.m[q.id]; ok {
			t.drop(q.id, e.owner)
			out = append(out, e)
		}
	}
	live := len(t.queue) - t.head
	switch {
	case live == 0:
		t.queue, t.head = t.queue[:0], 0
	case live > 2*len(t.m)+64:
		// Mostly taken ids: keep the live ones, in order.
		q := make([]queuedToken, 0, 2*len(t.m)+1)
		for _, e := range t.queue[t.head:] {
			if _, ok := t.m[e.id]; ok {
				q = append(q, e)
			}
		}
		t.queue, t.head = q, 0
	case t.head > 64 && 2*t.head > len(t.queue):
		t.queue, t.head = append([]queuedToken(nil), t.queue[t.head:]...), 0
	}
	return out
}

func (t *UploadTokens[V]) drop(id, owner string) {
	delete(t.m, id)
	if t.owners[owner] <= 1 {
		delete(t.owners, owner)
	} else {
		t.owners[owner]--
	}
}

func (t *UploadTokens[V]) room(owner string) error {
	if owner == "" {
		return ErrForbidden
	}
	perOwner, total := t.caps()
	if len(t.m) >= total || t.owners[owner] >= perOwner {
		return ErrTooManyUploads
	}
	return nil
}

func (t *UploadTokens[V]) expire(gone []uploadToken[V]) {
	if t.OnExpire == nil {
		return
	}
	for _, e := range gone {
		t.OnExpire(e.owner, e.value)
	}
}

// Store keeps value for owner and returns a new upload id. It returns
// ErrForbidden for an empty owner, so an anonymous request cannot share
// ids with another one. It returns ErrTooManyUploads when owner already holds PerOwner pending ids, or all
// owners together hold Total. It also drops expired ids.
func (t *UploadTokens[V]) Store(owner string, value V) (string, error) {
	t.mu.Lock()
	now := t.clock()
	gone := t.sweep(now)
	err := t.room(owner)
	var id string
	if err == nil {
		if t.m == nil {
			t.m = map[string]uploadToken[V]{}
			t.owners = map[string]int{}
		}
		id = NewUploadID()
		exp := now.Add(UploadTTL)
		t.m[id] = uploadToken[V]{owner: owner, value: value, expires: exp}
		t.owners[owner]++
		t.queue = append(t.queue, queuedToken{id: id, expires: exp})
	}
	t.mu.Unlock()
	t.expire(gone)
	return id, err
}

// Put is Store without the error: it returns "" when Store refuses.
// Prefer Store.
func (t *UploadTokens[V]) Put(owner string, value V) string {
	id, _ := t.Store(owner, value)
	return id
}

// Room returns ErrForbidden for an empty owner, and ErrTooManyUploads
// when Store would refuse owner now. Call
// it from UploadAuthorizer.AuthorizeUpload to refuse before the body is
// read. Another request can still fill the room before Store.
func (t *UploadTokens[V]) Room(owner string) error {
	t.mu.Lock()
	gone := t.sweep(t.clock())
	err := t.room(owner)
	t.mu.Unlock()
	t.expire(gone)
	return err
}

// Sweep drops expired ids and calls OnExpire for each. Store, Room and
// Take sweep too; call Sweep (or Run) so that files are deleted on time
// when no uploads come in.
func (t *UploadTokens[V]) Sweep() {
	t.mu.Lock()
	gone := t.sweep(t.clock())
	t.mu.Unlock()
	t.expire(gone)
}

// Run calls Sweep every interval until ctx ends.
func (t *UploadTokens[V]) Run(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			t.Sweep()
		}
	}
}

// Take returns the value of id and removes it, when id exists, has not
// expired and belongs to owner, which is not empty. Otherwise it returns
// false and keeps id, so another user cannot use up someone else's
// upload. Refuse all these cases with the same problem (spec 11.1); Claim
// does that.
func (t *UploadTokens[V]) Take(owner, id string) (V, bool) {
	t.mu.Lock()
	gone := t.sweep(t.clock())
	e, ok := t.m[id]
	ok = ok && owner != "" && e.owner == owner
	if ok {
		t.drop(id, owner)
	}
	t.mu.Unlock()
	t.expire(gone)
	if !ok {
		var zero V
		return zero, false
	}
	return e.value, true
}

// Claim takes the upload id that s carries as the value of the file input
// named input, for owner. When the value is not a string, or Take refuses
// the id, it returns a problem of code invalid with path /values/<input>,
// the same for an unknown, expired and foreign id (spec 11.1).
func (t *UploadTokens[V]) Claim(owner string, s *halyard.Submit, input string) (V, *halyard.Problem) {
	id, _ := s.Values[input].(string)
	if id != "" {
		if v, ok := t.Take(owner, id); ok {
			return v, nil
		}
	}
	var zero V
	path := "/values/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(input)
	return zero, &halyard.Problem{Code: halyard.CodeInvalid, Path: path, Detail: "The upload is unknown or expired. Upload the file again."}
}
