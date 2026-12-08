# Halyard.Vocabulary: design

Status: implemented in `lib/halyard/vocabulary.ex`.

## 1. Goal

A macro builds the typed modules of a vocabulary at compile time. It replaces
`halyard gen -ex`. Elixir users then need no Go toolchain to build their types.
Go and TypeScript code generation do not change.

## 2. Interface

```elixir
defmodule MyApp.Demo do
  use Halyard.Vocabulary, manifest: "../../priv/demo.json"
end
```

- `manifest` is the only option, and it is required.
- It must be a literal string. Variables, module attributes and calls are
  errors, so the macro never evaluates code to find the file.
- A relative path is relative to the directory of the calling file.
- Give a vocabulary its own namespace. The macro defines child modules of the
  caller from the names in the manifest.

The result has the same public interface as today's generated code:

- The calling module gets `manifest/0`, `names/0` and `decorations/0`.
- Each struct becomes `Root.Name`, and each type `Root.NameV<major>`.
- Struct modules get `defstruct`, `@type t`, `from_value/1` and `encode/1`.
- Type modules also get `type_name/0`, `kind/0` and `decode/1`.
- Docs and specs match the generated ones. Whitespace in a manifest doc is
  collapsed as today. Go's rewrite of `*/` is not copied.

The calling module's own `@moduledoc` wins, whether it comes before or after
`use`. The macro adds its default in `@before_compile`.

## 3. Expansion

1. Check the options.
2. Resolve the path, set `@external_resource`, and read the file.
3. Decode the JSON once. The top level must be an object. A repeated key is an
   error.
4. Read the map with `Halyard.Manifest.from_map/1` and validate it with the
   validator that `Halyard.Manifest.parse/1` also uses, which returns hints too.
5. Check the module names (section 4).
6. Return quoted `defmodule` forms. Manifest data enters them only through
   `Macro.escape/1` or `unquote` of strings and atoms.

`from_value/1` and `encode/1` call `Halyard.Manifest.Values`, as today. In an
application vocabulary, `halyard.x` refers to `Halyard.Baseline.X`. In the
vocabulary `halyard` it refers to the calling module's own struct.
A struct of another vocabulary in `requires`, such as `ui.span`, becomes a
plain decoded map, since the macro sees one manifest only; it decodes in
full through a `Halyard.Catalog` that holds both manifests.

`type_name/0` and `names/0` give full names, such as `demo.card@1`. Module
names come from the name part and the major only, so `demo.card@1` becomes
`Root.CardV1`.

The macro is in `lib/halyard/vocabulary.ex`.

## 4. Names

The mapping is the one in `go/gen/model.go`: split on every character that is
not a letter or digit, capitalise each part, join. A type adds `V<major>`.

Compilation fails when:

- two structs or types map to the same module name, ignoring case (`a-b` gives
  `AB` and `ab` gives `Ab`, and their `.beam` files collide on macOS);
- a target module already exists and was compiled from another source file.
  Elixir only warns on redefinition, so `repo` under `MyApp` would otherwise
  replace `MyApp.Repo`. The check compares source files, so recompiling does
  not trip on the caller's own old modules, but a module defined elsewhere in
  the caller's own file is not detected;
- a module atom is longer than 250 bytes (its `.beam` file name would exceed
  255), or a member name is longer than 255 characters. Module names stay
  strings until this check passes, because a longer atom cannot be created.

The existing-module check cannot see a module that compiles later. Elixir then
reports the redefinition as a warning. The dedicated namespace covers this.

Go's other checks do not apply. A member named `encode`, and the enum constant
names, clash only in Go.

## 5. Error messages

Every failure is a `CompileError` on the `use` line. Editors then mark that
line. A test with ElixirLS showed that an error raised on the JSON file itself
is shown at the top of the Elixir file, without a useful position.

A message has:

