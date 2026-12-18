package tui

import (
	"fmt"
	"maps"
	"math"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	hinput "github.com/vloothuis-lieuwes/halyard/go/client/input"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// choice is one option of a choice input.
type choice struct{ Value, Label string }

// input is one input as a form draws it: the props of an input block
// (spec 6.5) with its label, as the server sent them, or an input the app
// asks for itself.
type input struct {
	Name, Label, Type, Help string
	// Headed: the form's heading shows the same label, so the input does
	// not draw its own (spec 6.5).
	Headed bool
	// Placeholder is example text shown inside the empty input; it is
	// never a value (spec 6.5).
	Placeholder        string
	Required, Readonly bool
	// Value is the initial value; Values the initial values of a
	// multichoice.
	Value   string
	Values  []string
	Choices []choice
	// Hints (spec 6.5.3). Advisory only.
	Min, Max, Step       *float64
	MinLength, MaxLength int
	Pattern              string
	Source, Format       string
	// Suggest holds the suggestion entries of a Markdown input that a
	// client uses (spec 6.5.2).
	Suggest []baseline.Suggest
	// Tags holds the colours a decoration gives the values of a choice
	// (spec 20.5), checked, by value.
	Tags map[string]TagColor
	// Marks holds the marks an app control draws with the choices, by
	// value ([InputControl.Marks]).
	Marks map[string]ChoiceMark
}

// inputOf returns the input of an input block with label and props in.
func inputOf(label string, in baseline.InputV1) input {
	out := input{Name: in.Name, Label: label, Type: in.Input, Help: in.Help, Placeholder: Line(clip(in.Placeholder, 512)), Required: in.Required, Readonly: in.Readonly,
		Value: in.Value, Values: in.Values, MinLength: int(min(in.MinLength, 1<<20)), MaxLength: int(min(in.MaxLength, 1<<20)),
		Pattern: in.Pattern, Source: in.Source, Format: in.Format,
		Min: number(in.Min), Max: number(in.Max), Step: number(in.Step)}
	if out.Type == "longtext" && out.Format == "markdown" && !out.Readonly {
		out.Suggest = hinput.SuggestEntries(in.Suggest)
	}
	if out.Type == "file" {
		// The app uploads only a file the user picked (spec 6.5.2).
		out.Value, out.Readonly = "", false
	}
	for _, c := range in.Choices {
		out.Choices = append(out.Choices, choice{Value: c.Value, Label: c.Label})
	}
	return out
}

// number reads a hint in the number form of spec 17. Any other string sets
// no limit.
func number(s string) *float64 {
	if !numberForm.MatchString(s) {
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsInf(n, 0) {
		return nil
	}
	return &n
}

var numberForm = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?$`)

// field is one input of a form.
type field struct {
	hidden, dynamicRequired, structured bool
	in                                  input
	// appType is the app input type the server sent (spec 6.5), and app
	// its control when the app registered one.
	appType string
	app     *InputControl
	text    textinput.Model
	area    textarea.Model
	choice  int          // choice: the chosen index, -1 for none
	order   []int        // ordered choice list: the placed indexes; never changed in place
	multi   map[int]bool // multichoice: the chosen indexes
	cur     int          // multichoice: the option under the cursor; choice list: the row (rows)
	on      bool         // boolean
	err     string
	// raw is the initial text as the server sent it and shown its cleaned
	// copy. A text left as shown is sent back as raw, so cleaning for the
	// screen never changes a value.
	raw, shown string
	preview    mdPreview // longtext with format markdown
	// The starting state, to tell unsaved edits.
	initChoice int
	initOrder  []int
	initOn     bool
	initMulti  map[int]bool
	// relation: the choices of the last fetch, the one under the cursor,
	// the fetch sequence, and the chosen block id (raw) and its label.
	rel      []choice
	relCur   int
	relSeq   int
	relID    string
	relLabel string
	relQuery string
	// Suggestions in a Markdown input (spec 6.5.2): the open query, or
	// nil when the list is closed, its choices, the one under the cursor
	// and the fetch sequence.
	sugQ   *hinput.SuggestQuery
	sug    []choice
	sugIns []string
	sugCur int
	sugSeq int
	// Autosave (spec 6.5.4): edited is set when the user changed the input
	// since its last keep; unsent when a keep was not sent, for a problem
	// or a dropped change; read is the read point taken when the draft
	// started. pending counts changes sent and not answered; sentVal is the
	// value of the last one, as sent, and sent what the user had entered.
	// waiting is when the oldest of them was sent.
	edited, unsent bool
	read           *session.ReadPoint
	pending        int
	waiting        time.Time
	sentVal        any
	sent           typedState
	save           saveState
}

// form asks for an action's inputs, then calls submit with the values.
// Its inputs are the action's inputs as the server sent them: labels and
// values are cleaned only where they are drawn.
type form struct {
	child        *form
	childInvalid bool
	title        string
	fields       []*field
	focus        int
	// query: the form of a query form (spec 6.5.1). Every input gives a
	// value, empty when cleared, and numbers stay the text entered.
	query  bool
	submit func(m *model, values map[string]any) tea.Cmd
	// page is set for a form of the page (spec 6.5): its fields are the
	// page view's, so what the user typed stays when the box closes. fid
	// is the id of its form markup.
	page *pageView
	fid  string
	// region is the id of the region the form was opened from, for a form
	// that is not a page form; "" for the main column.
	region string
	// The full-screen editor (editor.go): saving while its save waits for
	// the outcome, problem the last refusal, auto when it opened by itself
	// on a page that asked for input, direct while the user's own editor
	// stands in for it: an unchanged text then closes it.
	saving  bool
	problem string
	auto    bool
	direct  bool
}

// owner is the id of the region the form belongs to, or "" for the main
// column. The form takes keys only while its owner has the focus.
func (f *form) owner() string {
	if f.page != nil {
		return f.page.region
	}
	return f.region
}

// autosave reports whether the form is a page form with an autosave
// action (spec 6.5.4).
func (f *form) autosave() bool { return f.page != nil && f.page.isAutosave(f.fid) }

// appInputType returns the type of in when it is an app input type (spec
// 6.5), or "".
func appInputType(in input) string {
	if action.AppInputType(in.Type) {
		return in.Type
	}
	return ""
}

func knownType(in input) string {
	switch in.Type {
	case "longtext", "choice", "multichoice", "boolean", "number", "date", "file":
		return in.Type
	case "relation":
		// Without a usable source, a relation input is text (spec 6.5.2).
		if in.Source != "" && halyard.ValidPath(in.Source) && !strings.Contains(in.Source, "#") && len(in.Source) < halyard.MaxPath {
			return in.Type
		}
	}
	return "text"
}

// markdown reports whether a longtext input holds Markdown.
func (fd *field) markdown() bool { return fd.in.Type == "longtext" && fd.in.Format == "markdown" }

func newForm(title string, inputs []input, width int, submit func(*model, map[string]any) tea.Cmd) *form {
	f := &form{title: title, submit: submit}
	for _, in := range inputs {
		f.fields = append(f.fields, newField(in, width))
	}
	return f
}

// newField returns a field for in, holding its initial value.
func newField(in input, width int) *field {
	appType := appInputType(in)
	in.Type = knownType(in)
	fd := &field{in: in, appType: appType, choice: -1, multi: map[int]bool{}}
	initial := ""
	switch in.Type {
	case "boolean":
		fd.on = in.Value == "true"
	case "multichoice":
		for _, s := range in.Values {
			if i := choiceIndex(in.Choices, s); i >= 0 {
				fd.multi[i] = true
			}
		}
	default:
		initial = in.Value
	}
	switch in.Type {
	case "longtext":
		fd.raw, fd.shown = initial, Clean(initial)
		fd.area = textarea.New()
		fd.area.ShowLineNumbers = false
		fd.area.MaxHeight = 0 // the default stops new lines at 99
		fd.area.SetWidth(max(20, width-8))
		fd.area.SetHeight(4)
		if in.Format == "markdown" {
			fd.area.SetHeight(10)
		}
		fd.area.Placeholder = in.Placeholder
		fd.area.SetValue(fd.shown)
		// The input may change text as it takes it; compare with what it holds.
		fd.shown = fd.area.Value()
	case "choice":
		fd.choice = choiceIndex(in.Choices, initial)
		fd.cur = max(0, fd.choice)
	case "multichoice", "boolean":
	case "relation":
		fd.text = textinput.New()
		fd.text.SetWidth(max(20, width-8))
		fd.text.Placeholder = T("type to search")
		fd.raw = initial
		if initial != "" {
			// The value is an id: without a known label, show the neutral text (spec 3, 6.5.2).
			fd.relID, fd.relLabel = initial, T("Selected item")
			if i := choiceIndex(in.Choices, initial); i >= 0 && in.Choices[i].Label != "" {
				fd.relLabel = Line(in.Choices[i].Label)
			}
		}
	case "file":
		fd.text = textinput.New()
		fd.text.SetWidth(max(20, width-8))
		fd.text.Placeholder = T("path of a file")
	default:
		fd.raw, fd.shown = initial, Line(initial)
		fd.text = textinput.New()
		fd.text.SetWidth(max(20, width-8))
		fd.text.SetValue(fd.shown)
		fd.shown = fd.text.Value()
		if in.Placeholder != "" {
			fd.text.Placeholder = in.Placeholder
		} else if in.Type == "date" {
			fd.text.Placeholder = "YYYY-MM-DD"
		}
		if in.MaxLength > 0 {
			fd.text.CharLimit = in.MaxLength
		}
	}
	fd.initChoice, fd.initOn = fd.choice, fd.on
	fd.initMulti = maps.Clone(fd.multi)
	return fd
}

var swatchColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// setApp gives fd the control of its app input type from r, if any.
func (fd *field) setApp(r *Renderers) *field {
	if c, ok := r.inputs[fd.appType]; ok && fd.appType != "" {
		fd.use(&c)
	}
	return fd
}

// use draws fd with app control c.
func (fd *field) use(c *InputControl) {
	fd.app = c
	if c != nil && c.Placeholder != "" && fd.in.Placeholder == "" && fd.in.Type == "text" {
		fd.text.Placeholder = Line(c.Placeholder)
	}
	if c != nil && c.Choices && fd.in.Type == "text" && len(fd.in.Choices) > 0 {
		fd.asChoiceList()
	}
}

// swatch draws the colour the app control gives for the value, or "".
func (fd *field) swatch() string {
	if fd.app == nil || fd.app.Swatch == nil || fd.in.Type != "text" {
		return ""
	}
	v := fd.text.Value()
	if v == fd.shown {
		v = fd.raw
	}
	c, ok := fd.app.Swatch(v)
	if !ok || !swatchColor.MatchString(c) {
		return ""
	}
	return " " + lipgloss.NewStyle().Foreground(lipgloss.Color(c)).Render("██")
}

// ownRows reports whether up and down move over the rows of fd before they
// leave it, and enter takes the row under the cursor.
func (fd *field) ownRows() bool { return fd.in.Type == "multichoice" || fd.boxList() }

// dirty reports whether the user changed any input. In an autosave form,
// only a draft that was not kept or not sent counts (spec 6.5.4).
func (f *form) dirty() bool {
	if f.autosave() {
		return slices.ContainsFunc(f.fields, func(fd *field) bool { return f.page.unsaved(f.fid, fd) })
	}
	return slices.ContainsFunc(f.fields, (*field).dirty)
}

// dirty reports whether the user changed the input.
func (fd *field) dirty() bool {
	switch fd.in.Type {
	case "longtext":
		if fd.area.Value() != fd.shown {
			return true
		}
	case "choice":
		if fd.choice != fd.initChoice || !slices.Equal(fd.order, fd.initOrder) {
			return true
		}
	case "multichoice":
		for i := range fd.in.Choices {
			if fd.multi[i] != fd.initMulti[i] {
				return true
			}
		}
	case "boolean":
		if fd.on != fd.initOn {
			return true
		}
	case "relation":
		if fd.relID != fd.raw || fd.text.Value() != "" {
			return true
		}
	case "file":
		if fd.text.Value() != "" {
			return true
		}
	default:
		if fd.text.Value() != fd.shown {
			return true
		}
	}
	return false
}

func choiceIndex(cs []choice, v string) int {
	return slices.IndexFunc(cs, func(c choice) bool { return c.Value == v })
}

func (f *form) focusCmd() tea.Cmd {
	var cmd tea.Cmd
	for i, fd := range f.fields {
		switch fd.in.Type {
		case "longtext":
			if i == f.focus {
				cmd = fd.area.Focus()
			} else {
				// Leaving the input closes its list of suggestions (spec 6.5.2).
				fd.closeSuggest()
				fd.area.Blur()
			}
		case "choice", "multichoice", "boolean":
		default:
			if i == f.focus {
				cmd = fd.text.Focus()
			} else {
				fd.text.Blur()
			}
		}
	}
	return cmd
}

// update handles a message. done is true when the form closes.
func (f *form) update(m *model, msg tea.Msg) (done bool, cmd tea.Cmd) {
	if f.child != nil {
		f.childInvalid = false
		done, cmd := f.child.update(m, msg)
		if done && !f.childInvalid {
			f.child = nil
			f.refreshPresentation()
			return false, f.focusCmd()
		}
		return false, cmd
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && len(f.fields) > 0 {
		defer f.refreshPresentation()
		if fd := f.fields[f.focus]; k.String() == "ctrl+r" && fd.in.Type == "longtext" && !fd.in.Readonly && m.r != nil && m.r.LongtextEditor != nil {
			if cmd := f.editFormat(m, fd); f.child != nil {
				return false, cmd
			}
		}
		if done, cmd, ok := f.editorKey(m, k); ok {
			return done, cmd
		}
		if fd := f.fields[f.focus]; k.String() == "ctrl+e" && fd.in.Type == "longtext" && !fd.in.Readonly {
			return false, m.externalEdit(f, fd)
		}
		if fd := f.fields[f.focus]; fd.in.Type == "file" && !fd.in.Readonly &&
			(k.String() == browseKey || k.String() == "enter" && fd.text.Value() == "") {
			return false, m.browse(f, fd, browseStart(fd.text.Value()))
		}
	}
	if len(f.fields) > 0 && f.autosave() {
		return f.autoUpdate(m, msg)
	}
	return f.edit(m, msg)
}

// autoUpdate handles a message in an autosave form (spec 6.5.4). The user
// keeps an input by leaving it, by Enter in a one-line input, by each
// toggle of a boolean or multichoice item and by a pick of a relation
// suggestion. Esc in an input with a draft drops the draft only.
func (f *form) autoUpdate(m *model, msg tea.Msg) (bool, tea.Cmd) {
	pv, at := f.page, f.focus
	fd := f.fields[at]
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc":
			if fd.sugQ != nil {
				// Esc closes the list and does nothing else (spec 6.5.4).
				fd.closeSuggest()
				return false, nil
			}
			if !fd.in.Readonly && pv.hasDraft(f.fid, fd) {
				m.dropDraft(pv, fd)
				return false, nil
			}
			return true, nil
		case "ctrl+s":
			return false, m.keep(pv, f.fid, fd)
		case "enter", "space":
			switch {
			case fd.boxList():
				return false, f.take(m, fd)
			case k.String() == "space":
			case fd.in.Type == "relation" && len(fd.rel) > 0, fd.in.Type == "longtext", fd.in.Type == "multichoice":
			default:
				return false, m.keep(pv, f.fid, fd)
			}
		}
	}
	before := fd.typedKey()
	done, cmd := f.edit(m, msg)
	if fd.typedKey() != before {
		pv.edited(fd)
		switch fd.in.Type {
		case "boolean", "multichoice", "relation":
			cmd = tea.Batch(cmd, m.keep(pv, f.fid, fd))
		}
	}
	if f.focus != at {
		cmd = tea.Batch(cmd, m.keep(pv, f.fid, fd))
	}
	return done, cmd
}

// edit handles a message for the focused input.
func (f *form) edit(m *model, msg tea.Msg) (done bool, cmd tea.Cmd) {
	k, isKey := msg.(tea.KeyPressMsg)
	if len(f.fields) == 0 {
		if isKey && k.String() == "esc" {
			return true, nil
		}
		if isKey && (k.String() == "enter" || k.String() == "ctrl+s") {
			return true, f.submit(m, nil)
		}
		return false, nil
	}
	fd := f.fields[f.focus]
	if isKey && fd.sugQ != nil {
		if done, cmd, ok := f.suggestKey(fd, k); ok {
			return done, cmd
		}
	}
	if isKey {
		switch k.String() {
		case "esc":
			return true, nil
		case "tab", "down":
			if k.String() == "down" && (fd.in.Type == "longtext" || fd.ownRows() || len(fd.rel) > 0) {
				break
			}
			f.focus = (f.focus + 1) % len(f.fields)
			return false, f.focusCmd()
		case "shift+tab", "up":
			if k.String() == "up" && (fd.in.Type == "longtext" || fd.ownRows() || len(fd.rel) > 0) {
				break
			}
			f.focus = (f.focus - 1 + len(f.fields)) % len(f.fields)
			return false, f.focusCmd()
		case "ctrl+s":
			return f.trySubmit(m)
		case "enter":
			if fd.in.Type == "relation" && len(fd.rel) > 0 {
				c := fd.rel[min(fd.relCur, len(fd.rel)-1)]
				fd.relID, fd.relLabel = c.Value, c.Label
				fd.rel, fd.relQuery, fd.relCur = nil, "", 0
				fd.relSeq++
				fd.text.SetValue("")
				return false, nil
			}
			if fd.in.Type != "longtext" && !fd.ownRows() || fd.in.Readonly {
				return f.trySubmit(m)
			}
		}
		if fd.in.Readonly {
			return false, nil
		}
		typ := fd.in.Type
		if fd.boxList() {
			typ = "multichoice"
		}
		switch typ {
		case "choice":
			n := len(fd.in.Choices)
			switch k.String() {
			case "left", "h":
				if n > 0 {
					fd.choice = (fd.choice - 1 + n) % n
				}
			case "right", "l", "space":
				if n > 0 {
					fd.choice = (fd.choice + 1) % n
				}
			}
			return false, nil
		case "multichoice":
			n := len(fd.in.Choices)
			if fd.boxList() {
				n = len(fd.rows())
			}
			switch k.String() {
			case "up", "k":
				if fd.cur > 0 {
					fd.cur--
				} else {
					f.focus = (f.focus - 1 + len(f.fields)) % len(f.fields)
					return false, f.focusCmd()
				}
			case "down", "j":
				if fd.cur < n-1 {
					fd.cur++
				} else {
					f.focus = (f.focus + 1) % len(f.fields)
					return false, f.focusCmd()
				}
			case "space", "enter":
				switch {
				case fd.boxList():
					return false, f.take(m, fd)
				case n > 0:
					fd.multi[fd.cur] = !fd.multi[fd.cur]
				}
			}
			return false, nil
		case "boolean":
			if k.String() == "space" || k.String() == "left" || k.String() == "right" {
				fd.on = !fd.on
			}
			return false, nil
		case "relation":
			switch k.String() {
			case "up", "down", "pgup", "pgdown":
				step := 1
				if k.String() == "pgup" || k.String() == "pgdown" {
					step = maxRelationChoices
				}
				if k.String() == "up" || k.String() == "pgup" {
					step = -step
				}
				fd.relCur = max(0, min(len(fd.rel)-1, fd.relCur+step))
				return false, nil
			}
		}
	}
	if fd.in.Readonly {
		return false, nil
	}
	if fd.in.Type == "relation" {
		fd.text, cmd = fd.text.Update(msg)
		if q := fd.text.Value(); q != fd.relQuery {
			fd.relQuery = q
			fd.rel, fd.relCur = nil, 0
			fd.relSeq++
			return false, tea.Batch(cmd, m.fetchRelation(fd, q, fd.relSeq))
		}
		return false, cmd
	}
	switch fd.in.Type {
	case "longtext":
		fd.area, cmd = fd.area.Update(msg)
		if len(fd.in.Suggest) > 0 {
			cmd = tea.Batch(cmd, m.followSuggest(fd, isKey && k.Text != ""))
		}
	case "choice", "multichoice", "boolean":
	default:
		fd.text, cmd = fd.text.Update(msg)
	}
	return false, cmd
}

func (f *form) trySubmit(m *model) (bool, tea.Cmd) {
	values := map[string]any{}
	bad := -1
	for i, fd := range f.fields {
		v, err := fd.value(f.query)
		fd.err = err
		if err != "" && bad < 0 {
			bad = i
		}
		switch {
		case v != nil:
			values[fd.in.Name] = v
		case f.query:
			values[fd.in.Name] = emptyQueryValue(fd.in.Type)
		}
	}
	if bad >= 0 {
		f.focus = bad
		return false, f.focusCmd()
	}
	if f.query && f.page == nil && slices.ContainsFunc(f.fields, func(fd *field) bool { return fd.in.Type == "file" }) {
		// A query form with a file input is not offered (spec 6.5.2).
		return true, nil
	}
	if f.page != nil {
		// A page form: its action gathers the values itself.
		return true, f.submit(m, values)
	}
	if files := files(f.fields, values); len(files) > 0 {
		return false, m.uploadAll(f, f.fields, files, values, f.submit)
	}
	return true, f.submit(m, values)
}

// files returns the file inputs that have a path, by name.
func files(fields []*field, values map[string]any) map[string]string {
	out := map[string]string{}
	for _, fd := range fields {
		if fd.in.Type == "file" {
			if p, _ := values[fd.in.Name].(string); p != "" {
				out[fd.in.Name] = p
			}
		}
	}
	return out
}

// emptyQueryValue is the empty value of a query form input of type typ.
func emptyQueryValue(typ string) any {
	switch typ {
	case "boolean":
		return false
	case "multichoice":
		return []any{}
	}
	return ""
}

// value returns the input's value, or nil when it is empty, and a problem
// with a hint (spec 6.5). Hints the client cannot evaluate are ignored. In
// a query form a number is sent as the text entered.
func (fd *field) value(query bool) (any, string) {
	in := fd.in
	in.Required = in.Required || fd.dynamicRequired
	switch in.Type {
	case "boolean":
		return fd.on, ""
	case "choice":
		if fd.ordered() {
			if len(fd.order) == 0 && in.Required {
				return nil, T("Choose at least one.")
			}
			if len(fd.order) == 0 {
				return nil, ""
			}
			return fd.orderValue(), ""
		}
		if fd.choice < 0 || fd.choice >= len(in.Choices) {
			if in.Required {
				return nil, T("Choose one.")
			}
			return nil, ""
		}
		return in.Choices[fd.choice].Value, ""
	case "relation":
		if fd.relID == "" {
			if in.Required {
				return nil, T("Choose one.")
			}
			return nil, ""
		}
		return fd.relID, ""
	case "multichoice":
		var out []any
		for i, c := range in.Choices {
			if fd.multi[i] {
				out = append(out, c.Value)
			}
		}
		if len(out) == 0 {
			if in.Required {
				return nil, T("Choose at least one.")
			}
			return nil, ""
		}
		return out, ""
	}
	s := fd.text.Value()
	if in.Type == "longtext" {
		s = fd.area.Value()
	}
	if s == fd.shown {
		s = fd.raw
	}
	if strings.TrimSpace(s) == "" {
		if in.Required {
			return nil, T("Required.")
		}
		return nil, ""
	}
	if in.Type == "number" {
		n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, T("Enter a number.")
		}
		if in.Min != nil && n < *in.Min {
			return nil, fmt.Sprintf(T("At least %g."), *in.Min)
		}
		if in.Max != nil && n > *in.Max {
			return nil, fmt.Sprintf(T("At most %g."), *in.Max)
		}
		if in.Step != nil && *in.Step > 0 {
			base := 0.0
			if in.Min != nil {
				base = *in.Min
			}
			q := (n - base) / *in.Step
			if math.Abs(q-math.Round(q)) > 1e-9 {
				return nil, fmt.Sprintf(T("Use steps of %g."), *in.Step)
			}
		}
		if query {
			return strings.TrimSpace(s), ""
		}
		return n, ""
	}
	if in.Type == "text" || in.Type == "longtext" {
		n := utf8.RuneCountInString(s)
		if in.MinLength > 0 && n < in.MinLength {
			return nil, fmt.Sprintf(T("At least %d characters."), in.MinLength)
		}
		if in.MaxLength > 0 && n > in.MaxLength {
			return nil, fmt.Sprintf(T("At most %d characters."), in.MaxLength)
		}
		// RE2 runs in linear time, so a pattern cannot hang the interface.
		// A pattern it cannot compile is ignored.
		if in.Pattern != "" {
			if re, err := regexp.Compile(`^(?:` + in.Pattern + `)$`); err == nil && !re.MatchString(s) {
				return nil, T("Not in the expected form.")
			}
		}
	}
	return s, ""
}

// view draws the form in at most height lines: when it is taller, it
// shows the inputs around the focused one.
// fullScreen reports whether the form is drawn as the full-screen editor
// rather than as a box.
func (f *form) fullScreen() bool {
	return f.editorField() != nil && !f.autosave()
}

func (f *form) view(width, height int) string {
	if f.child != nil {
		return f.child.view(width, height)
	}
	if f.editorField() != nil && !f.autosave() {
		return f.editorView(width, height)
	}
	var sb strings.Builder
	sb.WriteString(Styles.Title.Render(Line(f.title)) + "\n")
	boxWidth := min(width, max(minBox, width*2/3))
	focusLine := 0
	for i, fd := range f.fields {
		if i == f.focus {
			focusLine = strings.Count(sb.String(), "\n")
		}
		label := fd.labelText()
		if fd.structured {
			label += " (Ctrl+R)"
		}
		if fd.markdown() {
			label += Styles.Dim.Render(T(" (Markdown · enter new line)"))
		}
		if i == f.focus {
			label = Styles.Marker.Render("› ") + Styles.Label.Render(label)
		} else {
			label = "  " + label
		}
		label += fd.saveText()
		if len(f.fields) == 1 && strings.Trim(ansi.Strip(label), "› ") == "" {
			// The title names the only input.
			label = ""
		}
		sb.WriteString("\n")
		if label != "" {
			sb.WriteString(label + "\n")
		}
		typ := fd.in.Type
		if fd.longChoice() && i != f.focus {
			typ = ""
			chosen := Styles.Dim.Render("—")
			if fd.choice >= 0 {
				chosen = Line(clip(fd.in.Choices[fd.choice].Label, maxText))
			}
			sb.WriteString(indent(lipgloss.Wrap(chosen, boxWidth-6, " "), "  ") + "\n")
		} else if fd.boxList() {
			typ = ""
			// The box has a border and a padding.
			lines, first, _ := fd.drawChoices(boxWidth-4, height, i == f.focus && !fd.in.Readonly)
			if i == f.focus {
				focusLine = strings.Count(sb.String(), "\n") + first
			}
			sb.WriteString(strings.Join(lines, "\n") + "\n")
		}
		switch typ {
		case "":
		case "longtext":
			fd.area.SetWidth(max(20, width-8))
			if fd.markdown() {
				fd.area.SetHeight(10)
			} else {
				fd.area.SetHeight(4)
			}
			if fd.markdown() && i != f.focus && strings.TrimSpace(fd.area.Value()) != "" {
				sb.WriteString(indent(fd.preview.render(fd.area.Value(), width-8), "  ") + "\n")
			} else {
				sb.WriteString(indent(fd.area.View(), "  ") + "\n")
			}
			if fd.sugQ != nil {
				if len(fd.sug) == 0 {
					sb.WriteString("    " + Styles.Dim.Render(T("No matches.")) + "\n")
				}
				for j, c := range fd.sug {
					line := "    " + c.Label
					if j == fd.sugCur {
						line = Styles.Marker.Render("  › ") + Styles.Selected.Render(c.Label)
					}
					sb.WriteString(line + "\n")
				}
			}
		case "choice":
			var parts []string
			for j, c := range fd.in.Choices {
				if j == fd.choice {
					st := Styles.Selected.Bold(true)
					// A decoration may colour the chosen value; brackets and bold stay (spec 20.5).
					if t, ok := fd.in.Tags[c.Value]; ok {
						st = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(t.Foreground)).Background(lipgloss.Color(t.Background))
					}
					parts = append(parts, st.Render("["+Line(c.Label)+"]"))
				} else {
					parts = append(parts, Styles.Dim.Render(Line(c.Label)))
				}
			}
			sb.WriteString("  " + strings.Join(parts, "  ") + "\n")
		case "multichoice":
			for j, c := range fd.in.Choices {
				box := "[ ]"
				if fd.multi[j] {
					box = "[x]"
				}
				line := box + " " + Line(c.Label)
				if i == f.focus && j == fd.cur {
					line = Styles.Selected.Render(line)
				}
				sb.WriteString("  " + line + "\n")
			}
		case "relation":
			cur := Styles.Dim.Render(T("none"))
			if fd.relID != "" {
				cur = Styles.Selected.Render(fd.relLabel)
			}
			sb.WriteString("  " + cur + "\n  " + fd.text.View() + "\n")
			first := fd.relCur / maxRelationChoices * maxRelationChoices
			if len(fd.rel) > maxRelationChoices {
				fmt.Fprintf(&sb, "  %d / %d\n", fd.relCur+1, len(fd.rel))
			}
			for j := first; j < min(first+maxRelationChoices, len(fd.rel)); j++ {
				c := fd.rel[j]
				line := "    " + c.Label
				if j == fd.relCur {
					if i == f.focus {
						focusLine = strings.Count(sb.String(), "\n")
					}
					line = Styles.Marker.Render("  › ") + Styles.Selected.Render(c.Label)
				}
				sb.WriteString(line + "\n")
			}
		case "boolean":
			box := T("[ ] no")
			if fd.on {
				box = T("[x] yes")
			}
			sb.WriteString("  " + box + "\n")
		default:
			sb.WriteString("  " + fd.text.View() + fd.swatch() + "\n")
		}
		if fd.in.Help != "" {
			sb.WriteString("  " + Styles.Dim.Render(Line(clip(fd.in.Help, 512))) + "\n")
		}
		if fd.err != "" {
			sb.WriteString("  " + Styles.Problem.Render(fd.err) + "\n")
		}
	}
	lines := strings.Split(strings.TrimSuffix(sb.String(), "\n"), "\n")
	// The box takes 2 lines.
	if room := max(3, height-2); len(lines) > room {
		top := min(max(0, focusLine-room/3), len(lines)-room)
		lines = lines[top : top+room]
		if top > 0 {
			lines[0] = Styles.Dim.Render(T("  ↑ more"))
		}
		if top+room < strings.Count(sb.String(), "\n") {
			lines[len(lines)-1] = Styles.Dim.Render(T("  ↓ more"))
		}
	}
	return Styles.Box.Width(boxWidth).Render(strings.Join(lines, "\n"))
}

// hint lists the keys that work in the box for the focused input.
func (f *form) hint() string {
	if f.editorField() != nil && !f.autosave() {
		if f.saving {
			return T("Saving…")
		}
		hint := T("ctrl+s save · esc close")
		if _, ok := editorCommand(os.Getenv); ok {
			hint += T(" · ctrl+e editor")
		}
		return hint
	}
	var parts []string
	if len(f.fields) > 1 {
		parts = append(parts, T("tab next"))
	}
	auto := f.autosave()
	if len(f.fields) > 0 {
		fd := f.fields[f.focus]
		switch {
		case fd.in.Readonly:
		case fd.boxList():
			if fd.ordered() {
				parts = append(parts, T("enter place, take back"))
			} else {
				parts = append(parts, T("enter choose"))
			}
			if !auto {
				parts = append(parts, T("ctrl+s submit"))
			}
		case fd.in.Type == "choice":
			parts = append(parts, T("←/→ choose"))
		case fd.in.Type == "multichoice" || fd.in.Type == "boolean":
			parts = append(parts, T("space toggle"))
		case fd.in.Type == "file" && fd.text.Value() == "":
			parts = append(parts, T("enter or ctrl+t browse"), T("ctrl+s submit"))
		case fd.in.Type == "file":
			parts = append(parts, T("ctrl+t browse"))
		case fd.in.Type == "longtext":
			parts = append(parts, T("enter new line"))
			if _, ok := editorCommand(os.Getenv); ok {
				parts = append(parts, T("ctrl+e editor"))
			}
			if auto {
				parts = append(parts, T("ctrl+s save"))
			} else {
				parts = append(parts, T("ctrl+s submit"))
			}
		}
		if fd.in.Type != "longtext" && (!fd.boxList() || fd.in.Readonly) && !(fd.in.Type == "file" && fd.text.Value() == "") {
			if auto {
				parts = append(parts, T("enter save"))
			} else {
				parts = append(parts, T("enter or ctrl+s submit"))
			}
		}
	} else {
		parts = append(parts, T("enter or ctrl+s submit"))
	}
	if auto {
		parts = append(parts, T("esc undo or close"))
	} else {
		parts = append(parts, T("esc cancel"))
	}
	return strings.Join(parts, " · ")
}

func indent(s, pre string) string {
	return pre + strings.ReplaceAll(s, "\n", "\n"+pre)
}
