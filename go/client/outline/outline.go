package outline

import (
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// Outline renders the page's canonical outline over the baseline (spec 13).
func Outline(p *halyard.Page) (string, error) {
	root, err := page.Tree(p)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	writeNodes(&sb, root, 0)
	writeLinks(&sb, p)
	facts, _ := page.Facts(p)
	for _, f := range facts {
		sb.WriteString("fact " + f.Label + ": " + f.Value + "\n")
	}
	for _, w := range p.Warnings {
		sb.WriteString("warning " + w.Code + ": " + w.Detail + "\n")
	}
	return sb.String(), nil
}

func writeNodes(sb *strings.Builder, n *page.Node, depth int) {
	ind := strings.Repeat("  ", depth)
	for _, c := range n.Children {
		if c.Markup == nil {
			writeBlock(sb, c.Block, ind)
			continue
		}
		if c.Markup.Layout() {
			writeNodes(sb, c, depth)
			continue
		}
		if c.Markup.Kind == baseline.TypeSectionV1 || c.Markup.Kind == baseline.TypeFormV1 {
			sb.WriteString(ind + "# " + c.Markup.Name() + "\n")
		} else {
			sb.WriteString(ind + "# ! " + c.Markup.Kind + ": " + c.Markup.Name() + "\n")
		}
		writeNodes(sb, c, depth+1)
	}
}

func writeBlock(sb *strings.Builder, b *halyard.Block, ind string) {
	if b.Type == baseline.TypeInputV1 {
		in, _, ok := baseline.DecodeInputV1(b.Props)
		if !ok {
			sb.WriteString(ind + "- ! " + b.Type + ": " + outlineName(b) + "\n")
			return
		}
		line := ind + "- " + outlineName(b)
		if vs := action.InputPairs(in); len(vs) > 0 {
			line += ": " + strings.Join(vs, ", ")
		}
		sb.WriteString(line + "\n")
		return
	}
	var e baseline.EntryV1
	ok := (b.Type == baseline.TypeEntryV1)
	if ok {
		e, _, ok = baseline.DecodeEntryV1(b.Props)
	}
	if !ok {
		sb.WriteString(ind + "- ! " + b.Type + ": " + outlineName(b) + "\n")
		return
	}
	sb.WriteString(ind + "- " + outlineName(b) + "\n")
	for _, f := range e.Fields {
		if f.Value != "" {
			sb.WriteString(ind + "  " + f.Label + ": " + f.Value + "\n")
		}
	}
	if e.Text != "" {
		sb.WriteString(ind + "  > " + e.Text + "\n")
	}
}

func writeLinks(sb *strings.Builder, p *halyard.Page) {
	names := map[string]string{}
	for i := range p.Blocks {
		names[p.Blocks[i].ID] = outlineName(&p.Blocks[i])
	}
	for i := range p.Links {
		l := &p.Links[i]
		from, ok1 := names[l.From]
		to, ok2 := names[l.To]
		if !ok1 || !ok2 {
			continue
		}
		head := "link " + l.Name()
		if !(l.Kind == baseline.TypeRelatedV1) {
			head = "link ! " + l.Kind
		}
		sb.WriteString(head + ": " + from + " -> " + to + "\n")
	}
}

// outlineName is a block's label in the outline text: its label, or its id
// when the label is empty. Only the outline does this; it is for tests,
// agents and developer tools, never shown to the user (spec 3, 13).
func outlineName(b *halyard.Block) string {
	if b.Label != "" {
		return b.Label
	}
	return b.ID
}
