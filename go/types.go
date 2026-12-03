// Package halyard implements the Halyard core: page types, the markup tree,
// action resolution, frames, optimistic changes and the outline.
package halyard

import (
	"encoding/json"
	"fmt"
)

// Version is the core version this package implements.
const Version = "1.0"

// Page is one screen's content.
type Page struct {
	Halyard  string           `json:"halyard"`
	Path     string           `json:"path"`
	Title    string           `json:"title"`
	Subject  string           `json:"subject,omitempty"`
	Position string           `json:"position"`
	Uses     []Use            `json:"uses,omitempty"`
	Lens     string           `json:"lens,omitempty"`
	Facets   map[string]any   `json:"facets,omitempty"`
	Blocks   []Block          `json:"blocks"`
	Markup   []Markup         `json:"markup,omitempty"`
	Links    []Link           `json:"links,omitempty"`
	Actions  []Action         `json:"actions,omitempty"`
	Classes  map[string]Class `json:"classes,omitempty"`
	Warnings []Problem        `json:"warnings,omitempty"`
}

// Use names a vocabulary and its version.
type Use struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Props holds display properties. The core reads title, text and fields.
type Props map[string]any

// Field is one entry of props.fields.
type Field struct {
	Field string `json:"field,omitempty"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// Block is one item on a page.
type Block struct {
	ID     string            `json:"id"`
	Type   string            `json:"type"`
	Props  Props             `json:"props,omitempty"`
	Facets map[string]any    `json:"facets,omitempty"`
	Class  string            `json:"class,omitempty"`
	V      map[string]string `json:"v,omitempty"`
}

// Markup is a stand-off annotation over a range of blocks.
type Markup struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Parent string `json:"parent,omitempty"`
	Start  string `json:"start,omitempty"`
	End    string `json:"end,omitempty"`
	At     string `json:"at,omitempty"`
	Axis   string `json:"axis,omitempty"`
	Props  Props  `json:"props,omitempty"`
}

// Empty reports whether the markup covers no block.
func (m Markup) Empty() bool { return m.Start == "" && m.End == "" }

// Link is a typed edge between two blocks.
type Link struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	From  string `json:"from"`
	To    string `json:"to"`
	Props Props  `json:"props,omitempty"`
}

// Action is something the user may do.
type Action struct {
	ID         string         `json:"id"`
	Label      string         `json:"label"`
	Help       string         `json:"help,omitempty"`
	Weight     string         `json:"weight,omitempty"`
	Scope      Scope          `json:"scope"`
	Key        string         `json:"key,omitempty"`
	Form       []Input        `json:"form,omitempty"`
	Touches    []string       `json:"touches,omitempty"`
	Optimistic string         `json:"optimistic,omitempty"`
	To         string         `json:"to,omitempty"`
	Submit     bool           `json:"submit,omitempty"`
	Facets     map[string]any `json:"facets,omitempty"`
}

// Scope levels and gestures.
const (
	LevelPage    = "page"
	LevelMarkup  = "markup"
	LevelBlock   = "block"
	LevelField   = "field"
	LevelGesture = "gesture"
	GestureDrop  = "drop"
	GestureDrag  = "drag"
)

// Scope says where an action applies.
type Scope struct {
	Level   string  `json:"level"`
	Target  *Target `json:"target,omitempty"`
	Field   string  `json:"field,omitempty"`
	Gesture string  `json:"gesture,omitempty"`
}

// Target is one id or a selector.
type Target struct {
	ID       string
	Selector map[string]string
}

// MarshalJSON writes a string for an id and an object for a selector.
func (t Target) MarshalJSON() ([]byte, error) {
	if t.Selector != nil {
		return json.Marshal(t.Selector)
	}
	return json.Marshal(t.ID)
}

// UnmarshalJSON reads a string or an object. Non-string selector members are
// kept as a sentinel so that they never match.
func (t *Target) UnmarshalJSON(b []byte) error {
	var id string
	if err := json.Unmarshal(b, &id); err == nil {
		t.ID = id
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return fmt.Errorf("target: want string or object: %w", err)
	}
	t.Selector = make(map[string]string, len(raw))
	for k, v := range raw {
		if s, ok := v.(string); ok {
			t.Selector[k] = s
		} else {
			t.Selector["\x00"+k] = ""
		}
	}
	return nil
}

// Input is one form input.
type Input struct {
	Name     string   `json:"name"`
	Label    string   `json:"label"`
	Type     string   `json:"type"`
	Required bool     `json:"required,omitempty"`
	Value    any      `json:"value,omitempty"`
	Choices  []Choice `json:"choices,omitempty"`
}

// Choice is one option of a choice input.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Class is a shared set of capabilities.
type Class struct {
	Actions []string `json:"actions,omitempty"`
	Edit    []string `json:"edit,omitempty"`
	Drop    []string `json:"drop,omitempty"`
}

// Problem is a refusal or a warning.
type Problem struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Subject string `json:"subject,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// Core problem codes.
const (
	CodeStale         = "stale"
	CodeForbidden     = "forbidden"
	CodeInvalid       = "invalid"
	CodeNotFound      = "not_found"
	CodeUnknownAction = "unknown_action"
	CodeConflict      = "conflict"
	CodeUnavailable   = "unavailable"
)

// Submit is a request to perform an action.
type Submit struct {
	Path          string            `json:"path"`
	Position      string            `json:"position"`
	Action        string            `json:"action"`
	Subject       string            `json:"subject,omitempty"`
	Target        string            `json:"target,omitempty"`
	Field         string            `json:"field,omitempty"`
	Values        map[string]any    `json:"values,omitempty"`
	Preconditions map[string]string `json:"preconditions,omitempty"`
}

// Outcome is the answer to a submit.
type Outcome struct {
	Outcome  string    `json:"outcome"`
	Refused  []Problem `json:"refused,omitempty"`
	Warnings []Problem `json:"warnings,omitempty"`
	Frame    *Frame    `json:"frame,omitempty"`
	To       string    `json:"to,omitempty"`
	Focus    string    `json:"focus,omitempty"`
}

// Outcome values.
const (
	Stored  = "stored"
	Refused = "refused"
)

// Frame brings a page up to date. Exactly one of Page, Patch, Reload and
// Gone is set.
type Frame struct {
	Position string   `json:"position"`
	Base     string   `json:"base,omitempty"`
	Page     *Page    `json:"page,omitempty"`
	Patch    *Patch   `json:"patch,omitempty"`
	Reload   bool     `json:"reload,omitempty"`
	Gone     *Problem `json:"gone,omitempty"`
}

// Patch holds in-place changes.
type Patch struct {
	Blocks  []Block          `json:"blocks,omitempty"`
	Markup  []Markup         `json:"markup,omitempty"`
	Classes map[string]Class `json:"classes,omitempty"`
}

// Shell is what a client loads first.
type Shell struct {
	Halyard string    `json:"halyard"`
	Title   string    `json:"title"`
	Home    string    `json:"home,omitempty"`
	Nav     []NavItem `json:"nav"`
}

// NavItem is one navigation entry.
type NavItem struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Group string `json:"group,omitempty"`
}

// Title returns props.title.
func (p Props) Title() string { s, _ := p["title"].(string); return s }

// Text returns props.text.
func (p Props) Text() string { s, _ := p["text"].(string); return s }

// Fields returns props.fields, skipping malformed entries.
func (p Props) Fields() []Field {
	if fs, ok := p["fields"].([]Field); ok {
		return fs
	}
	raw, _ := p["fields"].([]any)
	out := make([]Field, 0, len(raw))
	for _, r := range raw {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		f := Field{}
		f.Field, _ = m["field"].(string)
		f.Label, _ = m["label"].(string)
		f.Value, _ = m["value"].(string)
		out = append(out, f)
	}
	return out
}
