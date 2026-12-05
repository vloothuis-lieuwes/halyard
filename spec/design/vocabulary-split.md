# Design: qualified type names and the vocabulary split

Status: accepted (2026-12-05). Section 8 records the design review.

## 1. Summary

`halyard-components` splits into a core set and optional extras. Each set
is a vocabulary with its own manifest and its own package. No vocabulary
is special: every type name carries its vocabulary, the baseline included.

```text
halyard.entry@1        baseline
halyard-ui.board@1     core set
charts.bar@1           an extra
acme.ticket@1          a third party
```

Halyard is pre-v1, so every existing type is renamed. There is no
compatibility rule for bare names and no defaulting rule.

## 2. Names

### 2.1 Type names

A type name is `vocab.name@major`, and this canonical form is the only
accepted form:

- `vocab` and `name` each match `[a-z][a-z0-9-]*`.
- `major` is a positive integer without leading zeros, at most 9 digits.
- There is exactly one `.` and one `@`, and the `.` comes first.
- `vocab` equals the `vocabulary` of the manifest that defines the type.

The rule that `name` alone means `name@1` is removed everywhere. Names are
equal when they are equal byte for byte. The **name part** is the text
between `.` and `@`. It is defined once in core 2.1, and core 5 and
manifest 6.2 and 6.3 refer to it.

A value that does not match names no type. Shared vectors cover at least
`a.b.c@1`, `.x@1`, `x.@1`, `x.y@`, `x.y@01`, `X.y@1`, `x.y@1@2` and
`x.y`.

### 2.2 Core words

Only words the core owns are bare, and none of them is a type:

- **Core action kinds** match `[a-z][a-z0-9-]*` exactly: `open`, `submit`,
  `dismiss`.
- **Core caps** are a closed list in core 18.2: `edit@1`, `nav@1`,
  `many@1`, `upload@1`. A future core cap is added to that list.

An action `kind` is a core kind when it matches the core-kind grammar, and
a vocabulary kind when it is a type name. Anything else is not offered.
The paragraph about `open@1` and the defaulting exception in core 6.1.1
go away. No vocabulary can define a bare name, because of the grammar, so
the rules that reserve these names in manifests go away too.

### 2.3 Caps

A cap is a type name or a core cap. A server ignores a well-formed bare
`name@major` that is not a core cap it knows, so the core can add caps
later. Anything else gives 400.

A client no longer sends the list itself on every request. Qualified
names make it too long: 256 names of about 26 bytes need about 6.6 KB, in
the same request line as `path`. Section 2.5 says how a client sends a
short token instead.

### 2.4 Inside a manifest

- The keys of `blocks`, `markup` and the other type maps stay short
  (`board@1`). The qualified name is `vocabulary` + `.` + key.
- Every other reference to a type is qualified, also within the same
  manifest: `appliesTo`, a lens's `blocks`, `markup` and `links`, and
  fallback `to`. A bare reference is invalid.
- A member type is a struct name of the same manifest (`span`), a
  qualified struct name (`halyard-ui.span`), or `list<...>` of either. A
  struct name never contains `@`. Manifest 2.5 restates its table this
  way. `halyard.field` is no longer a special case.
- A name appears once across the seven type maps of a manifest, as today.
  Uniqueness across manifests follows from unique vocabulary names; core
  16 and manifest 3 are rewritten to say so.

### 2.5 Sending caps

The rule keeps the plain list as the canonical form of caps, and both
keep the rule that an absent or empty `caps` means the baseline only, so
the outline client needs no token. Caps stay in the query, because
`EventSource` cannot send headers. A client builds its caps from its
registry at runtime, so there is no build step.

#### Client hash, with `POST {base}/caps` on a miss

1. The client computes a hash of its caps in canonical form: names in
   canonical form, sorted by code point, duplicates removed, joined with
   `,`, hashed with SHA-256, cut to 128 bits, encoded as base64url
   without padding. The token is `h:` and the 22 characters.
