package vectors

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"testing"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/client/input"
	"github.com/vloothuis-lieuwes/halyard/go/client/outline"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/client/shell"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
	"github.com/vloothuis-lieuwes/halyard/go/server/fit"
)

type vectorFile struct {
	Name  string            `json:"name"`
	Cases []json.RawMessage `json:"cases"`
}

type vectorCase struct {
	Name      string               `json:"name"`
	Op        string               `json:"op"`
	Page      *halyard.Page        `json:"page"`
	New       *halyard.Page        `json:"new"`
	Frame     *halyard.Frame       `json:"frame"`
	Edit      bool                 `json:"edit"`
	Same      bool                 `json:"same"`
	ID        string               `json:"id"`
	Field     string               `json:"field"`
	Action    actionField          `json:"action"`
	Subject   string               `json:"subject"`
	Status    int                  `json:"status"`
	Target    string               `json:"target"`
	Value     string               `json:"value"`
	Submit    *halyard.Submit      `json:"submit"`
	Pending   []halyard.Submit     `json:"pending"`
	Answers   []session.OwnAnswer  `json:"answers"`
	Chunks    []string             `json:"chunks"`
	Manifests []json.RawMessage    `json:"manifests"`
	Kind      string               `json:"kind"`
	Raw       string               `json:"raw"`
	Currency  string               `json:"currency"`
	Type      string               `json:"type"`
	Props     any                  `json:"props"`
	Caps      string               `json:"caps"`
	Names     []string             `json:"names"`
	Decor     []halyard.Decoration `json:"decor"`
	Stack     []halyard.Screen     `json:"stack"`
	Nav       halyard.Nav          `json:"nav"`
	Home      string               `json:"home"`
	Item      json.RawMessage      `json:"item"`
	Values    map[string]any       `json:"values"`
	// Op commit: the kept input's name, its value and its effective value.
	Input     string             `json:"input"`
	Kept      any                `json:"kept"`
	Effective any                `json:"effective"`
	Path      string             `json:"path"`
	Shell     *halyard.Shell     `json:"shell"`
	Source    string             `json:"source"`
	IDs       []string           `json:"ids"`
	Text      string             `json:"text"`
	Create    []baseline.Create  `json:"create"`
	Suggest   []baseline.Suggest `json:"suggest"`
	Caret     int                `json:"caret"`
	Strict    bool               `json:"strict"`
	ChunksB64 []string           `json:"chunks_b64"`
	Gen       scaleGen           `json:"gen"`
	Small     scaleGen           `json:"small"`
	Run       []string           `json:"run"`
	Ratio     float64            `json:"ratio"`
	Regions   []halyard.Region   `json:"regions"`
	Stacks    shell.RegionStacks `json:"stacks"`
	From      *string            `json:"from"`
	FromDepth *int               `json:"from_depth"`
	To        string             `json:"to"`
	Open      *halyard.Action    `json:"open"`
	Task      bool               `json:"task"`
	Rule      *string            `json:"rule"`
	Before    []halyard.Region   `json:"before"`
	After     []halyard.Region   `json:"after"`
	Profiles  [][]string         `json:"profiles"`
	Posted    []string           `json:"posted"`
	Expect    json.RawMessage    `json:"expect"`
}

// actionField is the case member action: an action id, or a whole action
// for ops menu_open and menu_stack.
type actionField struct {
	ID  string
	Obj *halyard.Action
}

func (f *actionField) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, &f.ID) == nil {
		return nil
	}
	f.Obj = &halyard.Action{}
	return json.Unmarshal(b, f.Obj)
}

func (c *vectorCase) catalog(t *testing.T) *manifest.Catalog {
	t.Helper()
	var ms []*manifest.Manifest
	for _, raw := range c.Manifests {
		m, err := manifest.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		ms = append(ms, m)
	}
	cat, err := manifest.NewCatalog(ms...)
	if err != nil {
		t.Fatal(err)
	}
	return cat
}

func TestVectors(t *testing.T) {
	files, err := filepath.Glob("../../spec/vectors/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no vectors: %v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var vf vectorFile
		if err := json.Unmarshal(raw, &vf); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, rc := range vf.Cases {
			var c vectorCase
			if err := json.Unmarshal(rc, &c); err != nil {
				t.Fatalf("%s: %v", f, err)
			}
			t.Run(vf.Name+"/"+c.Name, func(t *testing.T) { runCase(t, &c) })
		}
	}
}

