# Testing a Halyard app

Use `halyard explore` to find sequences of actions in a running app.
Use `explore.Config` in a Go test to say what should hold after each step.
Both paths use the Go client's action resolver, session, submit queue and
navigation stack. They work with servers written in any language.

## Walk, record and replay

From `go/`, with `BASE` set to the Halyard API base URL, build the CLI and
record a walk.

```sh
go build -o /tmp/halyard ./cmd/halyard
/tmp/halyard explore -steps 100 -seed 42 -trace walk.json -coverage coverage.json "$BASE"
/tmp/halyard replay walk.json "$BASE"
```

The default start is the shell's home. Use `-path` to start at a specific
screen. The default `-caps` is `nav@1,many@1,edit@1` plus the baseline.
Use `-caps ''` for the baseline alone. Set `HALYARD_TOKENS` to a bearer token
or one token per actor, separated by newlines. Actors share the first
actor's shell and vocabulary.

**Use a disposable fixture with external effects disabled for writes.**
The default walk follows navigation and query forms. `-write` allows any
offered submit without a confirmation prompt. `-confirm` together with
`-write` also accepts prompts, including deletion. Replay requires the same
permissions on the command line. Review recordings before replaying them.
They contain paths, IDs and generated input values, which may be sensitive.
They omit the base URL, credentials and reset command. Output files are
created with mode 0600 and existing files are never replaced.

```sh
/tmp/halyard explore -write -fresh -actors 2 -steps 500 -seed 42 \
  -reset ./restore-fixture -trace run.json -shrink reduced.json "$BASE"
/tmp/halyard replay -write -reset ./restore-fixture reduced.json "$BASE"
```

The second command applies when the first found and reduced a failure.
The reset executable takes no arguments. It must restore the same starting
data, clear side effects and wait for the server to be ready at the same
URL. The CLI runs it before discovery and each shrink trial. The shrinker
first checks reproducibility, then removes chunks and individual steps.
It keeps a removal only if the same named property or driver check fails.
It then tries shorter Unicode prefixes of string inputs. A passing run exits 0,
failures and infeasible replays exit 1, and usage errors exit 2. On a
step check failure without `-trace`, explore creates `failure-SEED.json`.

A seed reproduces choices given the same strategy, initial graph and
ordered responses. For seeds from before graph guidance became the
default, use `-strategy family` to reproduce a walk without a graph.

A trace records the actor, action, subject, target, edits and result.
Replay resolves
the action again, recomputes preconditions and follows the current server's
navigation. It checks recorded source paths and outcome codes. A missing
action, changed outcome or impossible input reports divergence. Generated
IDs returned in focus, choice or destination can be rebound on replay,
including qualified choices such as `type:id`. References embedded in free
text or opaque app-specific encodings need a deterministic fixture.

## What gets exercised

- The driver groups actions by page structure, action, class, field, form
  inputs or drop zone. Within the graph candidates it prefers the least
  visited groups and randomizes ties and subjects. Coverage counts
  these groups, page shapes, outcomes
  and transitions. It measures observed behaviour, not a percentage of all
  possible app states.
- The resolver supplies page, markup, block, mark and field actions. The
  driver can submit individual or grouped drops, bulk selections, forms
  and one-input autosaves. It follows `needs_input` tasks, dismissal,
  back and menu navigation. Regions use ordinary screen navigation.
- Input generation samples text, dates, numbers, booleans, choices,
  multichoices and labelled blocks from relation sources. It preserves
  readonly values and skips a form if required values cannot be supplied.
  Pattern matching uses Go regular expressions on a bounded sample set.
  Use a generator for domain formats. The walk does not synthesize uploads,
  quote selections or platform-specific vocabulary actions.
- Each actor has its own queue, stack and last read. `-actors 2` interleaves
  whole interactions, so a second actor can write from an older screen.
  This tests stale reads and per-field concurrency. It does not race HTTP
  requests. `-stream` schedules a single stream snapshot as a step, falling
  back to a fetch on static pages. There are no background subscriptions.
- Checks include page structure, manifest and caps compatibility, outcome
  consistency and applicable frame validation. `-fresh` compares the
  confirmed page with a fresh fetch at the same position after a frame.
  Use it when the server gives stable representations. A refusal is an
  observation. Decide in a property which refusals violate the app's rules.

