# Halyard manifests

Version: 1 (`"halyardManifest": 1`). Status: draft. Used by core 2.0 and 2.1.
Tools of v0.1.x do not read the `fallback` member (section 6).

A manifest describes one vocabulary: its structs, block types, markup
kinds, link kinds, lenses, decorations and action kinds, and the props
each one takes.
Tools read manifests to build the catalog, to check that a page is well
formed, to generate code, and to check that a new version of a vocabulary
does not break its readers.

The key words MUST, MUST NOT, SHOULD and MAY are used as in RFC 2119.

## 1. Example

```json
{
  "halyardManifest": 1,
  "vocabulary": "demo",
  "doc": "A small demo vocabulary.",
  "structs": {
    "span": {"doc": "A time span.", "members": {
      "start": {"type": "string", "role": "core", "doc": "First day."},
      "end": {"type": "string", "default": "", "doc": "Last day. Empty: open."}
    }}
  },
  "blocks": {
    "card@1": {"doc": "A card on a board.", "props": {
      "fields": {"type": "list<halyard.field>", "default": [], "doc": "Fields to show."},
      "tone": {"type": "enum", "values": ["neutral", "warning"], "default": "neutral", "doc": "Colour hint."},
      "span": {"type": "span", "doc": "When the work happens."}
    }, "reserved": ["title"]}
  },
  "markup": {"lane@1": {"doc": "A board column.", "props": {
    "count": {"type": "integer", "default": -1, "doc": "Items in the lane. -1: unknown."}
  }}},
  "links": {"depends@1": {"doc": "The source waits for the target."}},
  "lenses": {"board@1": {"doc": "Columns of cards.", "props": {},
    "blocks": ["demo.card@1"], "markup": ["demo.lane@1"], "links": ["demo.depends@1"]}},
  "decorations": {"surface@1": {"doc": "A background, border and inset.",
    "appliesTo": ["block", "markup"], "props": {
      "variant": {"type": "enum", "values": ["plain", "card", "well"], "default": "plain", "doc": "The kind of surface."}
  }}}
}
```

`spec/schema/manifest.schema.json` describes the shape. `manifests/halyard/`
is the source tree of the baseline vocabulary (core section 17), and
`manifests/halyard.json` its bundle (section 7).

## 2. Format

### 2.1 Top level

| Member | Required | Meaning |
|---|---|---|
| `halyardManifest` | yes | The manifest format version. Always `1`. |
| `vocabulary` | yes | The vocabulary name. Matches `[a-z][a-z0-9-]*`. `halyard` names the baseline only. Names that start with `halyard-` are reserved for first-party vocabularies. |
| `requires` | no | The other vocabularies this one refers to: a list of vocabulary names, without duplicates (2.7). |
| `doc` | no | Text for people. |
| `structs` | no | Struct name to struct. |
| `blocks` | no | Type name to block type. |
| `markup` | no | Type name to markup kind. |
| `links` | no | Type name to link kind. |
| `lenses` | no | Type name to lens. |
| `decorations` | no | Type name to decoration (core section 20). |
| `actions` | no | Type name to action kind (core 6.1.3). |
| `regions` | no | Type name to region type (core 10.2). |

### 2.2 Types

The keys of `blocks`, `markup`, `links`, `lenses`, `decorations`,
`actions` and `regions` are short type names: a name part and a major,
such as `card@1`. The type's full name puts the manifest's `vocabulary`
in front: in a manifest with `"vocabulary": "demo"`, the key `card@1`
defines `demo.card@1` (core 2.1). A short name MUST appear once in a
manifest, across all seven maps.

Every other reference to a type is a full type name, also within the same
manifest: a target in `appliesTo`, a lens's `blocks`, `markup` and
`links`, and a fallback's `to`. A short name there is an error.

