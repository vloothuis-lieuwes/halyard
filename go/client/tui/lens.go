package tui

import (
	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// LensPage is what a lens gets each time its page changes.
type LensPage struct {
	// Page is the page with its text cleaned. A lens prints only text from
	// Page, or text it passes through [Clean] or [Line].
	Page *halyard.Page
	// Res resolves Page: its tree and the actions of each item. Pass these
	// actions to [LensEnv.Perform].
	Res *action.Resolver
	// Raw is the page as the server sent it. Build paths from it, never
	// print from it.
	Raw *halyard.Page
	// Problems holds the subjects of the last refused submit.
	Problems map[string]bool
}

// LensState is the state the app owns and the lens draws.
type LensState struct {
	// Focused is set when the pane has the keyboard.
	Focused bool
	// Marked holds the block ids selected for a bulk action (spec 6.8).
	Marked map[string]bool
	// Current is the path of the top screen without its query. A lens in
	// a region uses it to mark the current entry.
	Current string
}

// LensEnv is how a lens acts. It holds no session, client or token.
type LensEnv struct {
	// Renderers draws blocks and markup headers with the registered views.
	Renderers *Renderers
	// Perform runs action a, taken from LensPage.Res, on subject: it opens
	// a path, asks for a drop target or form values, or submits.
	Perform func(a *halyard.Action, subject string) tea.Cmd
	// Open opens a page path taken from LensPage.Raw. From the main page
	// it pushes a screen; from a region page it follows the region type's
	// rule (spec 10.2.5): push opens a screen, reset replaces the stack.
	Open func(path string) tea.Cmd
	// Reset replaces the whole stack with path, as a shell nav entry
	// does. It asks first when a form has unsaved edits.
	Reset func(path string) tea.Cmd
	// Save fetches path, a path under the server base taken from
	// LensPage.Raw, with the user's credentials, and saves it to a file
	// the user names. name is the suggested file name.
	Save func(path, name string) tea.Cmd
	// OpenURL opens an http or https address, or an absolute path under
	// the server's origin, in the system browser after showing it and
	// asking. Other addresses are refused.
	OpenURL func(address string) tea.Cmd
	// Choose shows a menu of choices, such as the links of a text or the
	// spaces of a switcher. Typing filters it by label.
	Choose func(title string, items []Choice) tea.Cmd
	// Submit sends submit action a, taken from LensPage.Res, on subject with
	// values, such as an inline edit's `value` or a tick's `task` (spec 6.1,
	// 7). It asks the action's confirm question first. The app handles the
	// outcome as for any submit: problems, needs_input, navigation and the
	// status line. Then then runs once with the outcome, or with nil when
	// the user cancelled, the action is not offered for subject, or nothing
	// was answered; it does not run when the lens has left the page. A form
	// action is refused: use EditForm.
	Submit func(a *halyard.Action, subject string, values map[string]any, then func(*halyard.Outcome) tea.Cmd) tea.Cmd
	// Prompt asks for one line of text, starting from value. Enter runs
	// then with the text; Esc closes it without running then.
	Prompt func(label, value string, then func(string) tea.Cmd) tea.Cmd
	// EditForm opens the app's box over the inputs of form, a form the
	// lens claims with [LensForms]. Enter runs the form's Enter action, as
	// in the list (spec 6.5).
	EditForm func(form string) tea.Cmd
}

// LensView draws one page with a lens. The app makes one per page view and
// keeps it while the page has the same lens.
//
// A lens draws only what is on screen and caches what it draws per change,
// so a frame costs the same whatever the size of the page.
type LensView interface {
	// SetPage gives the lens a changed page. The lens keeps its selection
	// when the selected id is still on the page.
	SetPage(p *LensPage)
	// View draws the page in width by height cells.
	View(width, height int, st LensState) string
	// Key handles a key the app leaves to the lens, such as arrows. It
	// reports whether it used the key.
	Key(key string) (handled bool, cmd tea.Cmd)
	// Selected returns the id of the selected block or markup, or "".
	Selected() string
	// Select selects the block or markup id, and reports whether it is
	// on the page.
	Select(id string) bool
	// Keys lists the keys the lens handles for its current selection,
	// most useful first, for the key bar. The app passes the lens only
	// these keys and the movement keys (arrows, j/k, g/G, home/end and
	// the page keys); keys the app handles first, such as q, tab and the
	// app keys, are dropped. A hint for "enter" names what enter does. A
	// lens that wraps another lens includes the inner lens's keys.
	Keys() []KeyHint
}

// LensControls is a [LensView] that offers some actions through controls
// of its own, such as the checkboxes that send a tick
// (halyard-components 5.3). Controls reports whether the lens offers
// action a on block subject. The app leaves an action the lens controls out
// of the selection's menus, the key bar, the e fallback and the sole
// action enter runs, so the action has one way in. The lens still runs it
// through [LensEnv.Submit] or [LensEnv.Perform].
type LensControls interface {
	Controls(a *halyard.Action, subject string) bool
}

type lensReg struct {
	check func(*halyard.Page) bool
	open  func(LensEnv) LensView
	forms func(*halyard.Page) []string
}

// Lens draws pages with lens name. check reports whether a page has the
// shape the lens needs; a page that fails it, or an unknown lens, is drawn
// as a list. open makes a view for one page.
func Lens(r *Renderers, name string, check func(*halyard.Page) bool, open func(LensEnv) LensView) {
	r.lenses[r.mustKnow(manifest.KindLens, name)] = lensReg{check: check, open: open}
}

// LensForms registers the page forms lens name draws itself: forms returns
// the ids of the form markup it draws on page p. A page with input blocks
// is drawn by the lens only when every input block is in a form it claims;
// otherwise it is drawn as a list, so no input is hidden (spec 6.5). Call
// it after [Lens].
func LensForms(r *Renderers, name string, forms func(p *halyard.Page) []string) {
	name = r.mustKnow(manifest.KindLens, name)
	l, ok := r.lenses[name]
	if !ok {
		panic("tui: LensForms before Lens for " + name)
	}
	l.forms = forms
	r.lenses[name] = l
}

// lensFor returns the lens for page p, raw as the server sent it.
func (r *Renderers) lensFor(p *halyard.Page) (string, lensReg, bool) {
	if p.Lens == "" {
		return "", lensReg{}, false
	}
	name := p.Lens
	l, ok := r.lenses[name]
	if !ok {
		return "", lensReg{}, false
	}
	ok = func() (ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
				r.log.Error("lens check panicked", "lens", Line(name))
			}
		}()
		return l.check(p)
	}()
	if !ok {
		r.log.Warn("page does not fit its lens", "lens", Line(name))
	}
	return name, l, ok
}