## Write a property

For example, on a stable fixture where no other user can change the page,
an offered action becoming unknown is suspicious.

```go
cfg.Properties = func() []explore.Property {
    return []explore.Property{{
        Name: "offered actions resolve",
        Check: func(ctx context.Context, e explore.Event) error {
            if e.Outcome != nil {
                for _, problem := range e.Outcome.Refused {
                    if problem.Code == "unknown_action" {
                        return fmt.Errorf("%s on %s", e.Step.Action, e.Before.Path)
                    }
                }
            }
            return nil
        },
    }}
}
report, err := cfg.Explore(t.Context(), 42, 100)
if err != nil {
    t.Fatalf("%v\n%+v", err, report.Trace)
}
```

Create `cfg` with `explore.HTTP` or supply session clients directly. Use
`Allow` to limit action families, `Generate` for typed inputs and
`SubmitValues` for vocabulary-specific submit values. A check can use
`e.Client.Page` to read another view. Treat events as immutable. Keep
model state inside the property factory so each replay starts clean.
Set `cfg.Reset` and call `cfg.Shrink(ctx, report)` on failure. Keep the
returned trace with the same checks and replay it using `cfg.Replay`.
[The tests](explore_test.go) include shrinking an injected failure across
changing IDs and replaying two actors' conflicting autosaves.

## Native client checks

Add `-journey app.json` to an ordinary explore or replay command for
[portable replay](../../spec/journeys.md). It retains full page snapshots
and submits, so limit walk length and protect the file. The Go API exposes
the same data through `Config.RecordJourney` and `Report.Journey`.

To shrink a native property, supply a trusted executable explicitly with
`-check-journey`. It reads one journey on stdin for each completed walk,
including each reduction attempt. Write one JSON string to stdout. Return
`""` on success or a stable property name such as `"task-title"` for a
violation. Send diagnostics to stderr. A nonzero exit or malformed output
is a harness error and cannot count as a reproducing failure. The Go
equivalent is `Config.CheckJourney`. Use a fresh model inside the checker
each time. Keep step numbers, values and generated IDs out of failure names.

```sh
/tmp/halyard explore -write -reset ./restore-fixture -steps 100 -seed 42 \
  -check-journey ./check-app -trace run.json -shrink reduced.json "$BASE"
/tmp/halyard replay -write -reset ./restore-fixture -journey reduced-app.json \
  -check-journey ./check-app reduced.json "$BASE"
```

For example, make this Node script executable in an app that depends on
`@sourcehaven/halyard`. This property checks that the saved title is visible
on the task board. The script lets unexpected errors terminate the checker.

```js
#!/usr/bin/env node
import { readFileSync } from "node:fs";
import { replayJourney } from "@sourcehaven/halyard";

let failure = "";
await replayJourney(JSON.parse(readFileSync(0, "utf8")), ({ submit, outcome, after }) => {
  if (submit?.action !== "add" || outcome?.outcome !== "stored") return;
  const task = after.blocks.find(b => b.id === outcome.focus);
  if (!task || task.label !== submit.values?.title) failure = "task-title";
});
console.log(JSON.stringify(failure));
```

The replay command applies after a reproducible failure. The checker
is independent of the recorded data and must be specified again. Concurrent
form comparisons and relation plans have multiple walks and do not support
journey output.

## Rela Sail with the Atlas demo

[The reference test](atlas_test.go) creates a task, checks its title,
models two actors' status and priority edits, compares baseline and richer
views, expects a stale refusal on a conflicting write and checks stream
convergence. It runs only with `HALYARD_DISPOSABLE_ATLAS` set to a disposable
Sail Halyard API. Both actors use the demo principal.

[The runner](../../tools/atlas_explore.py) starts a temporary PostgreSQL
cluster with a private Unix socket. It restores a trusted demo dump into
three separate databases for the properties, generated walk and replay.
Each gets a separate copy of the project and a loopback Sail process.
The runner removes the temporary cluster on exit and keeps the recordings
and coverage in a new output directory. It requires Python 3, Go and the
matching PostgreSQL tools on PATH. Use a demo with external integrations
disabled.

