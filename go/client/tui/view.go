package tui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// Styles are the styles the app and the generic views use. Custom
// renderers may use them to fit in.
var Styles = struct {
	Title, Label, Section, Dim, Selected, Marker, Problem, Warning, Success, Key, Nav, NavActive, Box lipgloss.Style
}{
	Title:     lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")),
	Label:     lipgloss.NewStyle().Bold(true),
	Section:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("13")),
	Dim:       lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
	Selected:  lipgloss.NewStyle().Foreground(lipgloss.Color("14")),
	Marker:    lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
	Problem:   lipgloss.NewStyle().Foreground(lipgloss.Color("9")),
	Warning:   lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
	Success:   lipgloss.NewStyle().Foreground(lipgloss.Color("10")),
	Key:       lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
	Nav:       lipgloss.NewStyle().Foreground(lipgloss.Color("7")),
	NavActive: lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
	Box:       lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("8")).Padding(0, 1),
}

// adaptStyles fits the colours of [Styles] to the terminal: darker ANSI
// colours on a light background, where the bright ones are faint, and
// faint text for Dim when the terminal draws no colour, so secondary text
// still stands apart. The app calls it from Update, before it draws.
func adaptStyles(light, noColor bool) {
	accent, warn, success := "14", "11", "10"
	title, section := "12", "13"
	if light {
		accent, warn, success, title, section = "6", "3", "2", "4", "5"
	}
	Styles.Title = Styles.Title.Foreground(lipgloss.Color(title))
	Styles.Section = Styles.Section.Foreground(lipgloss.Color(section))
	Styles.Selected = Styles.Selected.Foreground(lipgloss.Color(accent))
	Styles.Marker = Styles.Marker.Foreground(lipgloss.Color(accent))
	Styles.Key = Styles.Key.Foreground(lipgloss.Color(accent))
	Styles.NavActive = Styles.NavActive.Foreground(lipgloss.Color(accent))
	Styles.Warning = Styles.Warning.Foreground(lipgloss.Color(warn))
	Styles.Success = Styles.Success.Foreground(lipgloss.Color(success))
	Styles.Dim = Styles.Dim.Faint(noColor)
}

// maxFields is the most fields a card draws.
const maxFields = 50

// Row is one line of a card: a labelled value, a list of fields or text.
type Row struct {
	label  string
	value  string
	fields []baseline.Field
	text   string
}

// Prop is a labelled value. Empty values are left out. A list of baseline
// fields gives one line per field with a value.
func Prop(label string, v any) Row {
	if fs, ok := v.([]baseline.Field); ok {
		return Row{fields: fs}
	}
	return Row{label: label, value: clip(Value(v), maxText)}
}

// Text is a paragraph, wrapped to the width. Very long text is cut.
func Text(s string) Row { return Row{text: clip(s, maxText)} }

// MarkedText is [Text] with the passages of marks underlined (spec 3.1),
// such as the marks of a block from [halyard.Marks]. Marks past the cut
// are not drawn. The block menu lists every mark.
func MarkedText(s string, marks []halyard.Mark) Row {
	return Row{text: Marked(clip(s, maxText), marks)}
}

// Marked returns s with the code points that marks cover underlined.
// Offsets past the end of s are cut to it.
func Marked(s string, marks []halyard.Mark) string {
	if len(marks) == 0 {
		return s
	}
	runes := []rune(s)
	// depth counts the marks open at each code point, so the work is
	// linear in the text and the marks however long they are.
	depth := make([]int, len(runes)+1)
	for _, mk := range marks {
		if from, to := max(mk.Start, 0), min(mk.End, len(runes)); from < to {
			depth[from]++
			depth[to]--
		}
	}
	on := make([]bool, len(runes))
	for i, n := 0, 0; i < len(runes); i++ {
		n += depth[i]
		on[i] = n > 0
	}
	var sb strings.Builder
	for i := 0; i < len(runes); {
		j := i
		for j < len(runes) && on[j] == on[i] {
			j++
		}
		if on[i] {
			// One underline sequence per run: a style would wrap each
			// character.
			sb.WriteString("\x1b[4m" + string(runes[i:j]) + "\x1b[24m")
		} else {
			sb.WriteString(string(runes[i:j]))
		}
		i = j
	}
	return sb.String()
}

// Card draws a block: its name, then rows. It is the shape of the generic
// view and of the generated scaffold. A block without a label has no name
// line, unless nothing else would show; then it shows the neutral word,
// never its id (spec 3).
func Card(b *halyard.Block, width int, selected bool, rows ...Row) string {
	var lines []string
	if b.Label != "" || len(rows) == 0 {
		name := Styles.Label.Render(nameOrItem(b))
		if selected {
			name = Styles.Selected.Bold(true).Render(nameOrItem(b))
		}
		lines = append(lines, name)
	}
	inner := max(10, width-2)
	for _, r := range rows {
		switch {
		case r.fields != nil:
			for i, f := range r.fields {
				if i == maxFields {
					lines = append(lines, "  "+Styles.Dim.Render(fmt.Sprintf(T("and %d more"), len(r.fields)-i)))
					break
				}
				if f.Value != "" {
					v := f.Value
					if f.Kind == baseline.FieldKindInstant {
						if s, ok := formatInstant(f.Raw); ok {
							v = s
						}
					}
					lines = append(lines, "  "+Styles.Dim.Render(clip(f.Label, maxText)+": ")+clip(v, maxText))
				}
			}
		case r.text != "":
			lines = append(lines, lipgloss.NewStyle().Width(inner).PaddingLeft(2).Render(r.text))
		case r.value != "":
			lines = append(lines, "  "+Styles.Dim.Render(r.label+": ")+r.value)
		}
	}
	return strings.Join(lines, "\n")
}

// Value formats a prop value for display: strings as is, booleans as yes
// or no, numbers in short form, absent values empty, and anything else as
// JSON.
func Value(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return T("yes")
		}
		return T("no")
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case fmt.Stringer:
		return x.String()
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map:
		if rv.IsNil() || rv.Kind() != reflect.Pointer && rv.Len() == 0 {
			return ""
		}
	}
	if rv.Kind() == reflect.Slice {
		parts := make([]string, rv.Len())
		for i := range parts {
			parts[i] = Value(rv.Index(i).Interface())
		}
		return strings.Join(parts, ", ")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func viewEntry(it Item[baseline.EntryV1]) string {
	return Card(it.Block, it.Width, it.Selected, Prop("", it.Props.Fields), MarkedText(it.Props.Text, halyard.Marks(it.Block)))
}

func unsupported(typ, name string, _ int) string {
	if name == "" {
		return Styles.Dim.Render("! " + typ)
	}
	return Styles.Dim.Render("! "+typ+": ") + name
}

// nameOrItem is a block's name for a control or a message: its label, or
// the neutral word for a block without one, never its id (spec 3).
func nameOrItem(b *halyard.Block) string {
	if b.Label != "" {
		return b.Label
	}
	return T("Item")
}