2. Every `page`, `submit` and `stream` request carries `caps=<token>`.
   The client starts optimistically with its own hash.
3. A server that does not know the token answers with a Problem of type
   `caps-unknown`, before it acts on the request, so a retried `submit`
   is safe.
4. The client sends `POST {base}/caps` with `{"caps": [...]}` in the body.
   The server answers `{"caps": "<token>"}`. The client retries the
   original request with that token, uses it from then on, and MAY store
   it keyed by server and build.

The returned token is opaque to the client: at most 64 characters of the
base64url alphabet and `:`. It may differ from the client's hash. The
server decides what it stands for, within one rule: **a token stands for
a subset of the posted caps**. The server never answers with a token for a
type the client did not list, so caps never fail open.

Server rules:

- The body is at most 64 KB and holds at most 1024 names. Names follow
  the grammar of 2.3; unknown names are ignored.
- The server keeps **pinned profiles**: caps lists it knows, keyed by
  their canonical hash, for example exported by the client packages and
  loaded at deploy time. They are never evicted. The empty profile
  (baseline only) is always pinned.
- On a POST, the server answers with one of:
  - the client's own hash, when it matches a pinned profile or the server
    stores the list (see modes);
  - otherwise the token of the **largest pinned profile that is a subset
    of the posted list**. The client then gets fewer types, and the normal
    fallback covers the rest.
- Before storing a list under its hash, the server recomputes the hash
  from the posted list. A server never stores a list under a hash that
  the client chose.
- The server stores, under the hash of the posted list, only the names
  its catalog or the core defines. An entry is therefore at most as large
  as the catalog, however large the post. The default LRU holds 4096
  entries in open mode and 256 in mixed mode, in Go and Elixir. Worst case
  in open mode: 4096 entries times the catalog's names.
- `POST {base}/caps` needs no sign-in. Deployments SHOULD rate limit it;
  the libraries do not.

The operator chooses a mode. The protocol is the same in all three, so a
client never knows which one is in use.

| Mode | Stores | A client with an unknown list gets | Use |
|---|---|---|---|
| Open (default) | Pinned profiles + a size-bounded LRU | Its exact caps, cached under its hash | Everything works out of the box: development, new builds, third-party clients. Risk: V10. |
| Mixed | Pinned profiles + a small LRU; snaps when the LRU is full | Exact caps, or a subset profile under load | Production that tolerates degrading under attack. |
| Closed | Pinned profiles only | The largest subset profile | Production with known clients. Nothing to fill. New builds degrade until pinned. |

A server can start open and move to mixed or closed later without any
client change.

Properties: a fixed 22 characters per request with a client hash. In the
common case there are no extra round trips. Server state is bounded by
the LRU size (open, mixed) or the number of profiles (closed). Logs show a
token, so the server logs the list or profile it stands for.

## 3. Dependencies between vocabularies

A manifest gains `requires`: a list of vocabulary names.

```json
{"halyardManifest": 1, "vocabulary": "charts", "requires": ["halyard-ui"]}
```

Type majors already show what breaks, so `requires` has no version.

- `halyard` is always implied and MUST NOT be listed.
- A manifest MAY reference a struct or type of another vocabulary only
  when that vocabulary is `halyard` or is in `requires`. One exception:
  `appliesTo` MAY name a type of any vocabulary, and a target that does
  not resolve in the set is ignored. Without the exception, a core
  decoration could not target types of an extra.
- Fallback `to` is a type of the same manifest, of `halyard`, or of a
  vocabulary in `requires`. The last-resort names in manifest 6.4 become
  `halyard.entry@1`, `halyard.section@1` and `halyard.related@1`.
- `requires` MUST NOT form a cycle. Struct references MUST NOT form a
  cycle across manifests.
- A set is valid only when every required vocabulary is in it, and every
  cross-vocabulary reference other than `appliesTo` resolves to a type or
  struct of the set.
