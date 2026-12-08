package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

type weirdLabel struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// weirdLabels are the labels of /conform/weird, from spec/conform/weird.json
// (copied to schema/conform-weird.json; TestSchemaCopies keeps them equal).
var weirdLabels = func() []weirdLabel {
	b, err := schemaFS.ReadFile("schema/conform-weird.json")
	if err != nil {
		panic(err)
	}
	var doc struct {
		Labels []weirdLabel `json:"labels"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		panic(err)
	}
	return doc.Labels
}()

// growBase is the number of blocks of the grow page before its first build.
const growBase = 5000

func (r *conformer) runFixture() {
	r.check("fixture: paths reach the page decoded once", r.checkEcho)
	r.check("fixture: page requests do not change data", r.checkReadOnly)
	r.check("fixture: stale precondition refused with stale", r.checkStale)
	r.check("fixture: precondition on a field without a token refused with stale", r.checkGhostField)
	r.check("fixture: missing precondition stored or refused with invalid", r.checkNoPrecondition)
	for _, c := range unresolvable() {
		r.check("fixture: submit "+c.name+" refused", func() error { return r.checkUnresolvable(c) })
	}
	r.check("fixture: old position with the current token is stored", r.checkOldPosition)
	r.check("fixture: a stored submit wakes the stream", r.checkWake)
	r.check(fmt.Sprintf("fixture: a stored submit wakes %d streams", 16*max(1, r.load)), r.checkFanOut)
	r.check("fixture: parallel submits with one token store once", r.checkParallelBumps)
	r.check("fixture: no navigation members in outcomes without nav@1", func() error { return r.checkNavOutcome("") })
	r.check("fixture: navigation members in outcomes with nav@1", func() error { return r.checkNavOutcome(halyard.NavCap) })
	r.check("fixture: navigation fallback for actions without nav@1", func() error { return r.checkNavActions("") })
	r.check("fixture: navigation actions kept with nav@1", func() error { return r.checkNavActions(halyard.NavCap) })
	r.check("fixture: big page", r.checkBig)
	r.check("fixture: weird text survives page and stream", r.checkWeird)
	r.check("fixture: no edit frames without edit@1", func() error { return r.checkGrow("") })
	r.check("fixture: edit frames with edit@1 apply", func() error { return r.checkGrow(halyard.EditCap) })
	r.check("fixture: failing page answers 5xx with a problem", r.checkBrokenPage)
	r.check("fixture: failing stream does not hang", r.checkBrokenStream)
}

// --- paths (spec 11) ---

func (r *conformer) checkEcho() error {
	paths := []string{
		fixtureEcho + "/a?b=c&d=e#f",
		fixtureEcho + "/%41%2F%25",
		fixtureEcho + "/a b+c",
		fixtureEcho + "/ünï/日本/👩🏽‍💻",
		fixtureEcho + "/a/../b/./c",
		fixtureEcho + "//double//slash/",
		fixtureEcho + "/semi;colon,comma",
		fixtureEcho + "/caf\u00e9/cafe\u0301",
		fixtureEcho + "/%2E%2E/back\\slash/",
		fixtureEcho + "/plus+sign",
		fixtureEcho + "/" + strings.Repeat("\u00e9", (halyard.MaxPath-len(fixtureEcho)-1)/2),
	}
	for _, p := range paths {
		// url.Values sends a space as "+"; the spec says only
		// "percent-encoded", so send %20.
		for _, enc := range []string{strings.ReplaceAll(query(p, "", ""), "+", "%20")} {
			a, err := r.do("GET", "/page?"+enc, nil)
			if err != nil {
				return err
			}
			var pg halyard.Page
			if err := a.json(r.schemas, 200, "page", &pg); err != nil {
				return fmt.Errorf("%q: %v", p, err)
			}
			if pg.Path != p {
				return fmt.Errorf("sent path %q, the page has %q", p, pg.Path)
			}
		}
	}
	return nil
}

// --- counter: preconditions and wake-ups (spec 7.1, 11) ---

func (r *conformer) counter() (*halyard.Page, string, error) {
	p, err := r.getPage(r.counterPath(), "")
	if err != nil {
		return nil, "", err
	}
	for _, b := range p.Blocks {
		if b.ID == "n" && b.V["count"] != "" {
			return p, b.V["count"], nil
		}
	}
	return nil, "", errors.New("the counter page has no block n with a count token")
}

func (r *conformer) counterPath() string { return fixtureCounter + "/" + r.runID }

func (r *conformer) bump(position, token, caps string) (*halyard.Outcome, error) {
	return r.submit(halyard.Submit{Path: r.counterPath(), Position: position, Action: "bump",
		Subject: "n", Preconditions: map[string]string{"count": token}}, caps)
}

func (r *conformer) submit(sub halyard.Submit, caps string) (*halyard.Outcome, error) {
	b, _ := json.Marshal(sub)
	rel := "/submit"
	if caps != "" {
		rel += "?" + url.Values{"caps": {caps}}.Encode()
	}
	a, err := r.do("POST", rel, b)
	if err != nil {
		return nil, err
	}
	var o halyard.Outcome
	if err := a.json(r.schemas, 200, "outcome", &o); err != nil {
		return nil, err
	}
	return &o, r.typesOK(caps, o.Frame)
}

func (r *conformer) checkStale() error {
	p, token, err := r.counter()
	if err != nil {
		return err
	}
	o, err := r.bump(p.Position, token+"-stale", "")
	if err != nil {
		return err
	}
	if o.Outcome != halyard.Refused {
		return fmt.Errorf("outcome %q, want refused", o.Outcome)
	}
	for _, pr := range o.Refused {
		if pr.Code == halyard.CodeStale && pr.Path == "/fields/count" && pr.Subject == "n" {
			return nil
		}
	}
	return fmt.Errorf("refused %+v, want stale on /fields/count of n", o.Refused)
}

// applyTo applies f to p as a client would. A reload frame gives nil and no
// error. A patch or edit that does not apply is an error.
func applyTo(p *halyard.Page, f *halyard.Frame) (*halyard.Page, error) {
	if f.Reload {
		return nil, nil
	}
	next, err := frame.ApplyFrame(p, f)
	if err != nil {
		return nil, fmt.Errorf("frame on position %q does not apply: %v", p.Position, err)
	}
	if err := page.Validate(next); err != nil {
		return nil, fmt.Errorf("the page after the frame is invalid: %v", err)
	}
	return next, nil
}

func countOf(p *halyard.Page) int {
	for _, b := range p.Blocks {
		if b.ID == "n" {
			n, _ := strconv.Atoi(b.V["count"])
			return n
		}
	}
	return -1
}

func (r *conformer) checkReadOnly() error {
	_, a, err := r.counter()
	if err != nil {
		return err
	}
	s, err := r.openStream(r.counterPath(), "")
	if err != nil {
		return err
	}
	s.close()
	_, b, err := r.counter()
	if err != nil {
		return err
	}
	if a != b {
		return fmt.Errorf("the count went from %s to %s without a submit", a, b)
	}
	return nil
}

func (r *conformer) checkGhostField() error {
	p, token, err := r.counter()
	if err != nil {
		return err
	}
	o, err := r.submit(halyard.Submit{Path: r.counterPath(), Position: p.Position, Action: "bump", Subject: "n",
		Preconditions: map[string]string{"count": token, "ghost": "1"}}, "")
	if err != nil {
		return err
	}
	if o.Outcome != halyard.Refused || !slices.ContainsFunc(o.Refused, func(p halyard.Problem) bool { return p.Code == halyard.CodeStale }) {
		return fmt.Errorf("outcome %q %+v, want refused with stale: a field without a token has changed", o.Outcome, o.Refused)
	}
	return nil
}

func (r *conformer) checkNoPrecondition() error {
	p, _, err := r.counter()
	if err != nil {
		return err
	}
	o, err := r.submit(halyard.Submit{Path: r.counterPath(), Position: p.Position, Action: "bump", Subject: "n"}, "")
	if err != nil {
		return err
	}
	if o.Outcome == halyard.Stored {
		return nil
	}
	for _, pr := range o.Refused {
		if pr.Code == halyard.CodeInvalid && pr.Path == "/fields/count" {
			return nil
		}
	}
	return fmt.Errorf("refused %+v, want stored or invalid on /fields/count (spec 7.1 rule 5)", o.Refused)
}

type unresolvableCase struct {
	name          string
	path, subject string
}

// unresolvable are bumps that do not resolve against the page (spec 7.1
// rule 2). An empty path is the counter.
func unresolvable() []unresolvableCase {
	return []unresolvableCase{
		{"without a subject", "", ""},
		{"on a subject not on the page", "", "ghost"},
		{"on a block whose class lacks the action", "", "locked"},
		{"to another page", fixtureLive, "n"},
	}
}

func (r *conformer) checkUnresolvable(c unresolvableCase) error {
	p, token, err := r.counter()
	if err != nil {
		return err
	}
	path := c.path
	if path == "" {
		path = r.counterPath()
	}
	o, err := r.submit(halyard.Submit{Path: path, Position: p.Position, Action: "bump", Subject: c.subject,
		Preconditions: map[string]string{"count": token}}, "")
	if err != nil {
		return err
	}
	if o.Outcome != halyard.Refused {
		return fmt.Errorf("outcome %q, want refused", o.Outcome)
	}
	_, after, err := r.counter()
	if err != nil {
		return err
	}
	if after != token {
		return fmt.Errorf("refused, but the count changed from %s to %s", token, after)
	}
	return nil
}

func (r *conformer) checkOldPosition() error {
	p, token, err := r.counter()
	if err != nil {
		return err
	}
	o, err := r.bump("halyard-conform-old-position", token, "")
	if err != nil {
		return err
	}
	if o.Outcome != halyard.Stored {
		return fmt.Errorf("outcome %q (%+v), want stored: position is not a lock", o.Outcome, o.Refused)
	}
	if o.Frame == nil {
		return nil
	}
	next, err := applyTo(p, o.Frame)
	if err != nil || next == nil {
		return err
	}
	if countOf(next) <= countOf(p) {
		return fmt.Errorf("the outcome frame shows count %d, before it was %d", countOf(next), countOf(p))
	}
	return nil
}

// firstPage opens a stream and reads its first frame, which must be a page.
func (r *conformer) firstPage(path, caps string) (*stream, *halyard.Page, error) {
	s, err := r.openStreamRel("/stream?"+query(path, "", caps), nil)
	if err != nil {
		return nil, nil, err
	}
	if err := s.frames(); err != nil {
		s.close()
		return nil, nil, err
	}
	f, err := s.frame()
	if err == nil && f.Page == nil {
		err = errors.New("first frame is not a page frame")
	}
	if err != nil {
		s.close()
		return nil, nil, err
	}
	return s, f.Page, nil
}

// woken reads the frame after a bump and checks it against the page the
// stream held.
func woken(s *stream, held *halyard.Page) error {
	f, err := s.frame()
	if err != nil {
		return fmt.Errorf("no frame after the submit: %v", err)
	}
	if f.Position == held.Position {
		return fmt.Errorf("frame with the held position %q", f.Position)
	}
	if (f.Patch != nil || f.Edit != nil) && f.Base != held.Position {
		return fmt.Errorf("base %q, the stream sent %q", f.Base, held.Position)
	}
	next, err := applyTo(held, f)
	if err != nil || next == nil {
		return err
	}
	if countOf(next) <= countOf(held) {
		return fmt.Errorf("count %d after the submit, %d before", countOf(next), countOf(held))
	}
	return nil
}

func (r *conformer) checkWake() error {
	s, held, err := r.firstPage(r.counterPath(), "")
	if err != nil {
		return err
	}
	defer s.close()
	o, err := r.bump(held.Position, strconv.Itoa(countOf(held)), "")
	if err != nil {
		return err
	}
	if o.Outcome != halyard.Stored {
		return fmt.Errorf("outcome %q (%+v), want stored", o.Outcome, o.Refused)
	}
	return woken(s, held)
}

func (r *conformer) checkFanOut() error {
	n := 16 * max(1, r.load)
	streams := make([]*stream, n)
	held := make([]*halyard.Page, n)
	defer func() {
		for _, s := range streams {
			if s != nil {
				s.close()
			}
		}
	}()
	if _, err := parallel(n, func(i int) error {
		var err error
		streams[i], held[i], err = r.firstPage(r.counterPath(), "")
		return err
	}); err != nil {
		return err
	}
	// Every stream must hold the same count before the bump.
	_, token, err := r.counter()
	if err != nil {
		return err
	}
	o, err := r.bump("", token, "")
	if err != nil {
		return err
	}
	if o.Outcome != halyard.Stored {
		return fmt.Errorf("outcome %q (%+v), want stored", o.Outcome, o.Refused)
	}
	ds, err := parallel(n, func(i int) error { return woken(streams[i], held[i]) })
	if err != nil {
		return err
	}
	return r.latency("wake-up", ds)
}

func (r *conformer) checkParallelBumps() error {
	p, token, err := r.counter()
	if err != nil {
		return err
	}
	var mu sync.Mutex
	stored := 0
	if _, err := parallel(20, func(int) error {
		o, err := r.bump(p.Position, token, "")
		if err != nil {
			return err
		}
		switch {
		case o.Outcome == halyard.Stored:
			mu.Lock()
			stored++
			mu.Unlock()
		case len(o.Refused) == 0 || o.Refused[0].Code != halyard.CodeStale:
			return fmt.Errorf("refused %+v, want stale", o.Refused)
		}
		return nil
	}); err != nil {
		return err
	}
	switch {
	case stored == 0:
		return errors.New("no submit was stored")
	case stored > 1:
		return warnf("%d of 20 submits with the same token were stored; compare and write in one atomic step", stored)
	}
	return nil
}

// --- navigation fallback (spec 10.1, 14) ---

func (r *conformer) checkNavOutcome(caps string) error {
	b, _ := json.Marshal(halyard.Submit{Path: fixtureNav, Position: "1", Action: "finish"})
	rel := "/submit"
	if caps != "" {
		rel += "?" + url.Values{"caps": {caps}}.Encode()
	}
	a, err := r.do("POST", rel, b)
	if err != nil {
		return err
	}
	var o map[string]any
	if err := a.json(r.schemas, 200, "outcome", &o); err != nil {
		return err
	}
	if o["outcome"] != halyard.Stored {
		return fmt.Errorf("outcome %v, want stored", o["outcome"])
	}
	set := func(k string) bool {
		v, ok := o[k]
		return ok && v != nil && v != false && v != ""
	}
	if caps == "" {
		for _, k := range []string{"intent", "dismiss", "until"} {
			if set(k) {
				return fmt.Errorf("%q sent to a client without nav@1", k)
			}
		}
		return nil
	}
	if o["intent"] != halyard.IntentTask || o["dismiss"] != true || o["to"] != fixtureLive {
		return fmt.Errorf("outcome %v, want to %s, intent task and dismiss", o, fixtureLive)
	}
	return nil
}

// checkNavActions checks the nav page's actions on the page and on the
// stream's first frame. Action close dismisses with no to and no until;
// action back dismisses until the live page.
func (r *conformer) checkNavActions(caps string) error {
	p, err := r.getPage(fixtureNav, caps)
	if err != nil {
		return err
	}
	if err := navActions(p, caps); err != nil {
		return err
	}
	s, sp, err := r.firstPage(fixtureNav, caps)
	if err != nil {
		return fmt.Errorf("stream: %v", err)
	}
	s.close()
	if err := navActions(sp, caps); err != nil {
		return fmt.Errorf("stream: %v", err)
	}
	return nil
}

func navActions(p *halyard.Page, caps string) error {
	byID := map[string]halyard.Action{}
	for _, a := range p.Actions {
		byID[a.ID] = a
	}
	closeA, hasClose := byID["close"]
	back, hasBack := byID["back"]
	if caps == "" {
		for _, a := range p.Actions {
			if a.Kind == halyard.KindDismiss || a.Intent != "" || a.Until != "" {
				return fmt.Errorf("action %q has navigation members without nav@1", a.ID)
			}
		}
		switch {
		case hasClose:
			return errors.New("action close, a dismiss with nowhere to go, is sent without nav@1")
		case !hasBack || back.Kind != halyard.KindOpen || back.To != fixtureLive:
			return fmt.Errorf("action back %+v, want to %s without nav@1", back, fixtureLive)
		}
		return nil
	}
	switch {
	case !hasClose || closeA.Kind != halyard.KindDismiss:
		return fmt.Errorf("action close %+v, want dismiss with nav@1", closeA)
	case !hasBack || back.Kind != halyard.KindDismiss || back.Until != fixtureLive:
		return fmt.Errorf("action back %+v, want dismiss until %s with nav@1", back, fixtureLive)
	}
	return nil
}

// --- large and odd content ---

func (r *conformer) checkBig() error {
	// Time the request alone: the runner's schema check is slow.
	t := time.Now()
	if _, err := r.do("GET", "/page?"+query(fixtureBig, "", ""), nil); err != nil {
		return err
	}
	d := time.Since(t)
	p, err := r.getPage(fixtureBig, "")
	if err != nil {
		return err
	}
	if len(p.Blocks) != 10000 || len(p.Markup) != 100 {
		return fmt.Errorf("%d blocks and %d markup, want 10000 and 100", len(p.Blocks), len(p.Markup))
	}
	if err := page.Validate(p); err != nil {
		return err
	}
	if err := r.sameOnStream(fixtureBig, p); err != nil {
		return err
	}
	if d > r.budget {
		return warnf("the page took %v, over the budget of %v", d.Round(time.Millisecond), r.budget)
	}
	return nil
}

// sameOnStream checks that the stream's first frame holds the page p.
func (r *conformer) sameOnStream(path string, p *halyard.Page) error {
	s, sp, err := r.firstPage(path, "")
	if err != nil {
		return fmt.Errorf("stream: %v", err)
	}
	s.close()
	a, _ := json.Marshal(p)
	b, _ := json.Marshal(sp)
	if !sameJSON(a, b) {
		return errors.New("the stream's page differs from the fetched page")
	}
	return nil
}

func (r *conformer) checkWeird() error {
	a, err := r.do("GET", "/page?"+query(fixtureWeird, "", ""), nil)
	if err != nil {
		return err
	}
	if !utf8.Valid(a.body) {
		return errors.New("the page is not valid UTF-8")
	}
	var p halyard.Page
	if err := a.json(r.schemas, 200, "page", &p); err != nil {
		return err
	}
	got := map[string]halyard.Block{}
	for _, b := range p.Blocks {
		got[b.ID] = b
	}
	for _, w := range weirdLabels {
		b, ok := got[w.ID]
		switch {
		case !ok:
			return fmt.Errorf("no block %q", w.ID)
		case b.Label != w.Label:
			return fmt.Errorf("block %q: label %q, want %q", w.ID, b.Label, w.Label)
		case b.Props["text"] != w.Label:
			return fmt.Errorf("block %q: text %q, want %q", w.ID, b.Props["text"], w.Label)
		}
	}
	return r.sameOnStream(fixtureWeird, &p)
}

// checkGrow: every build of the grow page adds a block, and its position
// is its block count. The stream's recheck after subscribing sends a
// structural change.
func (r *conformer) checkGrow(caps string) error {
	s, first, err := r.firstPage(fixtureGrow+"/"+caps+r.runID, caps)
	if err != nil {
		return err
	}
	defer s.close()
	f, err := s.frame()
	if err != nil {
		return fmt.Errorf("second frame: %v", err)
	}
	if f.Edit != nil && caps == "" {
		return errors.New("edit frame sent without edit@1")
	}
	if f.Patch != nil {
		return errors.New("patch frame for a structural change")
	}
	next, err := applyTo(first, f)
	if err != nil || next == nil {
		return err
	}
	if n, _ := strconv.Atoi(next.Position); len(next.Blocks) != growBase+n {
		return fmt.Errorf("after the frame: %d blocks at position %q, want %d", len(next.Blocks), next.Position, growBase+n)
	}
	if caps != "" && f.Edit == nil {
		return warnf("a %s frame for one inserted block; edit@1 clients get no benefit", frameKind(f))
	}
	return nil
}

func frameKind(f *halyard.Frame) string {
	switch {
	case f.Page != nil:
		return "page"
	case f.Patch != nil:
		return "patch"
	case f.Edit != nil:
		return "edit"
	case f.Reload:
		return "reload"
	}
	return "gone"
}

func (r *conformer) checkBrokenPage() error {
	a, err := r.do("GET", "/page?"+query(fixtureBroken, "", ""), nil)
	if err != nil {
		return err
	}
	if a.status < 500 {
		return fmt.Errorf("status %d, want 5xx", a.status)
	}
	if err := a.json(r.schemas, a.status, "problem", nil); err != nil {
		return warnf("the 5xx answer is not a Problem: %v", err)
	}
	return nil
}

func (r *conformer) checkBrokenStream() error {
	s, err := r.openStream(fixtureBroken, "")
	if err != nil {
		return err
	}
	defer s.close()
	if s.res.StatusCode != http.StatusOK {
		return nil
	}
	f, err := s.frame()
	if err != nil {
		return err
	}
	if !f.Reload {
		return fmt.Errorf("frame %+v, want a reload frame or a non-200 answer", f)
	}
	return s.end()
}