- the manifest path, relative to the project, with line and column when known;
- every problem found, not only the first;
- for each problem: where it is, what is wrong, and how to fix it;
- a suggestion when a name is close to a valid one.

Example:

```text
lib/my_app/demo.ex:2: invalid Halyard manifest priv/demo.json (2 problems)

  1. block card@1: count: an optional member needs a default.
     Add "default": 0, or "role": "core" to make it required.

  2. block card@1: owner: unknown struct "strin".
     Did you mean "string"?
```

Cases and what they show:

| Case | The message shows |
|---|---|
| File not found | The path as written, the resolved path, and the base directory. |
| Bad JSON | Line, column, the unexpected character and the line with a caret. |
| Unknown or wrong-typed member | Its JSON pointer and the allowed members. |
| Repeated key | The key and its JSON pointer. |
| Validation | Every validator message with a hint. |
| Name clash | Both manifest names and the module name. |
| Existing module | The module, its source file and the manifest name. |
| Bad option | The option given and the correct `use` form. |

Two changes in `Halyard.Manifest` support this:

- The validator returns problems with a location, a message and a hint
  (`Halyard.Manifest.problems/1`, internal). The public string from
  `parse/1` stays the same as Go's, because the shared vectors and
  `DESIGN.md` depend on it. The hint is left out of that string.
- Text taken from the manifest or the file has its control characters and
  bidirectional overrides escaped, and each word is cut at 80 characters,
  before it enters a message.

## 6. Threat model

The macro runs on the developer's machine and in CI, at compile time. Its input
is a manifest file that the application chose. The file may come from another
party, such as a shared vocabulary. It adds no network input and no runtime
input.

| Threat | Mitigation |
|---|---|
| Manifest text runs as code at compile time. | No source text is built and nothing is evaluated from the manifest. Values enter the syntax tree as literals. |
| Manifest names create atoms without limit. | Atoms are created at compile time only, from names that passed the validator. Their number is bounded by the file. |
| A manifest name replaces another module. | The existing-module check and the dedicated namespace (section 4). The risk of a later-compiled module remains, with a compiler warning. |
| Manifest text writes terminal escapes or CI workflow commands into a log. | Every piece of manifest text in a message is escaped (control characters, U+0085, U+2028, U+2029 and bidirectional overrides) and each word is cut at 80 characters (section 5). Tested with ESC, newlines and line separators in names. |
| A small file stalls the compiler. Nested list defaults double the work per level: under 2 KB can take minutes. | A new manifest rule (`spec/manifest.md` 2.4): a default may expand to at most 10000 JSON values, and all defaults together to 100000. Go and Elixir count this without decoding the defaults. The count takes time proportional to the file: an empty object adds its struct's summed defaults, computed once per struct, and counting stops at the limit. Tested with nested and wide defaults. |
| Props decoded at run time expand defaults. Each empty object in a list prop can expand to 10000 values, so 3 KB of props could build 10 million values. | Go and Elixir decode each default once per decode and share the result. For `Halyard.Manifest.decode/4` and Go's `Decode`, the work is then the size of the props plus at most 100000 values for the defaults. In Go, `Result.Value` may share these values, so callers must not modify it. Residual risk: the typed `decode/1` and `encode/1` that the macro defines, and Go's generated code, copy every shared default, so 3 KB of props can still become millions of values there. A server that decodes untrusted props into typed structs should limit their size. |
| A struct that contains itself through a list default makes validation loop forever (Elixir) or overflow the stack (Go). | Defaults are not decoded when the manifest has a cycle. The cycle is reported. |
| A large file makes compilation slow. | Accepted. The application chooses the file. |
| Invalid UTF-8 or a byte order mark crashes the macro without a position. | Error text is made valid UTF-8 before it is shown. A byte order mark has its own message. |
| The `manifest` option reads an unintended file. | The path is a literal in the application's source, which can already read any file. A JSON syntax error shows at most one escaped, cut line. Other errors show escaped names and values from the manifest. |
| A stale build serves old types. | `@external_resource`. |
| A manifest hides repeated keys in a JSON string, which `parse/1` decodes a second time. | The macro requires a top-level object. `parse/1` stops decoding twice. |
| Go and the macro accept different files. | Known differences: Go matches member names without case, keeps the last repeated key and ignores trailing text. The macro refuses all three. Documented in `DESIGN.md` section 7. |