func runCase(t *testing.T, c *vectorCase) {
	t.Helper()
	var got any
	switch c.Op {
	case "tree":
		root, err := page.Tree(c.Page)
		if err != nil {
			t.Fatal(err)
		}
		got = treeJSON(root)
	case "validate":
		err := page.Validate(c.Page)
		var inv *page.InvalidPage
		switch {
		case err == nil:
			got = nil
		case errors.As(err, &inv):
			got = inv.Code
		default:
			t.Fatal(err)
		}
	case "outline":
		s, err := outline.Outline(c.Page)
		if err != nil {
			t.Fatal(err)
		}
		got = s
	case "facts":
		facts, probs := page.Facts(c.Page)
		out := []map[string]any{}
		for _, f := range facts {
			out = append(out, map[string]any{"label": f.Label, "value": f.Value, "kind": f.Kind, "raw": f.Raw,
				"currency": f.Currency, "tone": f.Tone, "action": f.Action})
		}
		if probs == nil {
			probs = []manifest.Problem{}
		}
		got = map[string]any{"facts": out, "problems": probs}
	case "marks":
		got = []halyard.Mark{}
		for i := range c.Page.Blocks {
			if c.Page.Blocks[i].ID == c.ID {
				got = append([]halyard.Mark{}, halyard.Marks(&c.Page.Blocks[i])...)
			}
		}
	case "page_actions", "markup_actions", "block_actions", "mark_actions", "field_actions", "drop_targets", "preconditions":
		got = runActions(t, c)
	case "fill":
		r := mustResolver(t, c.Page)
		a := findAction(t, c.Page, c.Action.ID)
		if s, ok := r.Fill(a, c.Subject, c.Target); ok {
			got = s
		}
	case "query":
		r := mustResolver(t, c.Page)
		s, err := r.Query(findAction(t, c.Page, c.Action.ID), c.Values)
		switch {
		case err == nil:
			got = s
		case errors.Is(err, action.ErrRequired):
			got = "required"
		case errors.Is(err, action.ErrTooLong):
			got = "too_long"
		case !errors.Is(err, action.ErrNotOffered):
			t.Fatal(err)
		}
	case "commit":
		r := mustResolver(t, c.Page)
		a := r.AutosaveAction(c.ID)
		if a == nil {
			break
		}
		values, pre, err := r.ChangeSubmit(a, c.ID, c.Input, c.Kept, c.Effective)
		switch {
		case err == nil:
			if pre == nil {
				pre = map[string]string{}
			}
			got = map[string]any{"action": a.ID, "values": values, "preconditions": pre}
		case errors.Is(err, action.ErrRequired):
			got = "required"
		case errors.Is(err, action.ErrUnchanged):
			got = "unchanged"
		case !errors.Is(err, action.ErrNotOffered):
			t.Fatal(err)
		}
	case "form_actions":
		ids := []string{}
		for _, a := range mustResolver(t, c.Page).FormActions(c.ID) {
			ids = append(ids, a.ID)
		}
		got = ids
	case "form_enter":
		if a := mustResolver(t, c.Page).EnterAction(c.ID); a != nil {
			got = a.ID
		}
	case "form_inputs":
		ids := []string{}
		for _, b := range mustResolver(t, c.Page).FormInputs(c.ID) {
			ids = append(ids, b.ID)
		}
		got = ids
	case "parse_query":
		pairs := [][2]string{}
		got = append(pairs, action.ParseQuery(c.Path)...)
	case "apply_frame":
		p, err := frame.ApplyFrame(c.Page, c.Frame)
		switch {
		case errors.Is(err, frame.ErrReload):
			got = "reload"
		case errors.Is(err, frame.ErrGone):
			got = "gone"
		case err != nil:
			t.Fatal(err)
		default:
			got = p
		}
	case "diff":
		f := frame.Diff(c.Page, c.New)
		if c.Edit {
			f = frame.DiffEdit(c.Page, c.New)
		}
		if f.Page == nil {
			p, err := frame.ApplyFrame(c.Page, f)
			if err != nil || !vectorEqual(p, c.New) {
				t.Errorf("applying the diff does not give the new page: %v", err)
			}
		}
		got = diffJSON(f)
	case "move":
		p, err := session.OptimisticMove(c.Page, c.ID, c.Target)
		if err != nil {
			t.Fatal(err)
		}
		got = p
	case "set":
		p, err := session.OptimisticSet(c.Page, c.catalog(t).PropTypes, c.ID, c.Field, c.Value)
		if err != nil {
			t.Fatal(err)
		}
		got = p
	case "flatten":
		root, err := page.Tree(c.Page)
		if err != nil {
			t.Fatal(err)
		}
		p := page.Clone(c.Page)
		p.Blocks, p.Markup = page.Flatten(root)
		got = p
	case "optimistic":
		if p, ok := session.Optimistic(c.Page, c.Submit, c.catalog(t).PropTypes); ok {
			got = p
		}
	case "display":
		got = session.Display(c.Page, c.Pending, c.catalog(t).PropTypes)
	case "refresh_preconditions":
		got = session.RefreshPreconditions(c.Submit, c.Answers)
	case "field_raw":
		v, ok, err := input.ParseRaw(c.Kind, c.Raw, c.Currency)
		switch {
		case err != nil:
			got = "malformed"
		case ok:
			got = v
		}
	case "decode":
		if r, ok := c.catalog(t).Decode(manifest.Kind(c.Kind), c.Type, c.Props); ok {
			got = r
		}
	case "caps":
		if caps, err := manifest.ParseCaps(c.Caps); err == nil {
			got = caps.Names()
		}
	case "decor":
		caps, err := manifest.ParseCaps(c.Caps)
		if err != nil {
			t.Fatal(err)
		}
		ds := page.DecorFor(c.catalog(t), caps, manifest.Kind(c.Kind), c.Type, c.Decor)
		got = append([]page.Decorated{}, ds...)
	case "format_caps":
		got = manifest.FormatCaps(c.Names)
	case "caps_hash":
		got = manifest.CapsHash(c.Names)
	case "caps_value":
		if v, err := manifest.ParseCapsValue(c.Caps); err == nil {
			if v.Token != "" {
				got = map[string]any{"kind": "token", "token": v.Token}
			} else {
				got = map[string]any{"kind": "list", "names": v.List.Names()}
			}
		}
	case "caps_snap":
		var profiles []manifest.Caps
		for _, p := range c.Profiles {
			profiles = append(profiles, mustCaps(t, p))
		}
		got = manifest.SnapCaps(profiles, mustCaps(t, c.Posted))
	case "sse":
		got = decodeChunks(t, c.Chunks)
	case "pair":
		out := [][2]string{}
		out = append(out, page.Pair(c.Page, c.New, c.Same)...)
		got = out
	case "sse_bytes":
		chunks := make([]string, len(c.ChunksB64))
		for i, b := range c.ChunksB64 {
			raw, err := base64.StdEncoding.DecodeString(b)
			if err != nil {
				t.Fatal(err)
			}
			chunks[i] = string(raw)
		}
		got = decodeChunks(t, chunks)
	case "scale":
		runScale(t, c)
		return
	case "stream_status":
		got = client.StreamStatus(c.Status)
	case "fill_until":
		r := mustResolver(t, c.Page)
		a := findAction(t, c.Page, c.Action.ID)
		if s, ok := r.FillUntil(a, c.Subject, c.Target); ok {
			got = s
		}
	case "navigate":
		got = shell.Navigate(c.Stack, c.Nav, c.Home)
	case "screens":
		got = append([]halyard.Screen{}, c.Submit.Screens()...)
	case "nav_fallback_outcome":
		var o halyard.Outcome
		if err := json.Unmarshal(c.Item, &o); err != nil {
			t.Fatal(err)
		}
		got = fit.NavFallbackOutcome(&o)
	case "nav_fallback_action":
		var a halyard.Action
		if err := json.Unmarshal(c.Item, &a); err != nil {
			t.Fatal(err)
		}
		got = fit.NavFallbackAction(&a)
	case "prefetch_paths":
		r, err := action.NewResolver(c.Page)
		if err != nil {
			t.Fatal(err)
		}
		got = r.PrefetchPaths()
	case "regions_of":
		got = shell.RegionsOf(c.Page, c.Shell)
	case "region_open":
		from := ""
		if c.From != nil {
			from = *c.From
		}
		depth := len(c.Stacks[from]) - 1
		if c.FromDepth != nil {
			depth = *c.FromDepth
		}
		if s, ok := shell.RegionOpenAt(c.Regions, c.Stacks, from, depth, c.Open); ok {
			got = s
		}
	case "region_in_place":
		depth := len(c.Stacks[*c.From]) - 1
		if c.FromDepth != nil {
			depth = *c.FromDepth
		}
		if s, ok := shell.RegionInPlace(c.Regions, c.Stacks, *c.From, depth, c.To); ok {
			got = s
		}
	case "menu_open":
		if s, ok := shell.MenuOpen(c.Regions, c.Stacks, c.Path, c.Action.Obj, c.Task); ok {
			got = s
		}
	case "menu_stack":
		got = shell.MenuStack(c.Stack, c.Path, c.Action.Obj)
	case "region_navigate":
		rule := ""
		if c.Rule != nil {
			rule = *c.Rule
		}
		stack, closeTop := shell.RegionNavigate(rule, c.Stack, c.Nav)
		got = map[string]any{"stack": stack, "close": closeTop}
	case "region_keep":
		got = shell.RegionKeep(c.Before, c.After, c.Stacks)
	case "caps_fallback", "caps_fallback_shell":
		caps, err := manifest.ParseCaps(c.Caps)
		if err != nil {
			t.Fatal(err)
		}
		if c.Op == "caps_fallback" {
			got = fit.CapsFallbackPage(c.Page, caps)
		} else {
			got = fit.CapsFallbackShell(c.Shell, caps)
		}
	case "menu_entries":
		got = mustResolver(t, c.Page).MenuEntries()
	case "menu_main":
		ids := []string{}
		for _, e := range mustResolver(t, c.Page).MainEntries() {
			ids = append(ids, e.ID)
		}
		got = ids
	case "menu_keys":
		got = mustResolver(t, c.Page).MenuKeys()
	case "current_entry":
		es := mustResolver(t, c.Page).MenuEntries()
		if i := shell.CurrentEntry(es, c.Path); i >= 0 {
			got = es[i].ID
		}
	case "menu_too_many_main":
		got = mustResolver(t, c.Page).TooManyMain()
	case "menu_of":
		if m := shell.MenuOf(c.Shell, c.Page); m != "" {
			got = m
		}
	case "relation_path":
		if s, ok := action.RelationPath(c.Source, c.Text); ok {
			got = s
		}
	case "create_entries":
		got = input.CreateEntries(c.Create, c.Text)
	case "suggest_entries":
		got = input.SuggestEntries(c.Suggest)
	case "suggest_query":
		if q, ok := input.QueryBefore(input.SuggestEntries(c.Suggest), c.Text, c.Caret); ok {
			got = q
		}
	case "suggest_choices":
		got = input.SuggestChoices(c.Page)
	case "search_path":
		if s, ok := shell.SearchPath(c.Shell, c.Text); ok {
			got = s
		}
	case "search_results":
		got = mustResolver(t, c.Page).SearchResults()
	case "check":
		t.Skip("run by package server")
	case "select_key":
		if key, ok := mustResolver(t, c.Page).SelectKey(c.ID); ok {
			got = key
		}
	case "bulk_actions":
		out := []map[string]any{}
		for _, a := range mustResolver(t, c.Page).BulkActions(c.IDs) {
			out = append(out, map[string]any{"action": a.Action.ID, "subjects": a.Subjects})
		}
		got = out
	case "drop_zones":
		out := []map[string]any{}
		for _, z := range mustResolver(t, c.Page).DropZones(c.Action.ID, c.IDs) {
			out = append(out, map[string]any{"target": z.Target, "subjects": z.Subjects})
		}
		got = out
	case "fallback":
		caps, err := manifest.ParseCaps(c.Caps)
		if err != nil {
			t.Fatal(err)
		}
		fb := &fit.Fallback{Catalog: c.catalog(t), Strict: c.Strict}
		if p, err := fb.Page(t.Context(), caps, c.Page); err != nil {
			got = "error"
		} else {
			got = p
		}
	default:
		t.Fatalf("unknown op %q", c.Op)
	}
	assertJSON(t, got, c.Expect)
}

