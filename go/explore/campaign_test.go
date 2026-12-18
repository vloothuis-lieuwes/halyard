package explore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	h "github.com/vloothuis-lieuwes/halyard/go"
)

// This synthetic app deliberately has no network access or real user data.
// Each build changes exactly one behavior. Keep the control and mutants on
// identical seeds so the score cannot improve by moving the starting point.
func campaignApp(build string) Config {
	count := 0
	page := func(path string) *h.Page {
		if path == "/" {
			return pageAt(path, pageAction("open", h.KindOpen, "/item"), pageAction("help", h.KindOpen, "/help"))
		}
		if path == "/help" {
			return pageAt(path, pageAction("home", h.KindOpen, "/"))
		}
		return pageAt(path, pageAction("add", h.KindSubmit, ""), pageAction("remove", h.KindSubmit, ""), pageAction("home", h.KindOpen, "/"))
	}
	editor := fixture{page: page, submit: func(s *h.Submit) *h.Outcome {
		if s.Action == "add" && build != "lost" {
			count++
		}
		if s.Action == "remove" {
			count--
			if build == "double" {
				count--
			}
		}
		return &h.Outcome{Outcome: h.Stored}
	}}
	viewer := fixture{page: func(path string) *h.Page {
		if path != "/item" || build == "visible" {
			return page(path)
		}
		return pageAt(path, pageAction("home", h.KindOpen, "/"))
	}}
	c := config(editor)
	c.Clients = append(c.Clients, viewer)
	c.Write = true
	c.Roles = []RoleRule{{Actor: 1, Role: "viewer", Path: "/item", Action: "add", Hidden: true}}
	c.Reset = func(context.Context) error { count = 0; return nil }
	c.Properties = func() []Property {
		expected := 0
		return []Property{{Name: "count", Check: func(_ context.Context, e Event) error {
			switch e.Step.Action {
			case "add":
				expected++
			case "remove":
				expected--
			default:
				return ErrSkip
			}
			if count != expected {
				return ErrDifference
			}
			return nil
		}}}
	}
	return c
}

func TestWalkCampaign(t *testing.T) {
	// The fixed samples are deterministic. Review a new baseline per fault
	// when deliberately changing selection or the fixture.
	short := map[string][3]int{"adaptive": {8, 8, 8}, "family": {7, 5, 8}, "graph": {8, 8, 8}, "directed": {8, 7, 8}}
	long := map[string][3]int{"adaptive": {242, 246, 256}, "family": {185, 176, 243}, "graph": {247, 240, 256}, "directed": {238, 234, 256}}
	if os.Getenv("HALYARD_NIGHTLY") != "1" {
		runCampaign(t, 0, 8, short)
		return
	}
	t.Run("fixed", func(t *testing.T) { runCampaign(t, 0, 256, long) })
	day := os.Getenv("HALYARD_WALK_DATE")
	if day == "" {
		day = time.Now().UTC().Format(time.DateOnly)
	}
	date, err := time.Parse(time.DateOnly, day)
	if err != nil || date.Unix() <= 0 {
		t.Fatalf("invalid walk date %q", day)
	}
	t.Run("rotating", func(t *testing.T) {
		start := uint64(date.Unix()/86400) * 256
		t.Logf("HALYARD_WALK_DATE=%s seeds %d..%d", day, start, start+255)
		runCampaign(t, start, 256, nil)
	})
}

func runCampaign(t *testing.T, start uint64, runs int, floors map[string][3]int) {
	variants := []Mutation{{"lost", "property/count"}, {"double", "property/count"}, {"visible", "visibility/0 viewer /item add"}}
	for _, strategy := range []string{"family", "graph", "directed", "adaptive"} {
		t.Run(strategy, func(t *testing.T) {
			detected := map[string]int{}
			transitions := map[string]bool{}
			saved := map[string]bool{}
			for i := range runs {
				seed := start + uint64(i)
				results, err := Score(t.Context(), "clean", variants, func(ctx context.Context, build string) (Report, error) {
					c := campaignApp(build)
					c.Guide.FamilyOnly = strategy == "family"
					c.Guide.Adaptive = strategy == "adaptive"
					if strategy == "directed" {
						c.Guide.Action = "open"
					}
					r, err := c.Explore(ctx, seed, 32)
					if build == "clean" {
						for k := range r.Coverage.Transitions {
							transitions[k] = true
						}
					}
					if r.Failure == "property/count" && !saved[build] {
						dir := t.TempDir()
						name, e := c.HarvestTo(ctx, r, dir)
						if e != nil {
							return Report{}, e
						}
						if e = campaignApp("clean").CheckRegressions(ctx, os.DirFS(dir)); e != nil {
							return Report{}, fmt.Errorf("regression on control: %w", e)
						}
						data, e := os.ReadFile(name)
						if e != nil {
							return Report{}, e
						}
						saved[build] = true
						t.Logf("regression %s %s", build, data)
					}
					return r, err
				})
				if err != nil {
					t.Fatalf("seed %d: %v", seed, err)
				}
				for _, d := range results {
					if d.Failure != "" {
						detected[d.Build]++
					}
				}
			}
			for i, v := range variants {
				t.Logf("%s detected on %d/%d seeds", v.Build, detected[v.Build], runs)
				floor := 1
				if floors != nil {
					floor = floors[strategy][i]
					if floor < 1 || floor > runs {
						t.Fatalf("missing or invalid baseline for %s", v.Build)
					}
				}
				if detected[v.Build] < floor {
					t.Errorf("%s detected on %d seeds, minimum %d", v.Build, detected[v.Build], floor)
				}
			}
			t.Log("distinct control transitions", len(transitions))
		})
	}
}

func TestShrinkNavigationPair(t *testing.T) {
	c := campaignApp("lost")
	trace := Trace{Steps: []Step{{Action: "help"}, {Op: "back"}, {Action: "help"}, {Op: "back"}, {Action: "open"}, {Action: "add"}}}
	report, err := c.Replay(t.Context(), trace)
	if err == nil {
		t.Fatal("missed loss")
	}
	test, err := c.Harvest(t.Context(), report)
	if err != nil || len(test.Trace.Steps) != 2 {
		t.Fatal(test, err)
	}
}

func TestRegressionDirectory(t *testing.T) {
	c := campaignApp("double")
	dir := t.TempDir()
	if err := c.CheckRegressions(t.Context(), os.DirFS(dir)); err == nil {
		t.Fatal("empty suite")
	}
	r, err := c.Replay(t.Context(), Trace{Steps: []Step{{Action: "open"}, {Action: "remove"}}})
	if !errors.Is(err, ErrDifference) {
		t.Fatal(err)
	}
	name, err := c.HarvestTo(t.Context(), r, dir)
	if err != nil {
		t.Fatal(err)
	}
	r.Trace.Seed++
	again, err := c.HarvestTo(t.Context(), r, dir)
	if err != nil || again != name {
		t.Fatal(err, again)
	}
	if err = c.CheckRegressions(t.Context(), os.DirFS(dir)); !errors.Is(err, ErrDifference) {
		t.Fatal(err)
	}
	if err = os.WriteFile(name, []byte("edited"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.HarvestTo(t.Context(), r, dir); err == nil {
		t.Fatal("overwritten")
	}
}
