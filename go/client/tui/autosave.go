package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// saveState is what an input of an autosave form shows (spec 6.5.4).
type saveState int

const (
	saveNone saveState = iota
	saveSaving
	saveFailed
)

// slowSave is how long a change waits before its input says that it is
// being saved (spec 6.5.4).
var slowSave = 2 * time.Second

// slowSaveMsg makes pv draw again once a change has waited slowSave.
type slowSaveMsg struct{ pv *pageView }

// typedState is what the user entered in an input, to put it back.
type typedState struct {
	text, area     string
	choice         int
	order          []int
	multi          map[int]bool
	on             bool
	relID, relText string
}

func (fd *field) typedState() typedState {
	return typedState{text: fd.text.Value(), area: fd.area.Value(), choice: fd.choice, order: fd.order,
		multi: clone(fd.multi), on: fd.on, relID: fd.relID, relText: fd.relLabel}
}

func (fd *field) setTyped(s typedState) {
	switch fd.in.Type {
	case "longtext":
		fd.area.SetValue(s.area)
	case "choice":
		fd.choice, fd.order = s.choice, s.order
	case "multichoice":
		fd.multi = clone(s.multi)
	case "boolean":
		fd.on = s.on
	case "relation":
		fd.relID, fd.relLabel = s.relID, s.relText
		fd.rel, fd.relQuery = nil, ""
		fd.relSeq++
		fd.text.SetValue("")
	default:
		fd.text.SetValue(s.text)
	}
}

func clone(m map[int]bool) map[int]bool {
	out := make(map[int]bool, len(m))
	for k, v := range m {
		if v {
			out[k] = true
		}
	}
	return out
}

// typedKey tells whether the user changed an input's value between two
// moments. The search text of a relation is not its value.
func (fd *field) typedKey() string {
	switch fd.in.Type {
	case "longtext":
		return fd.area.Value()
	case "choice":
		return fmt.Sprint(fd.choice, fd.order)
	case "multichoice":
		var on []int
		for k, v := range fd.multi {
			if v {
				on = append(on, k)
			}
		}
		slices.Sort(on)
		return fmt.Sprint(on)
	case "boolean":
		return fmt.Sprint(fd.on)
	case "relation":
		return fd.relID
	}
	return fd.text.Value()
}

// rebase makes fd show input in as the page now has it, and drops what the
// user entered. Its save state, problem and pending changes stay.
func (fd *field) rebase(in input, width int, r *Renderers) {
	nf := newField(in, width).setApp(r)
	nf.err, nf.save, nf.pending, nf.waiting, nf.sentVal, nf.sent = fd.err, fd.save, fd.pending, fd.waiting, fd.sentVal, fd.sent
	nf.cur = min(fd.cur, max(0, len(nf.rows())-1))
	if fd.text.Focused() {
		nf.text.Focus()
	}
	if fd.area.Focused() {
		nf.area.Focus()
	}
	*fd = *nf
}

// autosave returns the resolver of the confirmed page and the autosave
// action of form fid on it (spec 6.5.4), or a nil action.
func (pv *pageView) autosave(fid string) (*action.Resolver, *halyard.Action) {
	r := pv.raw
	if c := pv.snap.Confirmed; c != nil {
		if cr, err := action.NewResolver(c); err == nil {
			r = cr
		}
	}
	if r == nil {
		return nil, nil
	}
	return r, r.AutosaveAction(fid)
}

// isAutosave reports whether form fid has an autosave action.
func (pv *pageView) isAutosave(fid string) bool {
	return fid != "" && pv.raw != nil && pv.raw.AutosaveAction(fid) != nil
}

