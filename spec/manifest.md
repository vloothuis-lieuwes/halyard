# Halyard manifests

Version: 1 (`"halyardManifest": 1`). Status: draft. Used by core 2.0 and 2.1.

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
    "blocks": ["card@1"], "markup": ["lane@1"], "links": ["depends@1"]}},
  "decorations": {"surface@1": {"doc": "A background, border and inset.",
    "appliesTo": ["block", "markup"], "props": {
      "variant": {"type": "enum", "values": ["plain", "card", "well"], "default": "plain", "doc": "The kind of surface."}
  }}}
}
```

`spec/schema/manifest.schema.json` describes the shape. `manifests/halyard.json`
is the baseline vocabulary (core section 17).

## 2. Format

### 2.1 Top level

| Member | Required | Meaning |
|---|---|---|
| `halyardManifest` | yes | The manifest format version. Always `1`. |
| `vocabulary` | yes | The vocabulary name. Matches `[a-z][a-z0-9-]*`. |
| `doc` | no | Text for people. |
| `structs` | no | Struct name to struct. |
| `blocks` | no | Type name to block type. |
| `markup` | no | Type name to markup kind. |
| `links` | no | Type name to link kind. |
| `lenses` | no | Type name to lens. |
| `decorations` | no | Type name to decoration (core section 20). |
| `actions` | no | Type name to action kind (core 6.1.3). |

### 2.2 Types

The keys of `blocks`, `markup`, `links`, `lenses`, `decorations` and
`actions` are type names in canonical form, such as `card@1` (core 2.1). A
name MUST appear once in a manifest, across all six maps. The name part of
a type name MUST NOT be a core action kind (`open`, `submit`, `dismiss`)
or a reserved cap name (`edit`, `nav`).

| Member | Meaning |
|---|---|
| `doc` | Text for people. |
| `props` | Member name to member: the props the type takes. |
| `reserved` | Member names that were removed. They MUST NOT be used again. |
| `blocks`, `markup`, `links` | Lenses only. The type names the lens draws. Advisory: a client sets caps per type, and every lens draws the baseline too. |
| `appliesTo` | Decorations only. The items the decoration applies to (2.2.1). |

A lens's `props` are the page's `props` (core section 2). A decoration's
`props` are the `props` of each entry in `decor` (core section 20.1). An
action kind's `props` are the `props` of each action of that kind (core
6.1.3). The `doc` of an action kind MUST say what the kind does and what
data, if any, leaves the client.

#### 2.2.1 appliesTo

`appliesTo` is a list of targets. A target is `block` (every block), `markup`
(every markup entry), or a type name in canonical form, such as `lane@1`.
The decoration applies to an item when a target matches it. When
`appliesTo` is absent, the decoration applies to every block and every
markup entry. A decoration never applies to a link, a lens or another
decoration.

The list MUST NOT be empty and MUST NOT list a target twice. A type name in
it MAY belong to another vocabulary. When it belongs to a manifest of the
same set (section 3), it MUST be a block type or a markup kind.

### 2.3 Structs

A struct is a named record type that members can use. Its key matches
`[a-z][a-z0-9-]*`.

| Member | Meaning |
|---|---|
| `doc` | Text for people. |
| `members` | Member name to member. |
| `reserved` | Member names that were removed. |

A struct is frozen once released: a change that breaks its readers needs a
new struct name (section 5). Struct `halyard.field` is fixed for core 2.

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
| `halyard.<struct>` | an object, decoded against a struct of the baseline |

`T` in `list<T>` is any type except a list: `list<list<...>>` is not
allowed. A struct MUST NOT contain itself, directly or through other
structs or lists. In the baseline vocabulary, `halyard.<struct>` names a
struct of the same manifest, so it counts.

### 2.6 Validity

A manifest is valid when it follows 2.1 to 2.5 and:

- every type name, struct name and member name matches its grammar;
- every struct a member names exists;
- no name in `reserved` is also a member of the same type or struct, and
  `reserved` has no duplicates.

## 3. Catalog

A server uses a set of manifests: the baseline first, then the others. The
set is valid when every manifest is valid and no type name appears twice in
the set, in any kind. Two manifests MUST NOT have the same `vocabulary`.
Every type name in an `appliesTo` that the set defines MUST be a block type
or a markup kind.

The catalog (core 18.1) lists every type of the set. `GET {base}/manifests`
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
| Change the vocabulary name or the manifest format version | breaking |

A decoration's props, and an action kind's props, follow the same rules as
any type's members. A
target that is removed from `appliesTo` does not narrow it when a category
that is still listed covers it, such as `lane@1` replaced by `markup`.

Struct members follow the same rules as type members. A struct member
going optional to core is breaking; core to optional is ok. A change to a
struct is judged once, under the struct. It applies to every type that
uses the struct.

The `diff` tool prints one line per finding: the verdict, the type or
struct, the member when there is one, and the rule. It exits with a
nonzero status when a finding is breaking.
