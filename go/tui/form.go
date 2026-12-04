package tui

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// field is one input of a form.
type field struct {
	in     halyard.Input
	text   textinput.Model
	area   textarea.Model
	choice int          // choice: the chosen index, -1 for none
	multi  map[int]bool // multichoice: the chosen indexes
	cur    int          // multichoice: the option under the cursor
	on     bool         // boolean
	err    string
	// raw is the initial text as the server sent it and shown its cleaned
	// copy. A text left as shown is sent back as raw, so cleaning for the
	// screen never changes a value.
	raw, shown string
}

// form asks for an action's inputs, then calls submit with the values.
// Its inputs are the action's inputs as the server sent them: labels and
// values are cleaned only where they are drawn.
type form struct {
	title  string
	fields []*field
	focus  int
	// query: the form of a query form (spec 6.5.1). Every input gives a
	// value, empty when cleared, and numbers stay the text entered.
	query  bool
	submit func(m *model, values map[string]any) tea.Cmd
}

func knownType(t string) string {
	switch t {
	case "longtext", "choice", "multichoice", "boolean", "number", "date":
		return t
	}
	return "text"
}

func newForm(title string, inputs []halyard.Input, width int, submit func(*model, map[string]any) tea.Cmd) *form {
	f := &form{title: title, submit: submit}
	for _, in := range inputs {
		in.Type = knownType(in.Type)
		fd := &field{in: in, choice: -1, multi: map[int]bool{}}
		initial := ""
		switch v := in.Value.(type) {
		case string:
			initial = v
		case bool:
			fd.on = v
		case float64:
			initial = strconv.FormatFloat(v, 'g', -1, 64)
		case []any:
			for _, e := range v {
				if s, ok := e.(string); ok {
					if i := choiceIndex(in.Choices, s); i >= 0 {
						fd.multi[i] = true
					}
				}
			}
		}
		switch in.Type {
		case "longtext":
			fd.raw, fd.shown = initial, Clean(initial)
			fd.area = textarea.New()
			fd.area.ShowLineNumbers = false
			fd.area.SetWidth(max(20, width-8))
			fd.area.SetHeight(4)
			fd.area.SetValue(fd.shown)
			// The input may change text as it takes it; compare with what it holds.
			fd.shown = fd.area.Value()
		case "choice":
			fd.choice = choiceIndex(in.Choices, initial)
		case "multichoice", "boolean":
		default:
			fd.raw, fd.shown = initial, Line(initial)
			fd.text = textinput.New()
			fd.text.SetWidth(max(20, width-8))
			fd.text.SetValue(fd.shown)
			fd.shown = fd.text.Value()
			if in.Type == "date" {
				fd.text.Placeholder = "YYYY-MM-DD"
			}
			if in.MaxLength > 0 {
				fd.text.CharLimit = in.MaxLength
			}
		}
		f.fields = append(f.fields, fd)
	}
	return f
}

func choiceIndex(cs []halyard.Choice, v string) int {
	return slices.IndexFunc(cs, func(c halyard.Choice) bool { return c.Value == v })
}

