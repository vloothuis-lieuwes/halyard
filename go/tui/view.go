package tui

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/baseline"
)

// Styles are the styles the app and the generic views use. Custom
// renderers may use them to fit in.
var Styles = struct {
	Title, Label, Section, Dim, Selected, Marker, Problem, Warning, Key, Nav, NavActive, Box lipgloss.Style
}{
	Title:     lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")),
	Label:     lipgloss.NewStyle().Bold(true),
	Section:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("13")),
	Dim:       lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
	Selected:  lipgloss.NewStyle().Foreground(lipgloss.Color("14")),
	Marker:    lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
	Problem:   lipgloss.NewStyle().Foreground(lipgloss.Color("9")),
	Warning:   lipgloss.NewStyle().Foreground(lipgloss.Color("11")),
	Key:       lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
	Nav:       lipgloss.NewStyle().Foreground(lipgloss.Color("7")),
	NavActive: lipgloss.NewStyle().Foreground(lipgloss.Color("14")).Bold(true),
	Box:       lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("8")).Padding(0, 1),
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

// Card draws a block: its name, then rows. It is the shape of the generic
// view and of the generated scaffold.
func Card(b *halyard.Block, width int, selected bool, rows ...Row) string {
	var lines []string
	name := Styles.Label.Render(b.Name())
	if selected {
		name = Styles.Selected.Bold(true).Render(b.Name())
	}
	lines = append(lines, name)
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
	return Card(it.Block, it.Width, it.Selected, Prop("", it.Props.Fields), Text(it.Props.Text))
}

func unsupported(typ, name string, _ int) string {
	return Styles.Dim.Render("! "+typ+": ") + name
}