| Member | Meaning |
|---|---|
| `doc` | Text for people. |
| `props` | Member name to member: the props the type takes. |
| `reserved` | Member names that were removed. They MUST NOT be used again. |
| `blocks`, `markup`, `links` | Lenses only. The type names the lens draws. Advisory: a client sets caps per type, and every lens draws the baseline too. |
| `appliesTo` | Decorations only. The items the decoration applies to (2.2.1). |
| `fallback` | Block types, markup kinds, link kinds and region types only. How the type becomes an older type (section 6). |

A lens's `props` are the page's `props` (core section 2). A decoration's
`props` are the `props` of each entry in `decor` (core section 20.1). An
action kind's `props` are the `props` of each action of that kind (core
6.1.3). The `doc` of an action kind MUST say what the kind does and what
data, if any, leaves the client.

A region type's `props` are the `props` of each region entry of that type
(core 10.2.1). Its `doc` MUST say what the region is for and where it goes
on a wide screen, what it becomes on a small screen, how it draws its
region stack, and whether navigation from it pushes onto the screen stack
or resets it (core 10.2.5).

#### 2.2.1 appliesTo

`appliesTo` is a list of targets. A target is `block` (every block), `markup`
(every markup entry), `page` (every page, core 20.4), or a full type name,
such as `demo.lane@1`.
The decoration applies to an item when a target matches it. When
`appliesTo` is absent, the decoration applies to every block and every
markup entry, and to no page. A decoration never applies to a link, a lens
or another decoration.

The list MUST NOT be empty and MUST NOT list a target twice. A type name in
it MAY belong to any vocabulary, also one that is not in `requires`: a
decoration can target types of optional vocabularies. A target that no
manifest of the set defines matches nothing. When it belongs to a manifest
of the set (section 3), it MUST be a block type or a markup kind.

### 2.3 Structs

A struct is a named record type that members can use. Its key matches
`[a-z][a-z0-9-]*`.

| Member | Meaning |
|---|---|
| `doc` | Text for people. |
| `members` | Member name to member. |
| `reserved` | Member names that were removed. |

A struct is frozen once released: a change that breaks its readers needs a
new struct name (section 5).
A struct name never contains `@` or `.`.

### 2.4 Members

A member name matches `[a-z][A-Za-z0-9]*`.

| Member | Meaning |
|---|---|
| `type` | The member type (2.5). |
| `role` | `core`, or absent for optional. |
| `default` | The value an optional member reads as when it is missing or bad. |
| `values` | For `enum` and `list<enum>`: the allowed strings, at least one, no duplicates. |
| `doc` | Text for people. |

Rules:

- A core member MUST NOT have a `default`.
- An optional member MUST have a `default`, unless its type is a struct.
  A struct-typed optional member MUST NOT have one: its default is absent.
- A `default` MUST decode against the member's type without problems
  (section 4). An enum default MUST be one of `values`.
- A `default` MUST NOT expand to more than 10000 JSON values, and all
  defaults of a manifest together MUST NOT expand to more than 100000. A
  value counts 1, a list adds its items, and an object adds, for each
  member of its struct, the larger of the given value and the member's
  default, expanded in the same way. A few nested list defaults can
  otherwise expand to millions of values.
- `values` MUST appear on `enum` and `list<enum>` members, and on no others.

### 2.5 Member types

| Type | JSON value |
|---|---|
| `string` | a string |
| `integer` | a number with no fraction, from -2^53 to 2^53 inclusive |
| `number` | a number |
| `boolean` | `true` or `false` |
| `enum` | a string listed in `values` |
| `list<T>` | an array whose elements are of type `T` |
| `<struct>` | an object, decoded against the struct named in this manifest |
| `<vocab>.<struct>` | an object, decoded against a struct of vocabulary `<vocab>`, which is `halyard` or in `requires` (2.7) |

`T` in `list<T>` is any type except a list: `list<list<...>>` is not
allowed. A struct MUST NOT contain itself, directly or through other
structs or lists, also across manifests. `<vocab>.<struct>` with the
manifest's own vocabulary names a struct of the same manifest.

### 2.6 Validity

A manifest is valid when it follows 2.1 to 2.5 and:

