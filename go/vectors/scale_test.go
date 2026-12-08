package vectors

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client"
	"github.com/vloothuis-lieuwes/halyard/go/client/outline"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
	"github.com/vloothuis-lieuwes/halyard/go/domain/frame"
	"github.com/vloothuis-lieuwes/halyard/go/domain/page"
)

// scaleGen is a generated input of a scale vector (spec/vectors/README.md,
// "Scale").
type scaleGen struct {
	Kind   string `json:"kind"`
	N      int    `json:"n"`
	S      int    `json:"s"`
	K      int    `json:"k"`
	D      int    `json:"d"`
	Frames int    `json:"frames"`
	Chunk  int    `json:"chunk"`
	Pairs  int    `json:"pairs"`
}

// scaleInput is a built input: a page, stream chunks or a path.
type scaleInput struct {
	page   *halyard.Page
	chunks []string
	path   string
}

func scalePage(blocks int) *halyard.Page {
	p := &halyard.Page{Halyard: "2.1", Path: "/scale", Title: "Scale", Position: "1", Blocks: make([]halyard.Block, blocks)}
	for i := range p.Blocks {
		p.Blocks[i] = halyard.Block{ID: fmt.Sprint("b", i), Type: "halyard.entry@1", Label: fmt.Sprint("Item ", i)}
	}
	return p
}

func flatPage(n int) *halyard.Page {
	p := scalePage(n)
	p.Markup = []halyard.Markup{{ID: "s", Kind: "halyard.section@1", Label: "All", Start: "b0", End: fmt.Sprint("b", n-1)}}
	return p
}

func cut(text string, size int) []string {
	var out []string
	for len(text) > size {
		out = append(out, text[:size])
		text = text[size:]
	}
	return append(out, text)
}

func buildScale(t *testing.T, g scaleGen) scaleInput {
	t.Helper()
	switch g.Kind {
	case "flat":
		return scaleInput{page: flatPage(g.N)}
	case "sections":
		p := scalePage(g.S * g.K)
		for j := range g.S {
			p.Markup = append(p.Markup, halyard.Markup{ID: fmt.Sprint("s", j), Kind: "halyard.section@1", Label: fmt.Sprint("Section ", j),
				Start: fmt.Sprint("b", j*g.K), End: fmt.Sprint("b", j*g.K+g.K-1)})
		}
		return scaleInput{page: p}
	case "deep":
		p := scalePage(1)
		for j := range g.D {
			m := halyard.Markup{ID: fmt.Sprint("m", j), Kind: "halyard.section@1", Label: fmt.Sprint("Level ", j), Start: "b0", End: "b0"}
			if j > 0 {
				m.Parent = fmt.Sprint("m", j-1)
			}
			p.Markup = append(p.Markup, m)
		}
		return scaleInput{page: p}
	case "actions":
		p := flatPage(1)
		for i := range g.N {
			p.Actions = append(p.Actions, halyard.Action{ID: fmt.Sprint("a", i), Label: fmt.Sprint("Action ", i),
				Scope: halyard.Scope{Level: halyard.LevelPage}, Kind: halyard.KindSubmit})
		}
		return scaleInput{page: p}
	case "stream":
		var b strings.Builder
		for i := range g.Frames {
			fmt.Fprintf(&b, "event: frame\ndata: {\"position\": \"%d\", \"reload\": true}\n\n", i)
		}
		return scaleInput{chunks: cut(b.String(), g.Chunk)}
	case "bigframe":
		data, err := json.Marshal(halyard.Frame{Position: "1", Page: flatPage(g.N)})
		if err != nil {
			t.Fatal(err)
		}
		return scaleInput{chunks: cut("event: frame\ndata: "+string(data)+"\n\n", g.Chunk)}
	case "query":
		pairs := make([]string, g.Pairs)
		for i := range pairs {
			pairs[i] = fmt.Sprintf("a%d=v%d", i, i)
		}
		return scaleInput{path: "/b?" + strings.Join(pairs, "&")}
	}
	t.Fatalf("unknown generator %q", g.Kind)
	return scaleInput{}
}

func digest(s string) map[string]any {
	h := sha256.Sum256([]byte(s))
	return map[string]any{"sha256": hex.EncodeToString(h[:]), "bytes": len(s)}
}