From the Halyard repository root, set `SAIL` to the Rela Sail checkout,
`PROJECT` to a converted Atlas demo with Sail's `docs/atlas-demo.patch`
applied once, and `DEMO_DB` to its demo database name.

```sh
(cd "$SAIL" && go build -tags postgres -o /tmp/rela-sail-test ./cmd/rela-sail)
pg_dump -Fc -f /tmp/atlas-demo.dump "$DEMO_DB"
python3 tools/atlas_explore.py --sail /tmp/rela-sail-test \
  --project "$PROJECT" --dump /tmp/atlas-demo.dump --out /tmp/atlas-run
```

Pass `--journey` to include a portable transcript of the generated walk.
From the repository root run `python3 tools/portable.py --journey /tmp/atlas-run/journey.json`
to compare native clients against that same fixture.

The defaults are `--user usr_demo_nieuws --seed 42 --steps 150`. Use a
fresh output directory for each run. Keep the dump and recordings private.

For the [concurrent relation edit regression](atlas_relations_test.go), use
the same command with `--check-relations` in place of `--out /tmp/atlas-run`.
It runs only that test on a fresh fixture. Two actors open the same task
edit form. One adds a link, then the other renames the task. The control
refreshes before renaming. Both cases check the links after each step.
The older form may also receive a stale refusal without losing the link.

## Find gaps in a walk

The coverage JSON lists each permitted family once per step in `offered`.
Compare those keys with `actions` to find offers never exercised. Inspect
`outcomes` by family to distinguish a successful write from a path that
only reached validation. `forms` counts completed form steps, including
replays. `skippedForms` counts generation attempts rejected by form or query
validation. `freshComparisons` counts same-position comparisons and
`freshChanged` counts fresh reads that had already advanced.

Use `explore.ExpectResult("save", "stored")` for a controlled fixture where
every save should succeed. Wrap a custom property in `explore.OnAction`
or return `explore.ErrSkip` when its preconditions are absent. Each event
presented to the property counts as an opportunity. Only applicable checks
count as executions. Inspect `report.Coverage.Uncovered()` after a successful
run to fail a test on missing cases without changing shrinking or replay.
An ordinary nil return means the check passed.

## Compare two journeys

Use a disposable fixture with `Config.Reset`. The control and variant
each start with fresh server state, sessions, bindings and property models.
For example, opening a screen after a refresh should still reach the same
destination. Choose facts that have a reason to remain equal.

```go
variant := control.Insert(0, explore.Step{Op: "refresh"})
reports, err := cfg.Compare(ctx, control, variant,
    func(_ context.Context, e explore.Event) (map[string]string, error) {
        return map[string]string{"destination": e.After.Path}, nil
    })
```

The projection runs after the final step of each trace. For a preservation
check, read the saved object with `e.Client.Page` and return the unrelated
fields, keyed by stable names. Exclude opaque positions and generated IDs
unless the fixture makes them stable. Reject missing required data in the
projection. An empty projection is an error.

`errors.Is(err, explore.ErrDifference)` means both journeys ran and the
facts differed. An unavailable action or unexpected recorded result instead
gives `ErrDiverged`. For an edit that may legitimately become stale, omit
the expected Result on that step and check the allowed outcomes explicitly
in a property. Keep both reports. Treat the inserted steps and their nested
values as immutable.

## Reuse coverage between walks

Keep one corpus for each combination of fixture, actors, start path,
capabilities and permissions. Start from the same data each time.

```sh
halyard explore -seed 1 -steps 50 -corpus-out first.json "$BASE"
halyard explore -seed 2 -steps 50 -corpus-in first.json -corpus-out second.json -trace walk.json "$BASE"
```

A corpus keeps the shortest prefix seen for each action family and
result, and in Go also for each exercised property. The next seed chooses
one prefix that fits the budget, replays it under the current permissions,
then explores a new suffix. If none fits the walk starts at the beginning.
Run a mix of fresh and extended walks. Replay the resulting trace normally.
A divergent prefix fails the run. Review or discard stale corpora when
fixtures change. Like recordings they contain paths, IDs and entered values.
Store them privately. Each prefix is self-contained, so prefer short walks
to limit file size.

