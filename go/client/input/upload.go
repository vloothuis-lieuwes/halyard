package input

import (
	"slices"
	"strings"
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// CreateEntry is a create control of a relation input: its label and the
// path it opens (spec 6.5.2).
type CreateEntry struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// CreateEntries returns the create controls of a relation input for the
// search text (spec 6.5.2): each entry's To with the text as q, built as
// for source. Entries with an empty label or a path the client may not
// follow are left out.
func CreateEntries(create []baseline.Create, text string) []CreateEntry {
	out := []CreateEntry{}
	for _, c := range create {
		if c.Label == "" {
			continue
		}
		if p, ok := action.RelationPath(c.To, text); ok {
			out = append(out, CreateEntry{Label: c.Label, Path: p})
		}
	}
	return out
}

// SuggestEntries returns the entries of a Markdown input's suggest that a
// client uses (spec 6.5.2): an ASCII punctuation trigger, once, and a
// usable source.
func SuggestEntries(suggest []baseline.Suggest) []baseline.Suggest {
	out := []baseline.Suggest{}
	for _, e := range suggest {
		if !suggestTrigger(e.Trigger) || slices.ContainsFunc(out, func(o baseline.Suggest) bool { return o.Trigger == e.Trigger }) {
			continue
		}
		if _, ok := action.RelationPath(e.Source, ""); !ok {
			continue
		}
		out = append(out, baseline.Suggest{Trigger: e.Trigger, Source: e.Source})
	}
	return out
}

func suggestTrigger(t string) bool {
	if len(t) != 1 {
		return false
	}
	c := t[0]
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// MaxSuggestQuery is the longest query after a trigger, in code points
// (spec 6.5.2).
const MaxSuggestQuery = 64

// MaxSuggestInsert is the longest insert of a suggestion, in code points
// (spec 6.5.2).
const MaxSuggestInsert = 1024

// SuggestQuery is the query before the caret: its entry's trigger, the
// query, and the code point index of the trigger (spec 6.5.2).
type SuggestQuery struct {
	Trigger string `json:"trigger"`
	Query   string `json:"query"`
	Start   int    `json:"start"`
}

func suggestSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }

// QueryBefore returns the query before caret, which counts code points,
// in text (spec 6.5.2). entries are the ones SuggestEntries keeps.
func QueryBefore(entries []baseline.Suggest, text string, caret int) (SuggestQuery, bool) {
	cps := []rune(text)
	if caret < 1 || caret > len(cps) {
		return SuggestQuery{}, false
	}
	// The word before the caret starts at i; the trigger is its first
	// character.
	i := caret
	for i > 0 && !suggestSpace(cps[i-1]) {
		i--
		if caret-i > MaxSuggestQuery+1 {
			return SuggestQuery{}, false
		}
	}
	if i == caret {
		return SuggestQuery{}, false
	}
	for _, e := range entries {
		if e.Trigger == string(cps[i]) {
			return SuggestQuery{Trigger: e.Trigger, Query: string(cps[i+1 : caret]), Start: i}, true
		}
	}
	return SuggestQuery{}, false
}

// SuggestChoice is a suggestion: the block id, its label, and the text a
// pick inserts (spec 6.5.2).
type SuggestChoice struct {
	Value  string `json:"value"`
	Label  string `json:"label"`
	Insert string `json:"insert"`
}

// SuggestChoices returns the choices of a suggestion page (spec 6.5.2):
// blocks whose props hold a string insert, without control characters, of
// 1 to 1024 code points.
func SuggestChoices(p *halyard.Page) []SuggestChoice {
	out := []SuggestChoice{}
	for i := range p.Blocks {
		b := &p.Blocks[i]
		raw, ok := b.Props["insert"].(string)
		if !ok {
			continue
		}
		ins := strings.Map(func(r rune) rune {
			if r <= 0x1f || r >= 0x7f && r <= 0x9f {
				return -1
			}
			return r
		}, raw)
		// A block without a label is not offered: ids are never shown (spec 3).
		if n := utf8.RuneCountInString(ins); n == 0 || n > MaxSuggestInsert || b.Label == "" {
			continue
		}
		out = append(out, SuggestChoice{Value: b.ID, Label: b.Label, Insert: ins})
	}
	return out
}