// change returns the values a keep of fd sends, or the problem that stops
// it, or ErrUnchanged.
func (pv *pageView) change(fid string, fd *field) (a *halyard.Action, values map[string]any, problem string, err error) {
	r, a := pv.autosave(fid)
	if a == nil || fd.in.Readonly {
		return nil, nil, "", action.ErrNotOffered
	}
	v, problem := fd.value(true)
	if problem != "" {
		return a, nil, problem, nil
	}
	if v == nil {
		v = emptyQueryValue(fd.in.Type)
	}
	var eff any
	if fd.pending > 0 {
		eff = fd.sentVal
	}
	values, _, err = r.ChangeSubmit(a, fid, fd.in.Name, v, eff)
	if errors.Is(err, action.ErrRequired) {
		return a, nil, T("Required."), nil
	}
	return a, values, "", err
}

// hasDraft reports whether fd holds a value that differs from its
// effective value: its last pending change, else the confirmed page.
func (pv *pageView) hasDraft(fid string, fd *field) bool {
	if fd.pending == 0 && !fd.dirty() && !fd.unsent {
		return false
	}
	_, _, problem, err := pv.change(fid, fd)
	return problem != "" || err == nil
}

// unsaved reports whether fd has a draft that was not kept or not sent,
// which leaving the page would lose (spec 6.5.4).
func (pv *pageView) unsaved(fid string, fd *field) bool {
	return (fd.edited || fd.unsent) && pv.hasDraft(fid, fd)
}

// hasUnsaved reports whether any input of an autosave form of pv has an
// unsaved draft.
func (pv *pageView) hasUnsaved() bool {
	if pv == nil || pv.raw == nil {
		return false
	}
	for id, fd := range pv.fields {
		if fid := pv.inputForm[id]; pv.isAutosave(fid) && pv.unsaved(fid, fd) {
			return true
		}
	}
	return false
}

// edited records that the user changed fd: the draft starts, and its read
// point is taken then (spec 6.5.4, 7.3 rule 11).
func (pv *pageView) edited(fd *field) {
	if !fd.edited && fd.read == nil {
		fd.read = pv.sess.Read()
	}
	fd.edited = true
	pv.drawn = map[drawKey][]string{}
}

// keep keeps input fd of autosave form fid (spec 6.5.4): it sends a change
// when the input was edited since its last keep and differs from its
// effective value.
func (m *model) keep(pv *pageView, fid string, fd *field) tea.Cmd {
	if !fd.edited {
		return nil
	}
	fd.edited = false
	pv.drawn = map[drawKey][]string{}
	a, values, problem, err := pv.change(fid, fd)
	switch {
	case problem != "":
		// Not sent: the draft stays with the problem.
		fd.err, fd.unsent = problem, true
		return nil
	case errors.Is(err, action.ErrUnchanged):
		fd.err, fd.unsent = "", false
		if fd.pending == 0 {
			fd.read = nil
			if fd.save == saveFailed {
				// The page has the value of a change that failed, or whose
				// answer was lost.
				m.showPage(pv, fd)
			}
		}
		return nil
	case err != nil:
		return nil
	}
	fd.err, fd.unsent = "", false
	slow := tea.Cmd(nil)
	if fd.pending == 0 {
		fd.waiting = time.Now()
		slow = tea.Tick(slowSave, func(time.Time) tea.Msg { return slowSaveMsg{pv} })
	}
	fd.pending++
	fd.sentVal, fd.sent = values[fd.in.Name], fd.typedState()
	fd.save = saveSaving
	raw := rawAction(pv, a)
	perf := session.Performance{Subject: fid, Values: values, Read: fd.read, Stack: m.stackOf(pv)}
	sent := fd.sentVal
	return tea.Batch(func() tea.Msg {
		out, err := pv.sess.Submit(m.ctx, raw, perf)
		return submittedMsg{pv: pv, action: raw, out: out, err: err, form: fid, field: fd, sent: sent}
	}, slow)
}

// dropDraft puts back fd's effective value: its last pending change, else
// the page's value. A change already kept is never cancelled.
func (m *model) dropDraft(pv *pageView, fd *field) {
	fd.edited, fd.unsent, fd.err = false, false, ""
	pv.drawn = map[drawKey][]string{}
	if fd.pending > 0 {
		fd.setTyped(fd.sent)
		return
	}
	fd.read = nil
	m.showPage(pv, fd)
}