- every type name, struct name and member name matches its grammar;
- every struct a member names in the same manifest exists;
- no name in `reserved` is also a member of the same type or struct, and
  `reserved` has no duplicates;
- every reference to another vocabulary, other than in `appliesTo`, names
  `halyard` or a vocabulary in `requires`.

### 2.7 requires

`requires` lists the vocabularies whose types or structs the manifest
refers to. `halyard` is always implied and MUST NOT be listed, nor the
manifest's own vocabulary. `requires` has no version: the majors of type
names already say what breaks.

## 3. Catalog

A server uses a set of manifests: the baseline first, then the others in
code-point order of their `vocabulary`. The set is valid when:

- every manifest is valid;
- no two manifests have the same `vocabulary`, and only the baseline is
  named `halyard`;
- every vocabulary in a `requires` is in the set, and `requires` forms no
  cycle;
- every reference to another vocabulary, other than in `appliesTo`,
  resolves to a type or struct of the set, of the right kind;
- every type name in an `appliesTo` that the set defines is a block type
  or a markup kind.

Type names are unique across the set because each includes its
vocabulary. The catalog (core 18.1) lists every type of the set. `GET {base}/manifests`
answers `{"manifests": [...]}` with every manifest of the set, the baseline
first.

## 4. Decoding props

A reader decodes a type's `props` against the type's members. Decoding is
tolerant: it gives a value for every member, a list of problems, and
whether the props are valid.

### 4.1 Result

- `value`: an object with every declared member. Members that are missing
  or bad take their default. A struct-typed optional member that is
  missing or bad is absent from `value`. A core member that is missing or
  bad is absent too.
- `problems`: a list of `{"path", "code"}`. `path` is a JSON pointer into
  `props`, such as `/fields/1/label`. `code` is one of:
  - `missing`: a core member is absent;
  - `type`: the JSON type is wrong, or an integer has a fraction or is out
    of range;
  - `value`: a string is not one of the enum's `values`.
- `ok`: `false` when a core member of the type is missing or bad. The item
  is then drawn as unsupported (core section 13).

### 4.2 Rules

A reader decodes a JSON value `v` against a type `T` at a path:

1. A scalar type (`string`, `integer`, `number`, `boolean`) accepts a value
   of that JSON type. `integer` also needs a number with no fraction in
   range. Otherwise the value is bad, with code `type`.
2. `enum` accepts a string in `values`. A string that is not listed is bad
   with code `value`. Any other JSON type is bad with code `type`.
3. `list<T>` accepts an array. Each element is decoded against `T` at
   `<path>/<index>`. A bad element is dropped and its problems are kept.
   The list itself stays good. A value that is not an array is bad, with
   code `type`.
4. A struct accepts an object, decoded member by member as in rule 5. The
   struct is bad when one of its core members is missing or bad. A value
   that is not an object is bad, with code `type`.
5. For each member, in code point order of member names, at `<path>/<name>`:
   - absent: a core member is missing (code `missing`, and the enclosing
     struct or props fail); an optional member takes its default;
   - present and good: the decoded value is kept;
   - present and bad: its problems are kept; a core member fails the
     enclosing struct or props, an optional member takes its default.
6. Members that are not declared are ignored. They are not problems.

`props` itself is decoded as a struct whose members are the type's props.
An absent `props`, or one that is not an object, decodes as `{}`.

Problems appear in decoding order: members in code point order, list
elements in index order, depth first.

### 4.3 Encoding

A writer that encodes a typed value writes every member, defaults
included. A struct-typed optional member that is absent is left out.
Readers that do not know the type, such as an unsupported placeholder, can
still read the raw props.

### 4.4 Strict checking

A server MAY check every page it sends against its manifests and the
request's caps, for development and tests. Then these are errors: a type
outside the caps and the baseline, a type not in the catalog, a prop that
is not declared, and any decoding problem. For actions, these are errors
too: a missing or unknown `kind`, a member that does not belong to the
action's kind (core 6.1), an action of kind `open` without `to`, and a
gesture action of a kind other than `open` or `submit`. The same holds for each
decoration, and a decoration on an item it does not apply to is an error
too. A server MUST NOT send the list of errors to the client. It logs them
and answers a generic error.

