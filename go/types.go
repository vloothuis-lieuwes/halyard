// Package halyard defines the Halyard protocol: the wire types of pages,
// frames, submits, outcomes and the shell, their JSON encoding, limits and
// syntax checks. The rules over these types live in domain, client and
// server.
package halyard

import (
	"encoding/json"
	"fmt"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Version is the core version this package implements.
const Version = "2.1"

// Page is one screen's content.
type Page struct {
	Halyard  string           `json:"halyard"`
	Path     string           `json:"path"`
	Title    string           `json:"title"`
	Subject  string           `json:"subject,omitempty"`
	Position string           `json:"position"`
	Lens     string           `json:"lens,omitempty"`
	Props    Props            `json:"props,omitempty"`
	Blocks   []Block          `json:"blocks"`
	Markup   []Markup         `json:"markup,omitempty"`
	Links    []Link           `json:"links,omitempty"`
	Actions  []Action         `json:"actions,omitempty"`
	Classes  map[string]Class `json:"classes,omitempty"`
	Warnings []Problem        `json:"warnings,omitempty"`
	// Facts are short facts about the page, shown with the title (spec
	// 2.2). page.Facts gives the facts a client keeps.
	Facts FactList `json:"facts,omitempty"`
	// Regions are the regions of this screen (spec 10.2). Nil: the
	// shell's. Empty: none.
	Regions []Region `json:"regions,omitzero"`
}

// Choice is one value with its label, as an input's choices and an
// outcome's choice hold it (spec 6.5, 6.5.2).
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
}

// Props holds the data of a type, as its manifest declares. The core reads
// no key inside it.
type Props map[string]any

// Block is one item on a page.
type Block struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Label string `json:"label,omitempty"`
	// Match pairs the block with the same thing on another page (spec 4.5).
	// Any JSON value is kept; only a string is a key.
	Match any               `json:"match,omitempty"`
	Props Props             `json:"props,omitempty"`
	Class string            `json:"class,omitempty"`
	V     map[string]string `json:"v,omitempty"`
	Decor []Decoration      `json:"decor,omitempty"`
	// Marks are passages of the block's text (spec 3.1). Read them with
	// the function Marks.
	Marks MarkList `json:"marks,omitempty"`
}

// Name returns the label, or the id when the label is empty.
func (b *Block) Name() string { return orID(b.Label, b.ID) }

// Markup is a stand-off annotation over a range of blocks.
type Markup struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label,omitempty"`
	// Match pairs the markup with the same thing on another page (spec 4.5).
	Match  any    `json:"match,omitempty"`
	Parent string `json:"parent,omitempty"`
	Start  string `json:"start,omitempty"`
	End    string `json:"end,omitempty"`
	At     string `json:"at,omitempty"`
	Props  Props  `json:"props,omitempty"`
	// V holds a version token per field, for preconditions. Used by forms
	// (spec 4, 6.5).
	V     map[string]string `json:"v,omitempty"`
	Decor []Decoration      `json:"decor,omitempty"`
}

// Decoration is a presentation effect on a block or markup (spec 20). A
// client may always ignore one.
type Decoration struct {
	Name  string `json:"name"`
	Props Props  `json:"props,omitempty"`
}

// Empty reports whether the markup covers no block.
func (m Markup) Empty() bool { return m.Start == "" && m.End == "" }

// Name returns the label. Markup labels have no default (spec 4).
func (m *Markup) Name() string { return m.Label }

// Layout reports whether the markup is layout: it has no label (spec 4).
// Layout markup has no outline line, no depth and no actions.
func (m *Markup) Layout() bool { return m.Label == "" }

// Link is a typed edge between two blocks.
type Link struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label,omitempty"`
	From  string `json:"from"`
	To    string `json:"to"`
	Props Props  `json:"props,omitempty"`
}

// Name returns the label, or the name part of the kind when the label is
// empty.
func (l *Link) Name() string {
	if l.Label != "" {
		return l.Label
	}
	if t, err := manifest.ParseTypeName(l.Kind); err == nil {
		return t.Name
	}
	return l.Kind
}

// Action is something the user may do (spec 6.1). Kind says what it does;
// the members after Key belong to kinds, and a reader ignores those that do
// not belong to the action's kind.
type Action struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Help   string `json:"help,omitempty"`
	Weight string `json:"weight,omitempty"`
	Scope  Scope  `json:"scope"`
	Key    string `json:"key,omitempty"`
	// Confirm is a question asked before the submit is sent (spec 6.1.5). Kind submit.
	Confirm    string   `json:"confirm,omitempty"`
	Touches    []string `json:"touches,omitempty"`
	Optimistic string   `json:"optimistic,omitempty"`
	Order      string   `json:"order,omitempty"`
	// Commit "change" makes a submit form action an autosave action (spec
	// 6.5.4). Any other value is a button.
	Commit string `json:"commit,omitempty"`
	To     string `json:"to,omitempty"`
	Intent string `json:"intent,omitempty"`
	Until  string `json:"until,omitempty"`
	// Region is the id of a region to open To in (spec 10.2.3). Kind open.
	Region string `json:"region,omitempty"`
	// Prefetch lets the client fetch the filled To early (spec 10.3). Kind
	// open.
	Prefetch PrefetchLevel `json:"prefetch,omitempty"`
	// Many marks a bulk action (spec 6.8). Kind submit only. Sent only
	// when the caps hold ManyCap.
	Many  bool           `json:"many,omitempty"`
	Props map[string]any `json:"props,omitempty"`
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
	GestureQuote = "quote"
	LevelMark    = "mark"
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