// showPage makes fd show the page's value, with no change that failed.
func (m *model) showPage(pv *pageView, fd *field) {
	fd.save = saveNone
	if in, ok := pv.pageInput(fd); ok {
		fd.rebase(in, m.width, m.r)
	}
}

// autosaved handles the outcome of a change of an autosave action (spec
// 6.5.4). Navigation in the outcome is ignored, except needs_input.
func (m *model) autosaved(msg submittedMsg, rg *region) tea.Cmd {
	pv, fd := msg.pv, msg.field
	fd.pending = max(0, fd.pending-1)
	pv.drawn = map[drawKey][]string{}
	switch {
	case msg.err != nil:
		fd.save = saveFailed
		if _, ok := errors.AsType[*session.Dropped](msg.err); ok {
			// Not sent: the draft stays and shows as not saved.
			fd.unsent = true
		}
		if t := errText(msg.err); t != "" {
			m.setError(t)
		}
		return nil
	case msg.out == nil:
		fd.save = saveNone
		return nil
	case msg.out.Outcome == halyard.Stored:
		if fd.pending == 0 {
			fd.save = saveNone
		}
		v, problem := fd.value(true)
		if v == nil {
			v = emptyQueryValue(fd.in.Type)
		}
		if fd.pending == 0 && !fd.edited && problem == "" && sameValue(fd.in.Type, v, msg.sent) {
			fd.err, fd.unsent, fd.read = "", false, nil
			if in, ok := pv.pageInput(fd); ok {
				fd.rebase(in, m.width, m.r)
			}
		}
		// No stream shows the write on a static region page (spec 10.2.5).
		for _, r := range m.regions {
			m.reloadStatic(r.pv)
		}
		return nil
	}
	if cmd, ok := m.needsInput(msg, rg); ok {
		fd.save = saveNone
		return cmd
	}
	fd.save = saveFailed
	fd.err = ""
	stale := false
	shown := cleanProblems(msg.out.Refused)
	for i, p := range msg.out.Refused {
		if p.Code == halyard.CodeStale {
			stale = true
		}
		if atInput(p.Path, fd.in.Name) || p.Code == halyard.CodeStale && fd.err == "" {
			fd.err = Line(clip(problemText(shown[i]), 512))
		}
	}
	if fd.err == "" {
		fd.err = T("Not saved.")
	}
	if !stale {
		return nil
	}
	// A newer value is on the server: drop the draft and fetch the page,
	// so the input shows it with the problem.
	fd.edited, fd.unsent, fd.read = false, false, nil
	if in, ok := pv.pageInput(fd); ok {
		fd.rebase(in, m.width, m.r)
	}
	return func() tea.Msg {
		_ = pv.sess.Load(m.ctx)
		return nil
	}
}

// atInput reports whether a problem at JSON pointer path belongs to the
// input named name: /values/<name> or /fields/<name> (spec 6.5.4).
func atInput(path, name string) bool {
	for _, pre := range []string{"/values/", "/fields/"} {
		rest, ok := strings.CutPrefix(path, pre)
		if !ok {
			continue
		}
		rest, _, _ = strings.Cut(rest, "/")
		rest = strings.ReplaceAll(strings.ReplaceAll(rest, "~1", "/"), "~0", "~")
		if rest == name {
			return true
		}
	}
	return false
}

// sameValue reports whether two values of an input of type typ give the
// same pairs (spec 6.5.1).
func sameValue(typ string, a, b any) bool {
	pa, ok1 := action.QueryValues(typ, a)
	pb, ok2 := action.QueryValues(typ, b)
	return ok1 && ok2 && slices.Equal(pa, pb)
}

// saveText draws an input's save state: a change that failed, or one that
// takes long (spec 6.5.4).
func (fd *field) saveText() string {
	switch fd.save {
	case saveSaving:
		if fd.pending > 0 && time.Since(fd.waiting) >= slowSave {
			return Styles.Dim.Render(" " + T("saving…"))
		}
	case saveFailed:
		return Styles.Problem.Render(" " + T("not saved"))
	}
	return ""
}