In Go, share an `explore.Corpus{}` between calls to
`cfg.Extend(ctx, corpus, seed, steps)`. It updates only on success.
Use `cfg.Reset` for repeated writes on a disposable fixture. String
reduction during shrinking respects the same reset and failure checks
as step reduction. It tries the empty value then progressively longer
prefixes, keeping the first reproduction. It does not guarantee a
globally minimal input.

## Generate paired journeys from a recording

Use a disposable fixture and a reset hook. Select the comparisons that
make sense for your application and read protected facts from durable state.

```go
for pair := range report.Trace.Pairs() {
    if pair.Kind != "refresh" { continue }
    _, err := cfg.Compare(ctx, pair.Control, pair.Variant, readLinks)
    if errors.Is(err, explore.ErrDiverged) { continue }
    if err != nil { return fmt.Errorf("step %d: %w", pair.Index+1, err) }
}
```

- **refresh** inserts a refresh before an actor's stored or stale submit
  when another actor wrote since its last interaction. The refreshed control
  must store. The variant preserves the recorded outcome. Compare only
  facts that should survive even if the stale write was refused.
- **swap** exchanges adjacent stored writes by different actors. Use for
  independent operations and read facts from a consistent principal.
- **repeat** resubmits a stored action with the same edits as a new
  interaction. Use only where a second invocation should be harmless.

Each pair ends at the affected interaction. Infeasible replays (for example
a form that closes after saving) can diverge. Count them separately.
Generation is lazy so callers can cap the number of fixture resets.

## Check where form errors appear

Add `-form-problems` to explore or replay, or register
`explore.FormProblems()` in Config.Properties. Recordings retain the check.
It requires every /values/ or /fields/ problem on a refused form submit
to identify an input on the submitted form. Only autosave accepts /fields/.
For example a normal form with input p:points needs /values/p:points.
Names use JSON pointer escaping. General errors and non-form actions
do not count as executions. This optional usability check is stricter
than the fallback display allowed in section 8 of the protocol.

## Guide exploration with application coverage

Use an isolated, instrumented application. Set Config.Feedback in Go or
pass a trusted local executable to `-feedback` on explore or replay.
The CLI calls it without arguments after loading all initial pages and
after each successful step including its checks. Print a JSON array of
stable, nonempty execution IDs hit so far to stdout, for example
`["edit.go:81-84","save:conflict:true"]`. Use stderr for diagnostics.
Errors stop the walk and leave the corpus unchanged. The executable
path stays out of recordings and must be provided again on replay.

For example, if the test application atomically publishes a cumulative
Istanbul coverage JSON file after each request, this executable reports
each taken branch arm separately.

```python
#!/usr/bin/env python3
import json, os
with open(os.environ["COVERAGE_FILE"]) as f:
    files = json.load(f)
print(json.dumps([f"{path}:{branch}:{arm}"
                  for path, file in files.items()
                  for branch, counts in file["b"].items()
                  for arm, count in enumerate(counts) if count]))
```

```sh
halyard explore -feedback ./branches -coverage first.json -corpus-out seeds.json -seed 1 "$BASE"
# Restore the same fixture and reset its counters before the next run.
halyard explore -feedback ./branches -coverage second.json -corpus-in seeds.json -corpus-out next.json -seed 2 "$BASE"
```

The coverage report's `code` object maps IDs first seen after startup to
the one-based step that first reached them. When both pools have eligible
prefixes, Extend picks between UI and code with equal probability. Each
distinct code prefix gets one chance regardless of how many IDs it covers.
Without feedback, code prefixes are ignored. Use a separate corpus per
instrumented build and keep it private. Each ID stores a prefix in the
JSON file, so filter out dependencies and keep runs short.

Instrumentation determines what an ID means. Go statement ranges cannot
measure every branch. Supply live snapshots during the walk, since an
exit-only profile arrives too late. Background work and property reads can
also register hits. Use comparisons or properties to establish correctness.

## Find lost edits on a shared form

Point the explorer at an existing record's edit page and name the ordinary
submit action. Use a disposable fixture with two editors who see the same
data. The reset executable must restore the same record, IDs and values
and wait until the application is ready. It runs before discovery and
again before each of the two journeys.

```sh
halyard explore -write -reset ./restore -path /edit/1 -concurrent-form save -seed 6 -trace edits.json "$BASE"
halyard replay -write -reset ./restore edits.json "$BASE"
```