func (f *form) focusCmd() tea.Cmd {
	var cmd tea.Cmd
	for i, fd := range f.fields {
		switch fd.in.Type {
		case "longtext":
			if i == f.focus {
				cmd = fd.area.Focus()
			} else {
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
	if isKey {
		switch k.String() {
		case "esc":
			return true, nil
		case "tab", "down":
			if k.String() == "down" && (fd.in.Type == "longtext" || fd.in.Type == "multichoice") {
				break
			}
			f.focus = (f.focus + 1) % len(f.fields)
			return false, f.focusCmd()
		case "shift+tab", "up":
			if k.String() == "up" && (fd.in.Type == "longtext" || fd.in.Type == "multichoice") {
				break
			}
			f.focus = (f.focus - 1 + len(f.fields)) % len(f.fields)
			return false, f.focusCmd()
		case "ctrl+s":
			return f.trySubmit(m)
		case "enter":
			if fd.in.Type != "longtext" && fd.in.Type != "multichoice" {
				return f.trySubmit(m)
			}
		}
		switch fd.in.Type {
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
				if n > 0 {
					fd.multi[fd.cur] = !fd.multi[fd.cur]
				}
			}
			return false, nil
		case "boolean":
			if k.String() == "space" || k.String() == "left" || k.String() == "right" {
				fd.on = !fd.on
			}
			return false, nil
		}
	}
	switch fd.in.Type {
	case "longtext":
		fd.area, cmd = fd.area.Update(msg)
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
	return true, f.submit(m, values)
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
	switch in.Type {
	case "boolean":
		return fd.on, ""
	case "choice":
		if fd.choice < 0 || fd.choice >= len(in.Choices) {
			if in.Required {
				return nil, "Choose one."
			}
			return nil, ""
		}
		return in.Choices[fd.choice].Value, ""
	case "multichoice":
		var out []any
		for i, c := range in.Choices {
			if fd.multi[i] {
				out = append(out, c.Value)
			}
		}
		if len(out) == 0 {
			if in.Required {
				return nil, "Choose at least one."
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
			return nil, "Required."
		}
		return nil, ""
	}
	if in.Type == "number" {
		n, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, "Enter a number."
		}
		if in.Min != nil && n < *in.Min {
			return nil, fmt.Sprintf("At least %g.", *in.Min)
		}
		if in.Max != nil && n > *in.Max {
			return nil, fmt.Sprintf("At most %g.", *in.Max)
		}
		if in.Step != nil && *in.Step > 0 {
			base := 0.0
			if in.Min != nil {
				base = *in.Min
			}
			q := (n - base) / *in.Step
			if math.Abs(q-math.Round(q)) > 1e-9 {
				return nil, fmt.Sprintf("Use steps of %g.", *in.Step)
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
			return nil, fmt.Sprintf("At least %d characters.", in.MinLength)
		}
		if in.MaxLength > 0 && n > in.MaxLength {
			return nil, fmt.Sprintf("At most %d characters.", in.MaxLength)
		}
		// RE2 runs in linear time, so a pattern cannot hang the interface.
		// A pattern it cannot compile is ignored.
		if in.Pattern != "" {
			if re, err := regexp.Compile(`^(?:` + in.Pattern + `)$`); err == nil && !re.MatchString(s) {
				return nil, "Not in the expected form."
			}
		}
	}
	return s, ""
}

func (f *form) view(width int) string {
	var sb strings.Builder
	sb.WriteString(Styles.Title.Render(Line(f.title)) + "\n")
	for i, fd := range f.fields {
		label := Line(fd.in.Label)
		if fd.in.Required {
			label += " *"
		}
		if i == f.focus {
			label = Styles.Marker.Render("› ") + Styles.Label.Render(label)
		} else {
			label = "  " + label
		}
		sb.WriteString("\n" + label + "\n")
		switch fd.in.Type {
		case "longtext":
			sb.WriteString(indent(fd.area.View(), "  ") + "\n")
		case "choice":
			var parts []string
			for j, c := range fd.in.Choices {
				if j == fd.choice {
					parts = append(parts, Styles.Selected.Bold(true).Render("["+Line(c.Label)+"]"))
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
		case "boolean":
			box := "[ ] no"
			if fd.on {
				box = "[x] yes"
			}
			sb.WriteString("  " + box + "\n")
		default:
			sb.WriteString("  " + fd.text.View() + "\n")
		}
		if fd.err != "" {
			sb.WriteString("  " + Styles.Problem.Render(fd.err) + "\n")
		}
	}
	sb.WriteString("\n" + Styles.Dim.Render("tab next · ←/→ choose · space toggle · enter or ctrl+s submit · esc cancel"))
	return Styles.Box.Width(min(width, max(50, width*2/3))).Render(sb.String())
}

func indent(s, pre string) string {
	return pre + strings.ReplaceAll(s, "\n", "\n"+pre)
}
