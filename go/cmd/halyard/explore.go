package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"

	"github.com/vloothuis-lieuwes/halyard/go/domain/manifest"
	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

func runExplore(cmd string, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet(cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	var guide guidance
	guide.flags(fs)
	var rec recording
	var relations string
	if cmd == "replay" {
		fs.StringVar(&relations, "relations", "", "check metamorphic relations from a JSON plan against a recording")
	}
	var n int
	var corpusIn, corpusOut, editAction string
	if cmd == "explore" {
		fs.StringVar(&editAction, "concurrent-form", "", "compare two edits using this submit action (requires -write and -reset)")
		fs.StringVar(&corpusIn, "corpus-in", "", "reuse a corpus from this fixture")
		fs.StringVar(&corpusOut, "corpus-out", "", "create a new corpus file")
		fs.IntVar(&n, "steps", 100, "interactions")
		fs.Uint64Var(&rec.Seed, "seed", 1, "random seed")
		fs.IntVar(&rec.Actors, "actors", 1, "independent interleaved clients")
		fs.StringVar(&rec.Start, "path", "", "initial page (default shell home)")
		fs.StringVar(&rec.Caps, "caps", "nav@1,many@1,edit@1", "comma-separated capabilities")
		fs.BoolVar(&rec.Stream, "stream", false, "sample live streams as explicit steps")
		fs.BoolVar(&rec.Fresh, "fresh", false, "compare frames with same-position fetches")
	}
	feedback := fs.String("feedback", "", "executable printing cumulative execution IDs as a JSON string array")
	problems := fs.Bool("form-problems", false, "require field-specific form refusals to name an input")
	write := fs.Bool("write", false, "allow submits on a disposable fixture")
	confirm := fs.Bool("confirm", false, "also accept confirmation prompts")
	journey := fs.String("journey", "", "create a sensitive portable replay file with full pages and submits")
	checker := fs.String("check-journey", "", "executable reading a journey on stdin and printing a JSON failure name (empty string on success)")
	trace := fs.String("trace", "", "create a new trace file")
	coverage := fs.String("coverage", "", "create a coverage JSON file")
	reset := fs.String("reset", "", "fixture reset executable, run before every attempt")
	shrink := fs.String("shrink", "", "reduce a failure into a new trace file (requires -reset)")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	replay := cmd == "replay"
	if fs.NArg() != 1 && !replay || fs.NArg() != 2 && replay || *confirm && !*write || *shrink != "" && *reset == "" || n < 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	fail := func(err error) int { fmt.Fprintln(stderr, terminalSafe(err.Error())); return 1 }
	if guide.distances != "" && (corpusIn == "" || *feedback == "") {
		return fail(errors.New("distances require -corpus-in and -feedback"))
	}
	if replay {
		if err := rec.load(fs.Arg(0)); err != nil {
			return fail(err)
		}
	}
	if err := rec.configure(fs, editAction); err != nil {
		return fail(err)
	}
	if relations != "" {
		if err := relationOptions(fs, rec, *write, *reset); err != nil {
			return fail(err)
		}
	}
	if rec.Concurrent && (rec.Actors != 2 || *reset == "" || !*write || *shrink != "" || corpusIn != "" || corpusOut != "") {
		return fail(errors.New("concurrent forms require -write and -reset and set their own two actors and steps (no corpus or shrinking)"))
	}
	caps, err := manifest.ParseCaps(rec.Caps)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	tokens := strings.Split(os.Getenv("HALYARD_TOKENS"), "\n")
	if len(tokens) == 1 {
		for len(tokens) < rec.Actors {
			tokens = append(tokens, tokens[0])
		}
	}
	if len(tokens) != rec.Actors {
		return fail(errors.New("use one HALYARD_TOKENS line per actor or one shared token"))
	}
	// Reset before discovery so the executable can start the fixture too.
	var restore func(context.Context) error
	if *reset != "" {
		restore = func(ctx context.Context) error {
			proc := exec.CommandContext(ctx, *reset)
			proc.Stderr = stderr
			return proc.Run()
		}
		if err := restore(ctx); err != nil {
			return fail(fmt.Errorf("reset: %w", err))
		}
	}
	cfg, err := explore.HTTP(ctx, fs.Arg(fs.NArg()-1), caps, tokens...)
	if err != nil {
		return fail(err)
	}
	if *journey != "" || *checker != "" {
		if rec.Concurrent || editAction != "" || relations != "" {
			return fail(errors.New("journeys require an ordinary walk or replay"))
		}
		cfg.RecordJourney = true
		if *checker != "" {
			cfg.CheckJourney = func(ctx context.Context, j *explore.Journey) (string, error) {
				data, e := json.Marshal(j)
				if e != nil {
					return "", e
				}
				cmd := exec.CommandContext(ctx, *checker)
				cmd.Stdin = bytes.NewReader(data)
				cmd.Stderr = stderr
				result, e := cmd.Output()
				if e != nil {
					return "", e
				}
				var name *string
				if e = json.Unmarshal(result, &name); e != nil || name == nil {
					return "", errors.New("expected a JSON string from journey checker")
				}
				return *name, nil
			}
		}
	}
	cfg.Write, cfg.Confirm = *write, *confirm
	rec.FormProblems = rec.FormProblems || *problems
	if err := guide.configure(&cfg, rec); err != nil {
		return fail(err)
	}
	if *feedback != "" {
		cfg.Feedback = func(ctx context.Context) ([]string, error) {
			proc := exec.CommandContext(ctx, *feedback)
			proc.Stderr = stderr
			data, err := proc.Output()
			if err != nil {
				return nil, err
			}
			var ids []string
			if err = json.Unmarshal(data, &ids); err != nil {
				return nil, err
			}
			if ids == nil {
				return nil, errors.New("expected a feedback array")
			}
			return ids, nil
		}
	}
	if relations != "" {
		cfg.Reset = restore
		if err := runRelations(ctx, cfg, rec.Trace, relations, stdout); err != nil {
			return fail(err)
		}
		return 0
	}
	var rep explore.Report
	corpus := explore.Corpus{}
	if rec.Concurrent {
		if !replay {
			rec.Trace, err = cfg.EditTrace(ctx, rec.Seed, editAction)
			if err != nil {
				return fail(err)
			}
		}
		cfg.Reset = restore
		reports, e := cfg.CheckEdits(ctx, rec.Trace)
		rep, err = reports[1], e
		fmt.Fprintf(stdout, "refreshed control %d steps, stale variant %d steps\n", len(reports[0].Trace.Steps), len(rep.Trace.Steps))
		if len(rep.Trace.Steps) == 0 {
			rep = reports[0]
		}
	} else if corpusIn != "" || corpusOut != "" {
		if corpusIn != "" {
			data, readErr := os.ReadFile(corpusIn)
			if readErr != nil {
				return fail(readErr)
			}
			if err = json.Unmarshal(data, &corpus); err != nil {
				return fail(err)
			}
		}
		rep, err = cfg.Extend(ctx, corpus, rec.Seed, n)
		if err == nil {
			if e := writeReport(corpusOut, corpus); e != nil {
				return fail(e)
			}
		}
	} else if replay {
		rep, err = cfg.Replay(ctx, rec.Trace)
	} else {
		rep, err = cfg.Explore(ctx, rec.Seed, n)
	}
	if err == nil {
		if e := guide.save(cfg); e != nil {
			return fail(e)
		}
	}
	rec.Version = 1
	if !rec.Concurrent {
		rec.Trace = rep.Trace
	}
	cov := rep.Coverage
	fmt.Fprintf(stdout, "seed %d, %d steps, %d page shapes, %d action families, %d transitions, results %s\n",
		rec.Seed, len(rep.Trace.Steps), len(cov.Pages), len(cov.Actions), len(cov.Transitions), terminalSafe(fmt.Sprint(cov.Results)))
	if *feedback != "" {
		fmt.Fprintf(stdout, "%d execution IDs beyond startup\n", len(cov.Code))
	}
	if err != nil {
		fmt.Fprintln(stderr, terminalSafe(err.Error()))
	}
	if *trace == "" && rep.Failure != "" && !replay {
		*trace = fmt.Sprintf("failure-%d.json", rec.Seed)
	}
	if e := writeReport(*trace, rec); e != nil {
		return fail(e)
	}
	if *trace != "" {
		fmt.Fprintf(stdout, "trace %q\n", *trace)
	}
	if rep.Journey != nil {
		if e := writeReport(*journey, rep.Journey); e != nil {
			return fail(e)
		}
	}
	if e := writeReport(*coverage, cov); e != nil {
		return fail(e)
	}
	if *shrink != "" && rep.Failure != "" {
		cfg.Reset = restore
		reduced, e := cfg.Shrink(ctx, rep)
		if e != nil {
			return fail(e)
		}
		rec.Trace = reduced
		if e = writeReport(*shrink, rec); e != nil {
			return fail(e)
		}
		fmt.Fprintf(stdout, "reduced to %d steps in %s\n", len(rec.Steps), *shrink)
	}
	if err != nil {
		return 1
	}
	return 0
}