The explorer picks two editable inputs and generates one change per actor.
Both read the initial form. In the control the second actor refreshes after
the first save. In the variant the second actor submits the old form.
The explorer reads back editable inputs through the first client after
each write, including when a save navigates away.

- Two successful saves must leave the same values as the refreshed control.
- A stale refusal must preserve the state immediately after the first save.
- A no-op control edit, inconsistent first update or infeasible replay
  returns a divergence. Treat this as inconclusive and try another seed.
  A difference identifies the input without printing its values.

The CLI reports coverage for the stale run when reached, otherwise the
control. Recordings retain the two proposed edits and the comparison mode.
Store them privately. Replay still needs explicit write and reset flags.
This mode has a fixed step count and does not use a corpus or shrinking.
Use Config.EditTrace followed by Config.CheckEdits in Go to inspect both
reports. Discovery reads the current fixture without resetting it.

Use deterministic forms that can be reopened at the same path. Volatile
defaults, actor-specific values or intentionally reordered selections may
need a custom projection with Config.Compare. File and read-only inputs
are excluded. This checks visible form state and cannot certify hidden
effects or writes to other records.

## Check metamorphic relations

Describe which stored actions should lead to equivalent visible state.
For example, on a disposable board with reversible archive and independent
labels, save a plan as `relations.json`.

```json
{
  "path": "/board",
  "rules": [
    {"kind":"undo", "action":"archive", "other":"undo"},
    {"kind":"swap", "action":"star", "other":"tag"},
    {"kind":"repeat", "action":"star"},
    {"kind":"refresh", "action":"save"},
    {"kind":"equivalent", "action":"finish", "other":"complete"}
  ]
}
```

```sh
halyard replay -write -reset ./restore -relations relations.json walk.json "$BASE"
```

Use a normal recording with observed results. Only declare rules that
apply to the application. Halyard generates prefixes at each matching
stored write and resets before each replay. Undo appends a page action
and compares against the pre-write state after a refresh. Swap exchanges
adjacent writes in the declared order. Repeat resubmits the same edits as
a new interaction. Refresh reloads just before the write. Equivalent
substitutes an action with the same arguments. All ordinary permissions,
confirmation settings and live offer checks still apply.

The CLI compares the first reader's page at the specified path after
both runs. It checks title, subject, lens, ordered blocks and markup
boundaries and ignores versions and transport metadata. Use stable IDs.
For domain-specific results use Config.CheckRelations with a Facts
projection. The returned report retains the failing pair. Infeasible
comparisons count separately. A rule with no completed comparisons makes
the campaign inconclusive. Use CheckEdits for conflict handling where
a stale refusal is a valid outcome that needs its own saved-state check.

## Discover candidate invariants

```sh
halyard explore -steps 200 -learn rules.json "$BASE"
halyard explore -steps 200 -seed 2 -invariants rules.json -coverage checked.json "$BASE"
```

Train on a trusted fixture. The explorer groups successful events by source
shape, action or client operation, change, field and result. It looks for a
stable destination shape, unchanged path, subject, title, block count and
preserved untouched form inputs on the same path. The file records evidence
counts and structural names. It omits actual field values. Keep it private.
Review it and remove accidental rules before using it as a regression check.
A pattern is a hypothesis, especially with a small or repetitive sample.

Search and filter forms can change the number and shape of results, so
query actions do not learn block counts or destination shapes.

Checking needs unanimous support and at least three examples by default
(`-min-samples`). Unseen contexts, refusals and history-dependent back steps are skipped. Inspect the
learned invariants execution count in coverage. Supply the same invariant
file and threshold on replay. In Go, register Invariants.Learn on a new map
for training, then Invariants.Check on a frozen copy for subsequent runs.

## Direct a walk and check actors

```sh
halyard explore -model-in graph.json -target-path '/tickets/7?panel=1' -target-action edit -steps 20 "$BASE"
halyard explore -feedback ./branches -corpus-in seeds.json -distances distances.json -coverage hits.json "$BASE"
halyard explore -actors 2 -roles roles.json -coverage roles-hit.json "$BASE"
```