## 5. Compatibility

A new version of a manifest is compared with the last released version.
Each difference is a finding. A finding is **ok** or **breaking**. A
breaking change to a type needs a new major version of the type instead.
For a struct it needs a new struct name.

Docs never break: changes to `doc` are not findings.

| Change | Verdict |
|---|---|
| Add a type or a new major version of a type | ok |
| Add a struct | ok |
| Add an optional member | ok |
| Add an enum value to an optional member | ok |
| Remove an enum value from an optional member | ok |
| Remove an optional member and add its name to `reserved` | ok |
| Core to optional (the member gains a default) | ok |
| Change the types a lens lists | ok |
| Add a decoration or a new major version of a decoration | ok |
| Add an action kind or a new major version of an action kind | ok |
| Widen a decoration's `appliesTo`: add a target, or remove `appliesTo` | ok |
| Add, change or remove `fallback` | ok |
| Remove a vocabulary from `requires` | ok |
| Remove an optional member without reserving its name | breaking |
| Change an optional member's default | breaking |
| Change an optional member's type, including a list's element type | breaking |
| Add a core member | breaking |
| Remove a core member | breaking |
| Change a core member's type, including a list's element type | breaking |
| Add an enum value to a core member | breaking |
| Remove an enum value from a core member | breaking |
| Optional to core | breaking |
| Remove a type | breaking |
| Remove a decoration version | breaking |
| Remove an action kind version | breaking |
| Narrow a decoration's `appliesTo`: remove a target, or add `appliesTo` where it was absent | breaking |
| Remove a struct | breaking |
| Use a reserved name as a member | breaking |
| Remove a name from `reserved` | breaking |
| Add a vocabulary to `requires` | breaking: it changes which sets are valid |
| Change the vocabulary name or the manifest format version | breaking: a new name renames every type |

A decoration's props, and an action kind's props, follow the same rules as
any type's members. A
target that is removed from `appliesTo` does not narrow it when a category
that is still listed covers it, such as `demo.lane@1` replaced by `markup`.

Struct members follow the same rules as type members. A struct member
going optional to core is breaking; core to optional is ok. A change to a
struct is judged once, under the struct. It applies to every type that
uses the struct.

Clients ignore `fallback` (section 6), so no change to it breaks a
reader. The `diff` tool still reports it as an ok finding.

The `diff` tool prints one line per finding: the verdict, the type or
struct, the member when there is one, and the rule. It exits with a
nonzero status when a finding is breaking.

## 6. Fallback

A server sends only types in the caps and the baseline (core 18.3). A
type's `fallback` says how the server turns an item of that type into an
older type or a baseline type, so a provider can build pages in the
newest types only. `spec/notes/type-fallback.md` gives the reasons.

Clients ignore `fallback`. It never appears on the wire.

### 6.1 Entries

```json
"card@2": {"props": {"status": {"type": "enum", "values": ["open", "late"], "default": "open"},
                     "owners": {"type": "list<owner>", "default": []}},
  "fallback": [
    {"to": "demo.card@1", "props": {
      "tone": {"from": "/props/status", "map": {"late": "warning"}, "else": "neutral"},
      "facts": {"each": "/props/owners", "to": {"object": {
        "field": {"value": "owner"}, "label": {"value": "Owner"}, "value": {"from": "/name"}}}}}},
    {"to": "halyard.entry@1", "props": {"text": {"template": "Status: {/props/status}"}}}
  ]}
```

`fallback` is a list of entries, most preferred first.

| Member | Required | Meaning |
|---|---|---|
| `to` | yes | The target type name, in canonical form. |
| `label` | no | An expression for the new label. |
| `props` | no | Target member name to expression. Absent: `{}`. |
| `doc` | no | Text for people. |

Rules:

- Only block types, markup kinds, link kinds and region types have a
  `fallback`.
- The list MUST NOT be empty, MUST NOT have more than 8 entries, and MUST
  NOT name a target twice. No entry names the type itself.