- A client lists caps only for vocabularies whose `requires` it has
  (new rule in core 18.4).
- `requires` is allowed in `vocabulary.json` of a source tree (manifest
  7). That section also gains the missing `actions/` and `regions/`
  directories.

Compatibility (manifest 5): adding an entry to `requires` is breaking,
because it changes which sets are valid. Removing one is ok. Renaming the
vocabulary is breaking, because it renames every type.

The catalog orders manifests as follows: the baseline first, then the
others in code-point order of their vocabulary name. `/manifests` shows
`requires` as part of each manifest. The catalog does not.

`halyard` names the baseline only. A set with another manifest named
`halyard` is invalid. The prefix `halyard-` is reserved for first-party
vocabularies.

## 4. Where the line falls

The test: a type is **core** when every first-party client (Lit, Swift,
TUI) renders it and it needs no runtime dependency beyond the Halyard
runtime. Everything else is an extra. Extras may require core. Core never
requires an extra.

| Type | Set |
|---|---|
| Blocks `card`, `header`, `row`, `text` | core |
| Markup `group`, `lane`, `part`; link `depends` | core |
| Lenses `item`, `table`, `board` | core |
| Decorations `surface`, `shade` | core |
| Regions `sidebar`, `flyout`, `inspector` | core (not yet in the released manifest) |
| Block `bar` | `charts` |
| Lens `timeline` | `timeline` |
| Calendar, markdown, dashboard | one extra each |
| Menu, tabs, thread, claims, follow | open: Lit code exists, no manifest entry yet |

The fallback of a core type must not route through a type that moves to
an extra.

The core vocabulary is named `halyard-ui`, under the reserved prefix.

## 5. Packages

One repository (`halyard-components`), npm workspaces, versions in
lockstep while pre-v1.

| Package | Contents |
|---|---|
| `@sourcehaven/halyard` | Runtime, baseline renderers, baseline manifest. |
| `@sourcehaven/halyard-ui` | Core set. |
| `@sourcehaven/halyard-charts`, `-timeline`, ... | One extra each, with its own runtime dependencies. |

An extra declares a peer dependency on each package it `requires`.

Each package exports a vocabulary object: its manifest, its renderers and
its stylesheet. Importing a package registers nothing.

```ts
import { createApp } from '@sourcehaven/halyard/lit/app';
import ui from '@sourcehaven/halyard-ui';
import charts from '@sourcehaven/halyard-charts';

createApp({ vocabularies: [ui, charts] });
```

The registry, at start-up, throws when:

- two vocabularies have the same name, or one is named `halyard` (the
  runtime registers the baseline first);
- a vocabulary's `requires` is not registered;
- a renderer or action kind is keyed by a type not declared in that
  vocabulary's own manifest.

The app derives `caps` from the registry. Nobody writes caps by hand.
Developer reports name a type by its full qualified name.

Swift: one SwiftPM package, one product per vocabulary. Go: one package
per vocabulary. Elixir: manifests in `priv`. Servers load manifests from
the same packages (`embed`, `priv`, a JSON export in npm) and choose
their set explicitly.

## 6. Client tolerance

A client never breaks on content it does not understand. Core 18.4, 19,
20.3, 10.2 and 6.1.1 already say what it does: an unknown block type,
markup kind or link kind becomes a placeholder with its label; an
unknown lens gives the outline; an unknown decoration is left out; an
unknown region entry is ignored; an unknown action kind is not offered.
The page stays valid, and the client reports the item. This design adds:

- A type of a vocabulary the client never registered is an unknown type
  like any other.
- Every future catalog kind MUST define what a client does with an
  unknown entry, in `manifest.md`. For example, an unknown input type
  becomes `text`, and an unknown text format becomes plain text.
- A stale token, a snapped profile or a server bug in caps makes a page
  poorer, never broken.