A path includes the query string. A known target uses the shortest observed
route in the graph. Unknown targets fall back to frontier exploration.
An offered target action has priority on the target page. After a hit the walk
resumes ordinary exploration until its budget expires or a check fails. Verify reachability in the trace.
With `-follow-ids`, stored focus and choice IDs bias that actor's subsequent
subjects, targets, action components and relation picker selections.
Only currently offered and permitted choices can be taken. Text is untouched.

For a code goal supply a JSON object such as
`{"ticket:open":2,"ticket:save":1,"ticket:conflict":0}`. Each number estimates
the remaining distance from a feedback ID to the desired behavior. Extend
reuses a shortest-distance eligible prefix and generates the suffix. Without
a known prefix it falls back to corpus selection. Provide distances from
your application or analysis tool. Halyard does not infer a control flow
graph from hit counts. Check the actual target ID in the coverage report.

Use one token per actor, in order. Example roles.json:

```json
[
  {"actor":0,"role":"viewer","path":"/tickets","action":"delete","hidden":true},
  {"actor":1,"role":"editor","path":"/tickets","action":"open","result":"navigate"}
]
```

Role is a diagnostic label. The rule checks whether any resolved offer
exists before local filters, write and confirmation limits. It checks
initial pages even at zero steps and every visited destination. Result is
optional and checks a normalized outcome whenever that action runs.
Zero in coverage.roles means the required page or result went untested.
Use `-roles` again during replay. Rules never grant access or send hidden
actions. This checks the client-visible contract, not server authorization
against forged requests. In Go use Config.Guide, Config.Model and Config.Roles.

## Explore a state graph

By default, Explore and Extend use a fresh graph for each walk. Extend
records the replayed prefix before choosing the next interaction. There
is no automatic file storage or sharing between runs. For a comparison
use `-strategy family` or set `cfg.Guide.FamilyOnly = true` in Go. This
disables frontier selection. Explicit targets still take priority. You
can record a graph in either mode without changing the strategy.

```sh
halyard explore -strategy graph -model-out first.json -steps 50 "$BASE"
halyard explore -model-in first.json -model-out next.json -steps 50 -seed 2 "$BASE"
```

To retain the graph across walks in Go, set `cfg.Model = explore.Model{}`
once and reuse that config. The graph maps an actor, page shape and
path to offered steps, then to observed destinations
and counts. An empty set of destinations is an untried interaction.
The walker prefers untried offers on the current page. Once those run out,
a reverse breadth-first search points toward the nearest state with
untried offers. It falls back to seeded family selection when none is
reachable. Replay records edges without changing the recorded choices.

Only currently offered and permitted actions can run. The graph is an
approximation. Hidden state, a changing stack, unavailable forms or an
action with several possible outcomes can make a predicted route fail.
Reuse a graph only with the same fixture, actor roles and capabilities.
Graphs contain paths and subject IDs. Keep them private and limit walk
length on applications that generate many distinct paths.

## Change strategy when coverage stalls

Use `halyard explore -strategy adaptive -steps 500 -coverage hits.json "$BASE"`
or set `cfg.Guide.Adaptive = true`. The default remains graph selection.
After six generated steps without a new transition or application execution
ID, the walker directs the selected actor toward its least exercised action
IDs. It counts visits across that actor's model and uses observed routes.
If there is no route it uses local action families. After six more steps
without progress it uses family selection for six steps, then cycles back
to the graph. Any new transition or execution ID restarts graph selection.
Explicit targets take priority. Corpus prefix replay does not consume
these intervals. Inspect `policies` in the coverage report for the number
of generated selections under each policy. An attempted selection may
still fail or fall back if its input cannot be generated.

## Score a mutation campaign

Build each deliberate defect in an isolated test build. Give Score the clean
build first and one expected failure signature per mutant. Its runner must
start a fresh fixture for each call and run the same checks and seeds.
For example, for an ordinary edit form with exact round trips:

```go
results, err := explore.Score(ctx, "clean", []explore.Mutation{
    {Build: "ignores-title", Failure: "property/stored inputs/save"},
}, func(ctx context.Context, build string) (explore.Report, error) {
    cfg, stop := startDisposable(build)
    defer stop()
    cfg.Write = true
    cfg.Properties = func() []explore.Property {
        return []explore.Property{explore.StoredInputs("save")}
    }
    return cfg.Replay(ctx, edit)
})
```

