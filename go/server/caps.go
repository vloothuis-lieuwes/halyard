package server

import (
	"container/list"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"sync"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// CapsMode says which caps lists a server stores (core spec 18.2.3).
type CapsMode int

// Caps modes. The protocol is the same in each.
const (
	// CapsOpen stores pinned profiles and an LRU of other lists. Every
	// client gets its own caps.
	CapsOpen CapsMode = iota
	// CapsMixed stores pinned profiles and a small LRU. When the LRU is
	// full, a new list gets the largest pinned profile that is a subset.
	CapsMixed
	// CapsClosed stores pinned profiles only. A list that is not pinned
	// gets the largest pinned profile that is a subset.
	CapsClosed
)

// Default LRU sizes of the caps store.
const (
	DefaultCapsCacheOpen  = 4096
	DefaultCapsCacheMixed = 256
)

// capsStore maps caps tokens to caps (core spec 18.2.2, 18.2.3).
type capsStore struct {
	mode    CapsMode
	size    int
	catalog *manifest.Catalog

	pinned   map[string]manifest.Caps
	profiles []manifest.Caps

	mu    sync.Mutex
	order *list.List // of string hashes, most recent first
	lru   map[string]*capsEntry
}

type capsEntry struct {
	caps manifest.Caps
	el   *list.Element
}

func newCapsStore(o Options) (*capsStore, error) {
	s := &capsStore{mode: o.CapsMode, size: o.CapsCache, catalog: o.Catalog,
		pinned: map[string]manifest.Caps{}, order: list.New(), lru: map[string]*capsEntry{}}
	if s.size == 0 {
		s.size = DefaultCapsCacheOpen
		if s.mode == CapsMixed {
			s.size = DefaultCapsCacheMixed
		}
	}
	empty := manifest.Caps{}
	s.pinned[empty.Hash()] = empty
	for _, names := range o.CapsProfiles {
		c, err := manifest.NewCaps(names...)
		if err != nil {
			return nil, err
		}
		h := c.Hash()
		if _, dup := s.pinned[h]; !dup {
			s.pinned[h] = s.known(c)
			s.profiles = append(s.profiles, c)
		}
	}
	return s, nil
}

// known returns the names of c that the catalog or the core defines, so a
// stored entry holds no names the server ignores anyway.
func (s *capsStore) known(c manifest.Caps) manifest.Caps {
	var keep []string
	for _, n := range c.Names() {
		if _, _, ok := s.catalog.Lookup(n); ok || manifest.IsShortName(n) {
			keep = append(keep, n)
		}
	}
	out, _ := manifest.NewCaps(keep...)
	return out
}

// lookup returns the caps a token stands for.
func (s *capsStore) lookup(token string) (manifest.Caps, bool) {
	if c, ok := s.pinned[token]; ok {
		return c, true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.lru[token]
	if !ok {
		return manifest.Caps{}, false
	}
	s.order.MoveToFront(e.el)
	return e.caps, true
}

// post returns the token for a posted list. The token stands for a subset
// of posted. A list is stored only under the hash computed here.
func (s *capsStore) post(posted manifest.Caps) string {
	h := posted.Hash()
	if _, ok := s.pinned[h]; ok {
		return h
	}
	if s.mode == CapsClosed {
		return manifest.SnapCaps(s.profiles, posted)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.lru[h]; ok {
		s.order.MoveToFront(e.el)
		return h
	}
	if len(s.lru) >= s.size {
		if s.mode == CapsMixed {
			return manifest.SnapCaps(s.profiles, posted)
		}
		oldest := s.order.Back()
		delete(s.lru, oldest.Value.(string))
		s.order.Remove(oldest)
	}
	s.lru[h] = &capsEntry{caps: s.known(posted), el: s.order.PushFront(h)}
	return h
}

// postCaps serves POST {base}/caps (core spec 18.2.2).
func (h *handler) postCaps(w http.ResponseWriter, r *http.Request) {
	bad := func() {
		writeJSON(w, http.StatusBadRequest, halyard.Problem{Code: halyard.CodeInvalid, Detail: "Malformed caps."})
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, halyard.Problem{Code: halyard.CodeInvalid, Detail: "Caps need application/json."})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, manifest.MaxCapsPostBytes+1))
	if err != nil || len(body) > manifest.MaxCapsPostBytes {
		bad()
		return
	}
	var req struct {
		Caps []string `json:"caps"`
	}
	if json.Unmarshal(body, &req) != nil || req.Caps == nil || len(req.Caps) > manifest.MaxCapsPostNames {
		bad()
		return
	}
	posted, err := manifest.NewCaps(req.Caps...)
	if err != nil {
		bad()
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"caps": h.capsStore.post(posted)})
}
