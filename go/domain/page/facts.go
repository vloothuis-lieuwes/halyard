package page

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
)

// Problem codes of facts besides those of tolerant decoding (spec 19).
const (
	// CodeCut: the list had more than halyard.MaxFacts entries, or a label
	// or value was cut to halyard.MaxFactText code points.
	CodeCut = "cut"
	// CodeBudget: the facts are over the server budget (spec 17). They are
	// still shown.
	CodeBudget = "budget"
)

// Facts returns the facts a client shows for p, in order, and the problems
// it reports (spec 2.2, 19). Problems are sorted by path, then code. A
// client keeps the first halyard.MaxFacts entries of the list. It decodes
// each against the baseline struct fact and drops one that does not decode
// or whose cleaned value is empty or whitespace only. An unknown tone reads
// as neutral. An action that names no action of p with scope level page
// reads as empty. Labels and values are cleaned and cut
// (halyard.CleanFactText). Kept facts over the server budget are shown and
// reported; the budget counts kept facts only.
func Facts(p *halyard.Page) ([]halyard.Fact, []manifest.Problem) {
	if p == nil || len(p.Facts) == 0 {
		return nil, nil
	}
	pageActions := map[string]bool{}
	for i := range p.Actions {
		if p.Actions[i].Scope.Level == halyard.LevelPage {
			pageActions[p.Actions[i].ID] = true
		}
	}
	var out []halyard.Fact
	probs := []manifest.Problem{}
	add := func(path, code string) { probs = append(probs, manifest.Problem{Path: path, Code: code}) }
	entries := p.Facts
	if len(entries) > halyard.MaxFacts {
		add("/facts", CodeCut)
		entries = entries[:halyard.MaxFacts]
	}
	text := 0
	for i, f := range entries {
		base := "/facts/" + strconv.Itoa(i)
		r := decodeFact(f)
		for _, pr := range r.Problems {
			add(base+pr.Path, pr.Code)
		}
		if !r.OK {
			continue
		}
		d := halyard.Fact{
			Label:    manifest.String(r.Value["label"]),
			Value:    manifest.String(r.Value["value"]),
			Kind:     manifest.String(r.Value["kind"]),
			Raw:      manifest.String(r.Value["raw"]),
			Currency: manifest.String(r.Value["currency"]),
			Tone:     halyard.Tone(manifest.String(r.Value["tone"])),
			Action:   manifest.String(r.Value["action"]),
		}
		value, valueCut := halyard.CleanFactText(d.Value)
		if strings.TrimFunc(value, unicode.IsSpace) == "" {
			add(base+"/value", manifest.CodeValue)
			continue
		}
		text += utf8.RuneCountInString(d.Label) + utf8.RuneCountInString(d.Value)
		if d.Action != "" && !pageActions[d.Action] {
			add(base+"/action", manifest.CodeValue)
			d.Action = ""
		}
		var cut bool
		if d.Label, cut = halyard.CleanFactText(d.Label); cut {
			add(base+"/label", CodeCut)
		}
		if d.Value = value; valueCut {
			add(base+"/value", CodeCut)
		}
		out = append(out, d)
	}
	if len(out) > halyard.FactsBudget || text > halyard.FactsBudgetText {
		add("/facts", CodeBudget)
	}
	slices.SortStableFunc(probs, func(a, b manifest.Problem) int {
		return cmp.Or(cmp.Compare(a.Path, b.Path), cmp.Compare(a.Code, b.Code))
	})
	return out, probs
}

func decodeFact(f halyard.Fact) manifest.Result {
	var v any
	b := f.Source()
	if b == nil {
		b, _ = json.Marshal(f)
	}
	_ = json.Unmarshal(b, &v)
	r, _ := manifest.Baseline().DecodeStruct("fact", v)
	return r
}