- Tolerance protects the client, not the content. The server carries
  must-see content into the baseline only for types outside the caps
  (core 18.3). Caps that claim a type the client cannot render show a
  label where content should be. That is why a token always stands for
  a subset of the posted caps.

## 7. Threat model

| # | Threat | Impact | Mitigation | Residual |
|---|---|---|---|---|
| V1 | A package registers a vocabulary named like another, for example `halyard`, and replaces its renderers. | A renderer that drops content, leaks props or draws its own controls. | The registry refuses duplicate names and `halyard`; the runtime registers the baseline first. | A malicious dependency can run any code in the page. That is supply chain, outside the protocol. |
| V2 | A vocabulary ships renderers or action kinds for types it does not own, such as `halyard.entry@1`. | The same as V1, with a valid name. | The registry accepts renderers only for types in the vocabulary's own manifest. | None beyond V1. |
| V3 | Two third parties pick the same vocabulary name. | A server cannot load both; a client refuses one. | Detected at start-up on both sides. No silent merge. `halyard-` is reserved. | First come, first served; no global registry. |
| V4 | Caps grow past URL limits. | Requests fail before they reach Halyard. | Requests carry a short token (2.5). The full list travels only in a POST body. | None. |
| V10 | An attacker posts many junk lists to fill the cache, or tries to store a wrong list under a real build's hash. | Memory use; legitimate clients pay extra POSTs; with a wrong list, a build gets types it cannot render. | The server only stores a list under the hash it computes itself; it keeps only names its catalog defines; pinned profiles are never evicted; the LRU is bounded (4096 entries in open mode, 256 in mixed). Mixed mode snaps to profiles under load; closed mode stores nothing. A POST body is at most 64 KiB and 1024 names. | The libraries have no rate limit; a deployment adds one. Open mode: unpinned clients may pay extra POSTs under attack. Several instances each keep their own LRU, so behind a load balancer a client may get `caps-unknown` once per instance; pinned profiles are the same on every instance and avoid this. In Elixir one process serialises every post and LRU touch, so a flood of posts slows token posts for everyone (lookups read ETS directly and are not slowed); a deployment's rate limit bounds this. |
| V11 | A caps token identifies a user. | Tracking across sessions. | The token depends only on the build, so every client of a build sends the same value. | A rare build is more identifying. Same as today's list. |
| V12 | A snapped or server-chosen token covers a type the client cannot render. | The client gets content it cannot draw. | A token always stands for a subset of the posted caps. The empty profile guarantees such a subset exists. Shared vectors test subset selection. | A server bug. |
| V5 | Libraries parse names differently (`a.b.c@1`, `.x@1`). | Validation and rendering disagree. | One grammar, canonical form only, shared vectors run by every library. | Library bugs. |
| V6 | A third-party action kind such as `acme.open-url@1` passes for a core kind in UI or logs. | A user or developer trusts a client-local effect. | Kinds are qualified; developer reports show the vocabulary; core 6.1.4 rules apply unchanged. | Users do not see kind names. |
| V7 | A third-party decoration targets `halyard.entry@1` and hides baseline content. | The user cannot see what they must see (core 18.3). | Core 20 already forbids decorations from changing visibility. Core 20 restates that this holds across vocabularies. | A renderer bug. |
| V8 | `requires` pulls a heavy or malicious package in transitively. | Larger bundles; supply chain. | Dependencies are explicit peers, never bundled. | The same as V1. |
| V9 | The server's set has a vocabulary whose `requires` the client lacks. | None new. | The client lists no caps for it (core 18.4), so the server falls back. | None. |

## 8. Review findings

The design review raised 24 points. This section records where each one
went.