func runActions(t *testing.T, c *vectorCase) any {
	t.Helper()
	caps, err := manifest.ParseCaps(c.Caps)
	if err != nil {
		t.Fatal(err)
	}
	r := mustResolver(t, c.Page).WithKinds(action.Kinds{Catalog: c.catalog(t), Caps: caps})
	var acts []*halyard.Action
	switch c.Op {
	case "page_actions":
		acts = r.PageActions()
	case "markup_actions":
		acts = r.MarkupActions(c.ID)
	case "block_actions":
		acts = r.BlockActions(c.ID)
	case "mark_actions":
		acts = r.MarkActions(c.ID)
	case "field_actions":
		acts = r.FieldActions(c.ID, c.Field)
	case "drop_targets":
		return orEmpty(r.DropTargets(c.Action.ID, c.ID))
	case "preconditions":
		pre := r.Preconditions(findAction(t, c.Page, c.Action.ID), c.ID)
		if pre == nil {
			pre = map[string]string{}
		}
		return pre
	}
	ids := []string{}
	for _, a := range acts {
		ids = append(ids, a.ID)
	}
	return ids
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func mustResolver(t *testing.T, p *halyard.Page) *action.Resolver {
	t.Helper()
	r, err := action.NewResolver(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func findAction(t *testing.T, p *halyard.Page, id string) *halyard.Action {
	t.Helper()
	for i := range p.Actions {
		if p.Actions[i].ID == id {
			return &p.Actions[i]
		}
	}
	t.Fatalf("no action %s", id)
	return nil
}

func treeJSON(n *page.Node) []any {
	out := []any{}
	for _, c := range n.Children {
		if c.Block != nil {
			out = append(out, c.Block.ID)
			continue
		}
		out = append(out, map[string]any{"m": c.Markup.ID, "c": treeJSON(c)})
	}
	return out
}

func diffJSON(f *halyard.Frame) any {
	if f.Page != nil {
		return map[string]any{"kind": "page"}
	}
	if f.Edit != nil {
		blocks, markup, classes := []string{}, []string{}, slices.Sorted(maps.Keys(f.Edit.Classes))
		for _, b := range f.Edit.Blocks {
			blocks = append(blocks, b.ID)
		}
		for _, m := range f.Edit.Markup {
			markup = append(markup, m.ID)
		}
		ops := f.Edit.Ops
		if ops == nil {
			ops = []halyard.Op{}
		}
		return map[string]any{"kind": "edit", "ops": ops, "blocks": blocks, "markup": markup, "classes": append([]string{}, classes...)}
	}
	blocks, markup, classes := []string{}, []string{}, []string{}
	for _, b := range f.Patch.Blocks {
		blocks = append(blocks, b.ID)
	}
	for _, m := range f.Patch.Markup {
		markup = append(markup, m.ID)
	}
	for k := range f.Patch.Classes {
		classes = append(classes, k)
	}
	sort.Strings(classes)
	return map[string]any{"kind": "patch", "blocks": blocks, "markup": markup, "classes": classes}
}

func assertJSON(t *testing.T, got any, want json.RawMessage) {
	t.Helper()
	gb, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var g, w any
	_ = json.Unmarshal(gb, &g)
	if err := json.Unmarshal(want, &w); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g, w) {
		wb, _ := json.MarshalIndent(w, "", " ")
		gi, _ := json.MarshalIndent(g, "", " ")
		t.Errorf("got:\n%s\nwant:\n%s", gi, wb)
	}
}

type chunkReader struct{ chunks []string }

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	r.chunks[0] = r.chunks[0][n:]
	if r.chunks[0] == "" {
		r.chunks = r.chunks[1:]
	}
	return n, nil
}

func decodeChunks(t *testing.T, chunks []string) []*halyard.Frame {
	t.Helper()
	d := client.NewSSEDecoder(&chunkReader{append([]string(nil), chunks...)})
	out := []*halyard.Frame{}
	for {
		f, err := d.Next()
		if errors.Is(err, io.EOF) {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
}

func mustCaps(t *testing.T, names []string) manifest.Caps {
	t.Helper()
	c, err := manifest.NewCaps(names...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