// DrawBlock draws block b of a cleaned page with its registered view, or
// as unsupported.
func (r *Renderers) DrawBlock(b *halyard.Block, width int, selected bool) string {
	return r.block(b, width, selected)
}

// DrawBlockTitled draws block b like [Renderers.DrawBlock]; titled tells
// the view that the block's name is already on screen just above it (see
// [Item.Titled]), as when a section holds only this block and has its
// name.
func (r *Renderers) DrawBlockTitled(b *halyard.Block, width int, selected, titled bool) string {
	return r.blockTitled(b, width, selected, titled)
}

// DrawMarkup draws the header of markup m of a cleaned page.
func (r *Renderers) DrawMarkup(m *halyard.Markup, width, depth int) string {
	return r.markupHeader(m, width, depth)
}

// Clip cuts s to at most n bytes on a rune boundary, marking the cut.
func Clip(s string, n int) string { return clip(s, n) }

// LensActivator is a lens that handles enter itself, before the app runs
// the selection's navigation action: for a row that is not a block or
// markup, such as a download link, or an entry with an external address.
// Activate reports whether it used the key.
type LensActivator interface {
	Activate() (handled bool, cmd tea.Cmd)
}

// CleanPage returns a copy of p with the text cleaned as the app cleans it
// before a lens sees it. Lens tests use it to build a LensPage.
func CleanPage(p *halyard.Page) *halyard.Page { return cleanPage(p) }