// scaleTask runs one task and returns its result in the form of expect.
func scaleTask(in scaleInput, task string) (any, error) {
	p := in.page
	switch task {
	case "validate":
		err := page.Validate(p)
		var inv *page.InvalidPage
		if errors.As(err, &inv) {
			return inv.Code, nil
		}
		return nil, err
	case "outline":
		s, err := outline.Outline(p)
		return digest(s), err
	case "diff_patch":
		next := page.Clone(p)
		next.Position = "2"
		next.Blocks[len(next.Blocks)-1].Label = "Changed"
		return diffApplied(p, next, frame.Diff(p, next))
	case "diff_edit":
		next := page.Clone(p)
		next.Position = "2"
		last := len(next.Blocks) - 1
		first, moved, before := next.Blocks[0].ID, next.Blocks[last].ID, next.Blocks[last-1].ID
		next.Blocks = append([]halyard.Block{next.Blocks[last]}, next.Blocks[:last]...)
		for i := range next.Markup {
			m := &next.Markup[i]
			if m.Start == first {
				m.Start = moved
			}
			if m.End == moved {
				m.End = before
			}
		}
		return diffApplied(p, next, frame.DiffEdit(p, next))
	case "apply_reverse":
		ops := make([]halyard.Op, 0, len(p.Blocks))
		for i := 1; i < len(p.Blocks); i++ {
			ops = append(ops, halyard.Op{Op: halyard.OpMove, ID: fmt.Sprint("b", i), Into: "s"})
		}
		out, err := frame.ApplyFrame(p, &halyard.Frame{Position: "2", Base: "1", Edit: &halyard.Edit{Ops: ops}})
		if err != nil {
			return nil, err
		}
		s, err := outline.Outline(out)
		return digest(s), err
	case "sse":
		d := client.NewSSEDecoder(&chunkReader{slices.Clone(in.chunks)})
		count, last := 0, ""
		for {
			f, err := d.Next()
			if errors.Is(err, io.EOF) {
				return map[string]any{"count": count, "last": last}, nil
			}
			if err != nil {
				return nil, err
			}
			count, last = count+1, f.Position
		}
	case "parse_query":
		pairs := action.ParseQuery(in.path)
		if len(pairs) == 0 {
			return map[string]any{"count": 0}, nil
		}
		l := pairs[len(pairs)-1]
		return map[string]any{"count": len(pairs), "last": []string{l[0], l[1]}}, nil
	}
	return nil, fmt.Errorf("unknown task %q", task)
}

func diffApplied(old, next *halyard.Page, f *halyard.Frame) (any, error) {
	out, err := frame.ApplyFrame(old, f)
	if err != nil {
		return nil, err
	}
	if !vectorEqual(out, next) {
		return nil, errors.New("applying the diff does not give the new page")
	}
	d := diffJSON(f).(map[string]any)
	res := map[string]any{"kind": d["kind"]}
	if b, ok := d["blocks"]; ok && d["kind"] == "patch" {
		res["blocks"] = b
	}
	return res, nil
}

func runScale(t *testing.T, c *vectorCase) {
	if raceEnabled {
		t.Skip("scale vectors run without -race (CI has a separate step)")
	}
	var expect map[string]json.RawMessage
	if err := json.Unmarshal(c.Expect, &expect); err != nil {
		t.Fatal(err)
	}
	big, small := buildScale(t, c.Gen), buildScale(t, c.Small)
	for _, task := range c.Run {
		got, err := scaleTask(big, task)
		if err != nil {
			t.Fatalf("%s: %v", task, err)
		}
		compare(t, task, got, expect[task])
	}
	if c.Ratio == 0 {
		return
	}
	timeAll := func(in scaleInput) time.Duration {
		best := time.Duration(1<<63 - 1)
		for range 3 {
			start := time.Now()
			for _, task := range c.Run {
				if _, err := scaleTask(in, task); err != nil {
					t.Fatal(err)
				}
			}
			best = min(best, time.Since(start))
		}
		return best
	}
	timeAll(small) // warm-up
	ts, tb := timeAll(small), timeAll(big)
	t.Logf("small %v, big %v, ratio %.1f", ts, tb, float64(tb)/float64(ts))
	if tb >= 200*time.Millisecond && float64(tb) > c.Ratio*float64(ts) {
		t.Errorf("8 times the input took %.1f times as long (%v against %v), over %v: the work grows faster than linear",
			float64(tb)/float64(ts), tb, ts, c.Ratio)
	}
}

// compare checks got against the JSON want, as the vectors compare.
func compare(t *testing.T, what string, got any, want json.RawMessage) {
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
		t.Errorf("%s: got %s, want %s", what, gb, want)
	}
}