## 7. Existing defects fixed with this work

- `Manifest.parse/1` accepted a JSON string that holds a manifest.
- A struct that contains itself through `halyard.<name>`, in the vocabulary
  `halyard`, passed the cycle check in Elixir and Go.
- A struct that contains itself through a list default made validation loop
  forever in Elixir and overflow the stack in Go.
- Nested list defaults could make validation and decoding take minutes.
- Go's validator panicked on a null member or a null struct.
- Decoding props decoded a default again for every object that took it.

When a manifest has a cycle, no default is checked, because decoding one
could loop. The cycle is reported, and other default problems appear once
it is fixed.

## 8. Baseline

```elixir
defmodule Halyard.Baseline do
  use Halyard.Vocabulary, manifest: "../../priv/halyard.json"
end
```

`elixir/priv/halyard.json` is a copy of `spec/manifests/halyard.json`, because
a Hex package cannot hold files from outside `elixir/`. A test fails when the
two differ, as the Go test does for `go/domain/manifest/halyard.json`.

## 9. Editor support

Tested with ElixirLS 0.31.1 and Elixir 1.20.3, using a small macro that defines
a nested module in the same way:

| Feature | Result |
|---|---|
| Hover on module and function | Docs and specs are shown. |
| Completion of functions and struct fields | Works. |
| Diagnostics for a wrong call | Works. |
| Workspace symbol search | Finds the generated module. |
| Go to definition | Goes to the `use` line. |
| Document symbols | Generated modules are not listed. |

So the main loss is that definition and the file outline do not show the code.
Docs must therefore be complete: each struct and type moduledoc lists its
members with type, default and doc, and names the manifest file. This is more
than the generated code offers today.

Expert, the other current language server, was not tested. Its tracker has an
[issue on definitions in macro code](https://github.com/expert-lsp/expert/issues/853)
for names ending in `?` or `!`. The macro defines no such names.

## 10. Removal

- `go/gen/elixir.go`, `ElixirBaseline`, `TestElixirGolden` and
  `TestElixirBadModule`.
- The `-ex` and `-ex-module` flags, usage text and package comment in
  `go/cmd/halyard`, and their cases in `main_test.go`.
- `elixir/test/support/demo.ex` becomes a `use` of
  `go/gen/testdata/demo.json`.
- The README, `DESIGN.md` and the `Halyard.Manifest.Values` moduledoc.

This breaks users of `gen -ex`. They replace the generated file with the `use`
form and keep the manifest in their application. Module names and functions
stay the same.

## 11. Tests

- The existing `generated_test.exs` assertions pass unchanged.
- Before removal, the macro was compared with the generator on the baseline,
  the demo and an extended manifest: an empty struct, single and listed
  baseline structs, and members named `nil`, `true` and `end`. Modules,
  struct defaults, exports, specs, function docs and the results of
  `decode`, `from_value` and `encode` were equal. Only module docs differ.
- Each row of the error table, with the full message asserted.
- Hostile strings stay literal and are escaped in errors.
- Both length limits, name clashes, an existing module, and recompiling.
- `@moduledoc` before and after `use`.
- An edited manifest recompiles the module. This was checked by hand with
  `mix compile`; there is no automated test.
- The baseline copy equals the spec file.
- `go/gen/testdata/names.json`: names and module names, tested in Go and
  Elixir.

## 12. Costs

- The generated code can no longer be read or reviewed in a diff, and
  `gen -check` no longer applies to Elixir.
- Go to definition shows the `use` line.
- The naming rule exists in Go and in Elixir.