| # | Point | Decision |
|---|---|---|
| 1, 12 | Defaulting rule and canonical form | Removed; canonical form only; vectors (2.1). |
| 2, 4 | Caps grammar; reserved caps | Closed list of core caps; unknown bare caps ignored (2.2, 2.3). |
| 3 | Action kind detection | Core-kind grammar or type name; else not offered (2.2). |
| 5, 23 | `requires` versions | A list of names; peers in npm (3, 5). |
| 6, 9 | Set validity | References must resolve; client rule in 18.4 (3). |
| 7 | `appliesTo` across vocabularies | Stated exception; unresolved targets ignored (3). |
| 8 | Fallback targets | Same, `halyard` or required; 6.4 renamed (3). |
| 10, 11 | References inside a manifest | Qualified except map keys; struct grammar (2.4). |
| 13 | Link default label | "Name part" defined once (2.1). |
| 14 | Catalog order | Baseline, then code-point order (3). |
| 15 | Uniqueness wording | Rewritten (2.4). |
| 16 | Compatibility of `requires` | Rows added (3). |
| 17 | Source trees | `requires` in `vocabulary.json`; missing directories (3). |
| 18 | Reserved names | `halyard` and `halyard-` reserved (3). |
| 19 | Caps size | A short token instead of the list (2.5). |
| 20, 21 | Threat model; type ownership | V2, V6 to V12 (7); registry rule (5). |
| 22 | Split | Testable criterion and table; menu and the rest open (4). |
| 24 | Change list | Extended (8). |

## 9. Rejected

- **Bare names for the baseline.** It makes one vocabulary special and
  reserves names across vocabularies.
- **A defaulting rule (`x.y` means `x.y@1`).** Pre-v1, one form is
  simpler for every parser.
- **A version in `requires`.** Type majors already carry breakage.
- **Caps in a header.** `EventSource` cannot send headers.
- **The full list on every request**, plain or grouped by vocabulary. It
  is wasteful and grows with the number of types.
- **Ordinals in manifests.** Stateless, but every author must number
  types, and the size still grows with the number of vocabularies.
- **Vocabulary versions as caps.** Needs manifest versions.
- **A server-issued session token.** Needs a setup call on every start
  and ties caps to sessions. The client hash gets the same effect with a token
  every client of a build shares.
- **A Bloom filter.** False positives make caps claim types the client
  cannot render (section 6).
- **A bitset against the catalog.** The catalog would gain a content
  fingerprint, and each request would carry `<fingerprint>.<bits>`, one
  bit per non-baseline catalog entry. It is stateless and has nothing to
  fill, but its size grows with the server's catalog (about 100
  characters at 500 entries, more with many decorations), a narrow client
  pays for the whole catalog, catalog order becomes normative, and every
  catalog change makes clients fetch again. The client hash stays at 22
  characters, and the operator modes bound the cache risk.
- **Relying on HTTP/2 header compression.** Needs caps in a header or a
  cookie, and HTTP/2 or later.
- **A prefix convention (`hc-board@1`).** Nothing enforces it.
- **Subpath exports in one package.** Every extra's dependency would
  become an optional peer of one package.
- **Side-effect registration on import.** Caps would depend on import
  order and tree shaking.

## 10. Changes

- Spec `core.md`: 2.1, 4, 5, 6.1.1, 6.2, 10.2.1 and region examples, 14
  (history note), 16, 17, 18.1 to 18.4 (caps tokens, `POST {base}/caps`,
  `caps-unknown`), 20.
- Spec `manifest.md`: 2.1 (`requires`), 2.2, 2.2.1, 2.5, 3, 4.4, 5, 6.1 to
  6.5, 7; schemas; every vector, scenario and fixture renamed; new name
  vectors.
- Go, TypeScript, Elixir, Swift: name parser, caps parser, caps tokens
  and `POST {base}/caps` with pinned profiles and modes (2.5), a manifest
  rule that every catalog kind defines its unknown-entry behaviour (6),
  manifest loading with `requires`, set validation, baseline renamed to
  `halyard.*`, catalog order.
- `halyard-components`: split into workspaces, one manifest per
  vocabulary, vocabulary objects, registry checks, derived caps.