- `to` MUST be a full type name of the same kind, defined by the same
  manifest, by the baseline, or by a vocabulary in `requires`.
- Every key of `props` MUST be a member of the target. Every core member
  of the target MUST be a key of `props`.
- A set MUST NOT contain a fallback cycle.

### 6.2 Expressions

An expression gives one JSON value, or nothing. Its input is
`{"label": <label>, "props": <props>}`:

- `label` is the item's effective label: its `label`, or when that is
  absent or empty, the empty string for a block or markup entry and the
  name part of the kind for a link (core 3, 4, 5). An id is never a
  label (core 3). A region entry has no label; its effective label is the
  empty string, and a fallback cannot change it. A template that adds
  text to an empty label, such as `"{/label}: {/props/title}"`, gives a
  label; the item then has a name (core 3).
- `props` is the item's props decoded against its type (section 4).

An expression is an object with exactly one of these members:

| Member | Other members | Result |
|---|---|---|
| `value` | none | The given JSON value. |
| `from` | `map`, `else` | The value at the pointer, or nothing when it does not resolve. With `map`: a string value that is a key of `map` gives the mapped value; anything else gives `else`, or nothing when `else` is absent. |
| `template` | none | A string, as below. |
| `each` | `to` (required) | The value at the pointer must be an array, else nothing. Each element gives `to` evaluated with the element as input; elements that give nothing are dropped. |
| `object` | none | An object. Each member is an expression. Members that give nothing are left out. |

- The values of `value`, `map` and `else` are JSON literals. `else` needs
  `map`.
- No `each` appears anywhere inside the `to` of an `each`.
- A pointer is a JSON pointer (RFC 6901): the empty string, or `/` tokens
  in which `~` is followed by `0` or `1` only. A token on an array
  resolves only when it is a decimal without leading zeros that is in
  range; `-` never resolves. Inside `each`, a pointer is relative to the
  element.

A template is text read from left to right. `{{` writes `{` and `}}`
writes `}`. Any other `{` starts a pointer that ends at the next `}`. A
`{` without a closing `}`, or any other `}`, is invalid. Each pointer is
replaced by the text of its value: a string as is; a number as ECMAScript
Number::toString writes it (RFC 8785 section 3.2.2.3), so `2.0` is `2`,
`-0` is `0` and `1e21` is `1e+21`; a boolean as `true` or `false`;
anything else, or nothing, as the empty string.

A malformed pointer or template makes the manifest invalid.

### 6.3 Applying an entry

1. Decode the item's props against its type. When `ok` is false, the
   entry fails.
2. Evaluate `props`. A member that gives nothing is left out.
3. Decode the result against the target. When `ok` is false, the entry
   fails. The new props are the decoded `value`, encoded as in 4.3.
4. Evaluate `label`. A string is the new label. Nothing keeps the
   effective label. Any other value fails the entry.

The new label is written out when it differs from the new type's default
label. An absent label stays absent otherwise.

### 6.4 Routes

The **renderable** types are the caps and the baseline. An item of a
renderable type is left as it is. For any other item of type `T`, the
server tries candidate routes in this order, with a budget of 4 steps:

1. each entry of `T`, in order, whose `to` is renderable, as one step;
2. then, for each entry of `T`, in order, whose `to` is not renderable:
   the candidate routes of `to` with the budget less one, each with this
   step in front. A budget of 0 gives no candidates.

It applies the candidates in order, and the first whose steps all succeed
gives the item. Only the first 8 candidates can ever be tried, so a server
builds no more than those. With at most 8 entries per type and 4 steps,
finding them visits at most 4680 entries. It stops after 8 entry
applications per item; a step that two candidates share counts each time. When no candidate succeeds, the
item becomes the **last resort**: `halyard.entry@1`, `halyard.section@1` or `halyard.related@1`
for its kind, with its effective label and no props.

A region entry has no last resort. When no candidate succeeds, the server
removes it (core 10.2.2). It logs this only when a candidate failed, not
when the type has no route.