// Class is a shared set of capabilities.
type Class struct {
	Actions []string `json:"actions,omitempty"`
	Edit    []string `json:"edit,omitempty"`
	Drop    []string `json:"drop,omitempty"`
	// Select is the group key for bulk selection (spec 6.3, 6.8).
	Select string `json:"select,omitempty"`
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
	// CodeCapsUnknown answers a caps token the server does not know (spec
	// 18.2.2). The client posts its caps and retries.
	CodeCapsUnknown = "caps-unknown"
	// CodeNeedsInput refuses a submit that needs more from the user; the
	// outcome's To opens a page that asks for it (spec 7.2).
	CodeNeedsInput = "needs_input"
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
	// Stack is the client's stack (spec 10.1). Read it with Screens.
	Stack Stack `json:"stack,omitempty"`
	// Subjects are the block ids of a bulk submit, instead of Subject
	// (spec 6.8).
	Subjects []string `json:"subjects,omitempty"`
	// SubjectPreconditions holds, for each subject of a bulk submit, its
	// preconditions (spec 6.8).
	SubjectPreconditions map[string]map[string]string `json:"subjectPreconditions,omitempty"`
}

// Outcome is the answer to a submit.
type Outcome struct {
	Outcome  string    `json:"outcome"`
	Refused  []Problem `json:"refused,omitempty"`
	Warnings []Problem `json:"warnings,omitempty"`
	Frame    *Frame    `json:"frame,omitempty"`
	To       string    `json:"to,omitempty"`
	Focus    string    `json:"focus,omitempty"`
	// Choice is the item a create page made, for the relation input that
	// opened it (spec 6.5.2).
	Choice  *Choice `json:"choice,omitempty"`
	Intent  string  `json:"intent,omitempty"`
	Dismiss bool    `json:"dismiss,omitempty"`
	Until   string  `json:"until,omitempty"`
	// Notice says what a stored write did, in one line of plain text, for
	// announcement and logs (spec 7.2). Refused outcomes have none.
	Notice string `json:"notice,omitempty"`
	// Topics is for the server only and is never encoded. After a stored
	// outcome the server notifies server.Hub with these topics. Name every
	// topic whose pages the submit may change, including list or
	// collection topics: a stream reads its topics once, when it opens.
	// A superset is safe; a missing topic leaves pages stale. Nil or
	// empty wakes every stream.
	Topics []string `json:"-"`
}

// Outcome values.
const (
	Stored  = "stored"
	Refused = "refused"
)

// Frame brings a page up to date. Exactly one of Page, Patch, Edit, Reload
// and Gone is set.
type Frame struct {
	Position string   `json:"position"`
	Base     string   `json:"base,omitempty"`
	Page     *Page    `json:"page,omitempty"`
	Patch    *Patch   `json:"patch,omitempty"`
	Edit     *Edit    `json:"edit,omitempty"`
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
	// Regions are the regions of screens whose page declares none (spec
	// 10.2).
	Regions []Region `json:"regions,omitempty"`
	// Lang is the language of the user's interface, as a BCP 47 tag such
	// as "nl" or "en-GB" (spec 10). Clients use it for their own text.
	Lang string `json:"lang,omitempty"`
	// TimeZone is the user's time zone, as an IANA name such as
	// "Europe/Amsterdam" (spec 10). Clients format instants in it.
	TimeZone string `json:"timeZone,omitempty"`
	// Search is the path of a page that finds items by text (spec 10.5).
	// A client fetches it with the text as query q.
	Search string `json:"search,omitempty"`
}

// NavItem is one navigation entry.
type NavItem struct {
	Label string `json:"label"`
	Path  string `json:"path"`
	Group string `json:"group,omitempty"`
	// Prefetch lets the client fetch Path early (spec 10.3).
	Prefetch PrefetchLevel `json:"prefetch,omitempty"`
	// Key names the entry for the keyboard (spec 10.4).
	Key string `json:"key,omitempty"`
	// Weight "main" keeps the entry in reach on a small screen (spec 10).
	Weight string `json:"weight,omitempty"`
	// Region is the id of a region of the current screen to open Path in
	// (spec 10.2.3). Without that region the entry opens as a screen.
	Region string `json:"region,omitempty"`
}

func orID(label, id string) string {
	if label != "" {
		return label
	}
	return id
}
