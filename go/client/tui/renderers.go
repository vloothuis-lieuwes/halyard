package tui

import (
	"fmt"
	"log/slog"

	tea "charm.land/bubbletea/v2"
	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Item is what a block renderer gets: the block with its text cleaned, its
// typed props, decoded from the cleaned props, and the room it has.
//
// Server text in Item is safe to print. A renderer must not print server
// text it gets any other way.
type Item[P any] struct {
	Block    *halyard.Block
	Props    P
	Width    int
	Selected bool
	// Titled is set when the block's name is already on screen just above
	// it: the header of a section that holds only this block and has the
	// same name. A block drawn with [WithHeading] may also be the first of
	// several in it. A view may then leave its own title out.
	Titled bool
	// Images draws images of the server, or is nil.
	Images *Images
	// State is the state of a block type with a [BlockControl], else nil.
	State any
}

// MarkupItem is what a markup renderer gets. It draws the header only; the
// app draws the children.
type MarkupItem struct {
	Markup *halyard.Markup
	Width  int
	Depth  int
}

// LinkItem is what a link renderer gets: the link and the names of its ends.
type LinkItem struct {
	Link     *halyard.Link
	From, To string
	Width    int
	// OnBlock is set when the link is drawn on its `to` block (see
	// [LinkEnter]): the renderer returns a short mark that ends the
	// block's first line, such as "⤓".
	OnBlock bool
}

// LinkEnterFunc returns what enter does on link l, as the server sent it,
// so a path in its props is not cleaned; nil when l offers nothing.
type LinkEnterFunc func(l *halyard.Link) func(LensEnv) tea.Cmd

// blockView draws a block for r, the renderers of its page.
type blockView func(r *Renderers, b *halyard.Block, width int, selected, titled bool) (string, bool)

// Renderers is the set of types the client draws and how. Caps come from
// here, so the client never claims a type it cannot draw.
type Renderers struct {
	// MenuScreen returns a full-screen path for a regional menu entry,
	// or "" to keep the server's placement. Only sidebar entries use it.
	MenuScreen func(region, path string) string

	// FullPage identifies page actions that leave a region even for a query-only URL change.
	FullPage func(*halyard.Action) bool
	// MarkContent supplies plain text context for the mark action menu.
	MarkContent func(*halyard.Page, string) string
	// FormPresentation interprets action hints using current draft values.
	FormPresentation func(halyard.Props, map[string]any) map[string]InputState
	// FormActionPresentation returns the ids of the form's own actions to
	// hide for the current draft values. Hiding is advice: the server still
	// checks every submit.
	FormActionPresentation func(halyard.Props, map[string]any) map[string]bool
	// LongtextEditor optionally offers structured editing alongside raw text.
	LongtextEditor func(format, value string) *FormatEditor
	manifests      []*manifest.Manifest
	cat            *manifest.Catalog
	blocks         map[string]blockView
	passages       map[string]func(*halyard.Block) ([]PassageLine, bool)
	headings       map[string]bool // block types drawn [WithHeading]
	controls       map[string]blockControl
	markup         map[string]func(MarkupItem) string
	links          map[string]func(LinkItem) string
	enters         map[string]LinkEnterFunc
	lenses         map[string]lensReg
	regions        map[string]regionReg
	inputs         map[string]InputControl
	actions        map[string]actionReg
	// choiceColors holds the colour hooks of decorations that colour the
	// chosen value of a choice (spec 20.5), by decoration name.
	choiceColors map[string]func(props map[string]any, value string) (TagColor, bool)
	// decorations holds decorations that block views read from
	// [halyard.Block.Decor] themselves, by name.
	decorations map[string]bool
	// images draws images for block views; nil draws none.
	images *Images
	// states holds the states of the block controls of one page, by block
	// id; nil outside a page (control.go).
	states map[string]controlState
	log    *slog.Logger
}

// NewRenderers returns renderers for the baseline.
func NewRenderers() *Renderers {
	r := &Renderers{
		blocks:   map[string]blockView{},
		passages: map[string]func(*halyard.Block) ([]PassageLine, bool){},
		headings: map[string]bool{},
		controls: map[string]blockControl{},
		markup:   map[string]func(MarkupItem) string{},
		links:    map[string]func(LinkItem) string{},
		enters:   map[string]LinkEnterFunc{},
		lenses:   map[string]lensReg{},
		regions:  map[string]regionReg{},
		inputs:   map[string]InputControl{},
		actions:  map[string]actionReg{},
		log:      slog.New(slog.DiscardHandler),

		choiceColors: map[string]func(map[string]any, string) (TagColor, bool){},
		decorations:  map[string]bool{},
	}
	r.cat = manifest.MustCatalog()
	Block(r, baseline.TypeEntryV1, baseline.DecodeEntryV1, viewEntry, WithPassage(entryPassage))
	return r
}

// Vocabulary adds a vocabulary's manifest. Register it before its types. It
// panics when the manifest clashes with one already added, as that is a
// programming error.
func (r *Renderers) Vocabulary(m *manifest.Manifest) {
	ms := append(append([]*manifest.Manifest{}, r.manifests...), m)
	cat, err := manifest.NewCatalog(ms...)
	if err != nil {
		panic(fmt.Sprintf("tui: vocabulary %s: %v", m.Vocabulary, err))
	}
	r.manifests, r.cat = ms, cat
}

func (r *Renderers) mustKnow(k manifest.Kind, name string) string {
	kind, _, ok := r.cat.Lookup(name)
	if !ok || kind != k {
		panic(fmt.Sprintf("tui: %s %s is not in a registered vocabulary", k, name))
	}
	return name
}

// Block draws blocks of type typ with view. decode is the generated decoder
// of the type. A block whose props fail to decode shows as unsupported.
func Block[P any](r *Renderers, typ string, decode func(map[string]any) (P, []manifest.Problem, bool), view func(Item[P]) string, opts ...BlockOption[P]) {
	name := r.mustKnow(manifest.KindBlock, typ)
	var o blockOpts[P]
	for _, opt := range opts {
		opt(&o)
	}
	delete(r.passages, name)
	delete(r.controls, name)
	if o.control != nil {
		r.controls[name] = controlOpt(decode, *o.control)
	}
	if o.passage != nil {
		r.passages[name] = passageOpt(decode, o.passage)
	}
	r.headings[name] = o.heading
	r.blocks[name] = func(r *Renderers, b *halyard.Block, width int, selected, titled bool) (string, bool) {
		p, _, ok := decode(b.Props)
		if !ok {
			return "", false
		}
		return view(Item[P]{Block: b, Props: p, Width: width, Selected: selected, Titled: titled, Images: r.images, State: r.state(b)}), true
	}
}

// Markup draws the header of markup of kind kind with view.
func Markup(r *Renderers, kind string, view func(MarkupItem) string) {
	r.markup[r.mustKnow(manifest.KindMarkup, kind)] = view
}

// Link draws links of kind kind with view.
func Link(r *Renderers, kind string, view func(LinkItem) string) {
	r.links[r.mustKnow(manifest.KindLink, kind)] = view
}

// LinkEnter makes links of kind kind a control that enter runs, such as a
// download that saves a file. In the page list the cursor stops on it:
// on its `to` block when that block is a row inside markup, so the block
// is not drawn twice, else on the link's own row after the page.
func LinkEnter(r *Renderers, kind string, enter LinkEnterFunc) {
	r.enters[r.mustKnow(manifest.KindLink, kind)] = enter
}

// linkEnter returns what enter does on raw link l, or nil. A hook that
// panics offers nothing.
func (r *Renderers) linkEnter(l *halyard.Link) (fn func(LensEnv) tea.Cmd) {
	enter, ok := r.enters[l.Kind]
	if !ok {
		return nil
	}
	defer func() {
		if p := recover(); p != nil {
			fn = nil
			r.log.Error("link enter panicked", "kind", Line(l.Kind))
		}
	}()
	return enter(l)
}

// InputControl is how the app draws an input of an app input type (spec
// 6.5). Without Choices the input stays a text field, and its hints are
// checked as for text.
type InputControl struct {
	// Placeholder is shown in the empty field, such as "#rrggbb".
	Placeholder string
	// Swatch, when set, gives a colour to draw as a block after the field,
	// as "#rrggbb", or false for none. The library builds the escape
	// sequence from the parsed colour, so no text reaches the terminal.
	Swatch func(value string) (color string, ok bool)
	// Choices draws the input as a list of its choices, each in a row of
	// its own, of which the user takes one. The value is that of the taken
	// choice, so a page value that is no choice reads as empty. Moving over
	// the list changes nothing; taking a choice is a pick, which an
	// autosave form sends at once (spec 6.5.4). An input without choices
	// stays a text field.
	Choices bool
	// Ordered, when set with Choices, puts the choices in an order instead
	// of taking one. The value is the placed choices joined by ",", so no
	// choice value may hold a comma. An unknown or repeated value in the
	// page's value is left out. The placed choices come first, each with its
	// number; taking a choice places it at the end, or takes a placed one
	// back. Each change is a pick. Read-only, only the order shows.
	Ordered bool
	// Marks, when set with Choices, gives marks to draw with choices, by
	// value, from the decorations of the input block the client draws
	// (spec 6.5), such as a verdict. Claim such a decoration with
	// [Decoration].
	Marks func(decor []page.Decorated) map[string]ChoiceMark
}

// Input draws inputs of app input type typ, such as "acme.color", with c.
// Other app types are drawn as text. It panics for a name that is not an
// app input type, so core types keep their own controls.
func Input(r *Renderers, typ string, c InputControl) {
	if !action.AppInputType(typ) {
		panic(fmt.Sprintf("tui: %s is not an app input type", typ))
	}
	r.inputs[typ] = c
}

// TagColor is the colour of a chosen value drawn as a tag (spec 20.5): a
// foreground and a background, each "#rrggbb".
type TagColor struct{ Foreground, Background string }

// ChoiceColor lets decoration name colour the chosen value of a choice
// input (spec 20.5). color gets the decoration's decoded props and a value,
// and returns its colour, or false for none. A colour that is not
// "#rrggbb" is dropped, and the library builds the escape sequence from the
// parsed colour, so no text reaches the terminal. The label stays in
// brackets and bold, also where the terminal shows no colour. The
// decoration draws no box, and it is claimed in caps.
func ChoiceColor(r *Renderers, name string, color func(props map[string]any, value string) (TagColor, bool)) {
	r.choiceColors[r.mustKnow(manifest.KindDecoration, name)] = color
}

// Decoration claims decoration name in caps, for block views that read it
// from [halyard.Block.Decor] themselves, such as a tone or an icon. A view
// must treat it as a hint: a decoration never carries information (spec
// 20). It panics for a name that is not a decoration of a registered
// vocabulary.
func Decoration(r *Renderers, name string) {
	r.decorations[r.mustKnow(manifest.KindDecoration, name)] = true
}

// choiceTags returns the colours of the choices of input block b, from the
// first decoration in its decor that colours a chosen value (spec 20.5), or
// nil.
func (r *Renderers) choiceTags(b *halyard.Block, choices []choice) map[string]TagColor {
	if len(r.choiceColors) == 0 || len(b.Decor) == 0 {
		return nil
	}
	names := make([]string, 0, len(r.choiceColors))
	for n := range r.choiceColors {
		names = append(names, n)
	}
	caps, err := manifest.NewCaps(names...)
	if err != nil {
		return nil
	}
	for _, d := range page.DecorFor(r.cat, caps, manifest.KindBlock, b.Type, b.Decor) {
		return r.tagsOf(d, choices)
	}
	return nil
}

// tagsOf asks the colour hook of decoration d about each choice, so a pick
// redraws without a new page. Colours that are not "#rrggbb" are dropped. A
// hook that panics colours nothing: a decoration never carries information
// (spec 20).
func (r *Renderers) tagsOf(d page.Decorated, choices []choice) (out map[string]TagColor) {
	defer func() {
		if p := recover(); p != nil {
			out = nil
			r.log.Error("choice colour panicked", "type", Line(d.Name))
		}
	}()
	color := r.choiceColors[d.Name]
	for _, c := range choices {
		t, ok := color(d.Props, c.Value)
		if ok && swatchColor.MatchString(t.Foreground) && swatchColor.MatchString(t.Background) {
			if out == nil {
				out = map[string]TagColor{}
			}
			out[c.Value] = t
		}
	}
	return out
}

// Placement is where a region type draws (spec 10.2).
type Placement string

// Placements of a region type: left of the main screen, or right of it.
const (
	Leading  Placement = "leading"
	Trailing Placement = "trailing"
	// Overlay regions show beside the left column while their region stack
	// holds a page. A terminal cannot draw over the screen, so the main
	// screen narrows (spec 10.2).
	Overlay Placement = "overlay"
)

type regionReg struct {
	place     Placement
	rule      string
	pages     int
	transient bool
}

// RegionOption sets an option of a region type for [Region].
type RegionOption func(*regionReg)

// RegionPages says how many top pages of the region stack the type shows,
// 1 or 2 (spec 10.2.3). A terminal has no room for 2, so it draws the top
// page. It panics on another number.
func RegionPages(n int) RegionOption {
	if n != 1 && n != 2 {
		panic(fmt.Sprintf("tui: region pages %d: must be 1 or 2", n))
	}
	return func(r *regionReg) { r.pages = n }
}

// Transient makes regions of the type close when the screen changes
// (spec 10.2.4).
func Transient() RegionOption {
	return func(r *regionReg) { r.transient = true }
}

// Region draws regions of type name at place. rule is the type's
// navigation rule, [halyard.RegionPush] or [halyard.RegionReset]. Only
// registered region types are listed in caps; none is registered by
// default. It panics on an unknown place or rule.
func Region(r *Renderers, name string, place Placement, rule string, opts ...RegionOption) {
	if place != Leading && place != Trailing && place != Overlay || rule != shell.RegionPush && rule != shell.RegionReset {
		panic(fmt.Sprintf("tui: region %s: bad placement or rule", name))
	}
	reg := regionReg{place: place, rule: rule, pages: 1}
	for _, o := range opts {
		o(&reg)
	}
	r.regions[r.mustKnow(manifest.KindRegion, name)] = reg
}

// Remove stops drawing type name, so it is no longer claimed. The server
// then sends its baseline fallback. Baseline types cannot be removed.
func (r *Renderers) Remove(name string) {
	n := name
	delete(r.blocks, n)
	delete(r.passages, n)
	delete(r.headings, n)
	delete(r.controls, n)
	delete(r.markup, n)
	delete(r.links, n)
	delete(r.enters, n)
	delete(r.lenses, n)
	delete(r.regions, n)
	delete(r.choiceColors, n)
	delete(r.decorations, n)
	delete(r.actions, n)
}

// SetLogger sets where unsupported types are reported. The default
// discards. Reports hold type names only, never pages or values.
func (r *Renderers) SetLogger(l *slog.Logger) { r.log = l }

// Caps returns the registered types, decorations, lenses, region types and
// action kinds, plus
// [halyard.EditCap] (the session applies edit frames), and the core
// features the app supports: bulk actions, uploads and navigation.
func (r *Renderers) Caps() manifest.Caps {
	names := []string{halyard.EditCap, halyard.ManyCap, halyard.UploadCap, halyard.NavCap}
	for n := range r.lenses {
		names = append(names, n)
	}
	for n := range r.regions {
		names = append(names, n)
	}
	for n := range r.blocks {
		names = append(names, n)
	}
	for n := range r.markup {
		names = append(names, n)
	}
	for n := range r.links {
		names = append(names, n)
	}
	for n := range r.choiceColors {
		names = append(names, n)
	}
	for n := range r.decorations {
		names = append(names, n)
	}
	for n := range r.actions {
		names = append(names, n)
	}
	c, err := manifest.NewCaps(names...)
	if err != nil {
		panic(fmt.Sprintf("tui: caps: %v", err))
	}
	return c
}

// PropTypes gives the prop types of registered block types, for optimistic
// set.
func (r *Renderers) PropTypes(blockType string) (map[string]string, bool) {
	return r.cat.PropTypes(blockType)
}

// Catalog returns the catalog of registered vocabularies.
func (r *Renderers) Catalog() *manifest.Catalog { return r.cat }

// block draws b. A panic in a renderer is recovered and the block shows as
// unsupported.
func (r *Renderers) block(b *halyard.Block, width int, selected bool) string {
	return r.blockTitled(b, width, selected, false)
}

// blockTitled draws b; titled is [Item.Titled].
func (r *Renderers) blockTitled(b *halyard.Block, width int, selected, titled bool) (out string) {
	view, ok := r.blocks[b.Type]
	if ok {
		func() {
			defer func() {
				if p := recover(); p != nil {
					ok = false
					r.log.Error("renderer panicked", "type", Line(b.Type))
				}
			}()
			out, ok = view(r, b, width, selected, titled)
		}()
	}
	if !ok {
		r.log.Warn("unsupported block", "type", Line(b.Type))
		return unsupported(Line(b.Type), b.Label, width)
	}
	return out
}

func (r *Renderers) markupHeader(m *halyard.Markup, width, depth int) string {
	if view, ok := r.markup[m.Kind]; ok {
		return view(MarkupItem{Markup: m, Width: width, Depth: depth})
	}
	if m.Kind == baseline.TypeSectionV1 || m.Kind == baseline.TypeFormV1 {
		return Styles.Section.Render(m.Name())
	}
	r.log.Warn("unsupported markup", "kind", Line(m.Kind))
	return unsupported(Line(m.Kind), m.Name(), width)
}

func (r *Renderers) link(l *halyard.Link, from, to string, width int) string {
	return r.linkItem(LinkItem{Link: l, From: from, To: to, Width: width})
}

func (r *Renderers) linkItem(it LinkItem) string {
	l, from, to := it.Link, it.From, it.To
	if view, ok := r.links[l.Kind]; ok {
		return view(it)
	}
	if it.OnBlock {
		return ""
	}
	if l.Kind == baseline.TypeRelatedV1 {
		return Styles.Dim.Render(l.Name()+": ") + from + " → " + to
	}
	r.log.Warn("unsupported link", "kind", Line(l.Kind))
	return Styles.Dim.Render("! "+Line(l.Kind)+": ") + from + " → " + to
}