When no candidate succeeds, the server logs the item id, the step where
it stopped and a reason, never values. With strict checking (4.4) this is an
error.

A route reaches the first renderable target in entry order. List newer
targets first, so the client gets the highest version in its caps.

### 6.5 What changes

A fallback replaces an item's type or kind, `label` and `props`. It keeps
every other member: `id`, `class`, `v`, `parent`, `start`, `end`, `at`,
`from` and `to`, and a region entry's `path`. A decoration that does not apply to the new type
is left out (core 20.2). A fallback never adds, removes or moves an item,
except a region entry with no route (6.4).

Then, for each action whose `target` is a selector (core 6.2), and for
each of its members `type` (over blocks) and `kind` (over markup) with
value `X`:

1. `before` is the set of items whose type was `X`.
2. When `before` is not empty and all its items now have one type `Y`
   that is not `X` (compared as type names), the member becomes `Y`.
   Otherwise it stays as it is.
3. `after` is the set of items whose type is now the member's value.
4. When `before` and `after` differ, or the items of `before` now have
   more than one type, the selector gains the member
   `"unmatched": "fallback"`, so it never matches.

And for each `{props.N}` placeholder in an action's `to` or `until`: when
the value of prop `N` of some rewritten item, read as the placeholder
reads it (a string, or no value), differs after fallback, the
placeholder becomes `{unmatched}` in every action. An unknown placeholder
has no value (core 6.6).

Both are logged, and with strict checking they are errors. So a selector
matches the same items as before, or none, and a placeholder gives the
same value, or none.

### 6.6 Code

A server MAY replace the expressions of a declared step `T -> U` with a
function. It gets the request context and the item (id, type, effective
label, decoded props) and returns a label and raw props. The server goes
on from step 3 of 6.3. An error, a panic or an expired context fails the
step. A function cannot add a step. A server checks at start that each
function's step is declared. A function MUST authorize any data it reads,
as a provider does.

### 6.7 Where it applies

A server applies the fallback to every page a provider returns, before
strict checking and diffing, to the shell's `regions`, and to a page frame
in an outcome. It drops
a patch or edit frame of an outcome that holds an item of a type that is
not renderable, in `blocks`, `markup` or edit `ops`. A stored outcome
then gets the page after the submit.

## 7. Source trees

A **source tree** is a directory from which a tool builds a manifest
document. Authors keep each type in its own file, so a change to one type
is a change to one file. Servers serve, and runtimes embed, the document.
A reader of manifests MUST accept documents and MAY accept source trees.
`spec/design/manifest-source-trees.md` gives the reasons and the threat
model.

```
demo/
  vocabulary.json        {"halyardManifest": 1, "vocabulary": "demo", "doc": "..."}
  structs/span.json
  blocks/card@1.json
  markup/lane@1.json
  links/depends@1.json
  lenses/board@1.json
  decorations/surface@1.json
```

1. `vocabulary.json` is required. It holds only `halyardManifest`,
   `vocabulary`, `requires` and `doc`.
2. The directories `structs`, `blocks`, `markup`, `links`, `lenses`,
   `decorations`, `actions` and `regions` are optional. Each file in one is a map entry of the
   member of that name: the file name without `.json` is the key, and the
   content is the value.
3. Keys follow the rules of section 2, so a type file is named by its
   short name, such as `card@1.json`. `Card@1.json`, `card.json` and
   `demo.card@1.json` are errors.
4. Any other entry is an error: unknown files and directories, nested
   directories, files without `.json`, symbolic links and other
   non-regular files. A tool skips entries whose name starts with `.`.
5. Each file, like a document, is valid UTF-8, holds one JSON value, and
   has no unknown members. The files together are at most 1 MiB, the
   limit of a document.
6. The document built from the tree is validated as a whole.

A **bundle** is the document a tool builds from a tree. `halyard bundle`
writes it deterministically: the same tree always gives the same bytes. A
repository that keeps a bundle next to its tree SHOULD check in CI that
the bundle is current, with `halyard bundle -check`.