Count nonempty Failure fields divided by the number of mutants. Score
reruns each detection once. A failed control, unrelated failure, unstable
detection, divergent replay or fixture error invalidates the score. Elapsed
includes setup for the first attempt. Steps counts the returned trace only.
Use a fixed budget and report skipped properties separately. StoredInputs
reads the original form as the submitting actor. Use a custom property
instead when values are normalized on save or the form disappears.

## Keep a failing walk as a regression

Call `test, err := cfg.Harvest(ctx, report)` on a failed single walk with a
property and a reset. It shrinks and verifies the failure, allowing a fix
to change the last outcome. Marshal the returned Regression to JSON in
private storage. Review values and identifiers before committing a fixture.
In a table-driven Go test, unmarshal each case and call
`if _, err := test.Check(ctx, cfg); err != nil { t.Fatal(err) }`.
Supply the same property factory, actor order, permissions and reset.
The named check must pass on the final event. A skipped check, missing
property or divergent replay fails CI. Paired comparisons need both traces
and their comparison function, so keep those as separate tests.

## Exercise recovery

Use `cfg.CheckRecovery(ctx, step, explore.Fault{LoseReply:true}, read)`
with one permitted submit on the initial page, Write, Reset and a function
that reads stable persisted facts through a session.Client. Open another
connection as the same actor in the reader to exercise reconnects. Supply
one fault at a time. DropRequest and Timeout simulate failure before
dispatch. LoseReply drops the acknowledgement after storage. Delay holds
the acknowledgement for a duration below the session timeout. Duplicate
delivers the identical submit twice, including its original preconditions.
Use it only for operations expected to be idempotent on disposable data.
Include counters or related records to expose duplicate side effects.
The normal write must change at least one fact. The two reset snapshots
must agree. Recovery checks durable effects, without assuming that a client
can safely retry an arbitrary write.

For automatic collection use `cfg.HarvestTo(ctx, report, dir)` on failure.
It writes a private case file under a content hash and deduplicates cases
across seeds. Use a trusted directory on a filesystem with hard links.
After reviewing the files run `cfg.CheckRegressions(ctx, os.DirFS(dir))`
in CI with a disposable fixture. This requires at least one case, restores
the fixture for each test, and reports the first failing filename.

## Compare detection rates in CI

The regular Go test job runs TestWalkCampaign on eight seeds per strategy
with 32 steps per walk. Nightly Halyard walks runs two sets of 256 seeds at 02:37 UTC
and supports manual dispatch. Reproduce the long run from the Go module:

```sh
HALYARD_NIGHTLY=1 go test -count=1 -v -run '^TestWalkCampaign$' ./explore
```

All jobs use an in-memory application, two actors, and three isolated
changes (lost increment, double decrement, action exposed to the viewer).
The fixed samples enforce the recorded minimum number of detections for
each strategy and mutant in TestWalkCampaign. Review these thresholds
when the fixture or strategy changes. The additional nightly sample uses
a different, nonoverlapping seed range each UTC day. Each strategy must
detect every mutant at least once on that sample. To repeat a nightly
run set HALYARD_WALK_DATE to the YYYY-MM-DD value printed in the log
alongside HALYARD_NIGHTLY=1.
The log includes how many seeds detected each fault, distinct transitions
in the clean runs, and minimized examples checked against the clean app.
Only synthetic examples are logged. Keep real application recordings and
their credentials outside public CI. Use Score with a private disposable
fixture for application-specific results.

## Race two writes

Use Config.CheckRace with Write enabled, a disposable Reset, and two independent
clients. The prepare callback should fetch both forms and construct the same two
logical submissions with fresh read tokens on every reset. These are explicit
requests sent directly to the clients, so the caller must authorize both
submissions. The read callback returns stable persisted facts from a fresh read.

The three results are A then B, B then A and simultaneous release. Replies stay
in actor order. ErrDifference means the concurrent outcome kinds and facts did
not match either serial run. Check the controls against your domain rules too.
A consistently wrong serial implementation can still be serializable. Repeat
with a deadline to sample different schedules. The client barrier cannot force
a particular interleaving inside a server.
