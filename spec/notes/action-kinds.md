# Action kinds

Status: draft after one design review (see the end). Target: core 2.0,
which is still a draft. Breaking for libraries v0.1.x.

## Problem

An action is one object with an optional `to` and an optional
`submit: true` (core 6.1). The combination decides what the action is:

| `to` | `submit` | Meaning today |
|---|---|---|
| yes | no | Navigation: open `to`. |
| no | yes | Submit: send the action id to `POST /submit`. |
| yes | yes | Submit. The action's own `to` is never opened; only `Outcome.to` is. `to` still hides the action when a placeholder has no value. |
| no | no | Allowed. Does nothing. |

This has four costs:

- A submit is a command that writes. A navigation is a link. The shared
  shape suggests one action can be both, and it cannot.
- Members only mean something for one of them. `form`, `touches` and
  `optimistic` apply to a submit. `to` applies to a navigation. The other
  combinations are silently ignored.
- Each new kind of action becomes another boolean. Sibling designs already
  add members that a submit must ignore: `intent`, `dismiss` and `until`
  (navigation note), and a GET-style `form` on a navigation (query-form
  note).
- Some actions are neither. Opening the device's settings or asking for an
  OS permission is done by the client alone. Today the protocol has no
  place for them.

## Goals

- An action says what it is, in one member.
- Each member belongs to a known set of kinds.
- New kinds can be added without new booleans, including kinds that run on
  the client only.
- A client never runs a kind it does not know, and a server never sends
  one.

Non-goals:

- Chaining a client-local action into a submit, such as sending a push
  token after a permission is granted. See "Later".
- What happens to the screen stack. That is the navigation note's subject.
  This note only says where its members go.
- Ordering of submits. That is the submit-order note's subject.

## Design

### The `kind` member

Every action has a `kind`. It replaces `submit`.

```json
{"id": "details", "kind": "open", "label": "Details",
 "scope": {"level": "block"}, "to": "/item/{id}"}
{"id": "close", "kind": "submit", "label": "Close", "weight": "main",
 "scope": {"level": "block", "target": {"type": "card"}}, "touches": ["status"]}
{"id": "notify", "kind": "permission@1", "label": "Turn on notifications",
 "scope": {"level": "page"}, "props": {"permission": "notifications"}}
```

There are two families of kinds:

- **Core kinds** are words that match `[a-z][a-z0-9-]*`: `open` and
  `submit` in core 2.0. Every client handles them.
- **Vocabulary kinds** are type names (core 2.1) in canonical form, such
  as `permission@1`. A vocabulary declares them in its manifest. A client
  lists the ones it runs in its caps. They run on the client only. They
  never reach the server.

A value that contains `@` is read as a vocabulary kind. Any other value is
read as a core word. The rule that `name` alone means `name@1` does not
apply to `kind`: `permission` is an unknown core word.

A core word MUST NOT be used as the name part of a vocabulary type, so no
manifest declares `open@1` or `submit@1`.

### New core kinds

A client cannot say which core words it knows, so a new core word is
gated like `edit@1` and `nav@1` (18.2). The note that adds a core word
also reserves a cap name. A server sends an action of that kind only when
the caps of the request hold the cap. Otherwise it applies the fallback
that note defines, or leaves the action out.

The navigation note would add the word `dismiss`, gated by `nav@1`.

### Members per kind

Every action has the **shared members**: `id`, `kind`, `label`, `help`,
`weight`, `scope`, `key` and `props`. The other members belong to kinds:

| Kind | Members | Effect |
|---|---|---|
| `open` | `to` (required), `form` | Opens `to`. With `form`, the values become the query (query-form note). |
| `submit` | `form`, `touches`, `optimistic` | Sends a Submit (section 7). The outcome decides what happens next. |
| a vocabulary kind | `props`, as its manifest declares | Runs on the client, as the manifest describes. |

`form` belongs to both `open` and `submit`. On `open` it exists only once
the query-form note lands; until then a client ignores it there. As in
that note, a gesture action of kind `open` with a `form` is not offered.

Sibling notes place their members the same way: `intent` on `open`,
`order` on `submit`. If the navigation note adopts `dismiss` as a kind, it
takes `until`, and an optional `to` with `intent`. So one action can still
dismiss a screen and then open another, applied in that order.

A client ignores a member that does not belong to the action's kind. A
library's strict check (manifest.md 4.4) reports it to developers. So
`to` on a submit opens nothing, as today, but it is now a reported mistake
instead of a documented combination.

### Action props

Today an action's `props` are free-form, and no manifest declares them
(6.1, 14). That stays true for core kinds. For a vocabulary kind, its
manifest declares the props, and the client decodes them as for any type
(section 19). When they fail to decode, the client does not offer the
action and reports it. Core 6.1, 14 and 19 change to say this.

### What a vocabulary kind receives

When the user activates an action of a vocabulary kind, the client gives
the kind's code:

- the decoded `props`;
- the subject: the block or markup id for a block, field or markup
  action, or `Page.subject` for a page action;
- for a field action, the field key.

Nothing else. A vocabulary kind that needs a value from the subject block
reads it from the props the server sent, not from the page.

### Unknown kinds

A client does not offer an action whose kind it does not run: an unknown
core word, a vocabulary kind not in its caps, or a value that matches
neither grammar. It reports it to developers. A missing `kind` is the
same.

This differs from other enums (core 14), which degrade to a default. The
default here would be a button that does nothing, or one that does the
wrong thing.

### After a submit

The submit action has no member that says what follows. The outcome
decides (7.2):

| Outcome | Screen |
|---|---|
| `stored` | Stays, and applies `frame`. The default. |
| `stored` with `to` | Opens `to`. |
| `stored` with navigation members of the navigation note | As that note says. |
| `refused` | Stays and shows the problems. The client ignores `to` and any navigation member. |

Only the server knows the result, such as the id of a created item, so
the decision belongs in the outcome. The cost is that a client cannot tell
in advance whether the screen will change. A client MAY show that a submit
is in progress.

### Classes and gestures

- The block and field class gates (6.3) apply to actions of kind
  `submit`, where they now say "with `submit: true`".
- The gesture gates apply to every kind, as today: a `drag` needs the
  action id in the class's `actions`, and a `drop` needs the target in the
  class's `drop`.
- `open` actions outside gestures, and vocabulary kinds, need no class.
- A gesture action (6.4) has kind `open` or `submit`. A client skips a
  gesture action of any other kind.
- Placeholders (6.6) apply to `open`'s `to`. The core fills no
  placeholders in a vocabulary kind's props.

### Server rules

- The server resolves a Submit only against actions of kind `submit`
  (7.1 rule 2). An action id of another kind is refused with
  `unknown_action`, as today an action without `submit: true` is.
- A server sends an action of a vocabulary kind only when the caps of the
  request hold it (18.3). Otherwise it leaves the action out. There is no
  fallback, as for decorations.
- What the user must be able to do MUST NOT depend on a vocabulary kind,
  or on a gated core kind, alone (14, last rule). When a step needs a
  client-local effect, such as a permission, the page also says in
  baseline types what the user must do and how to do it elsewhere.

### Client rules for vocabulary kinds

A vocabulary kind can make the client do something outside the page: show
an OS prompt, open settings, write the clipboard, hand data to another
app. So:

1. A client runs one only when the user activates the action's own
   control: a click or tap on it, or a choice of it from a list. The
   action's `key` hint does not apply to vocabulary kinds.
2. Nothing the server sends can start one other than such an activation.
   It never runs on page load, on a frame, on an outcome, or on a timer.
   An outcome cannot name one.
3. The client runs at most one per activation.
4. A client SHOULD ignore an activation that comes within a short time,
   such as 500 ms, after the action's kind or props changed, or after the
   action appeared under the pointer. A frame cannot swap a harmless
   action for a local one just before a click.
5. Where the effect leaves the client, such as opening a web address in
   another app, the client shows where it goes before it goes, unless the
   platform already does, as an OS permission prompt does. Where it writes
   the clipboard, the client shows what it wrote.
6. A client MAY refuse a vocabulary kind by its own policy. It then does
   not list it in its caps.

A manifest that declares a kind MUST say in its `doc` what the kind does
and what data, if any, leaves the client.

### Manifests and catalog

- manifest.md 2.1 gains a map `actions`: type name to action kind. Its
  entries have `doc`, `props` and `reserved`, like other types.
- manifest.md 2.2: a name is unique across all six maps.
- manifest.md 5: adding an action kind is compatible; removing one, or
  changing it so old readers break, needs a new major version, as for
  other types.
- Core 18.1: the catalog lists them with kind `action`, after decorations.
- Core 18.3: a page contains only action kinds in the caps, like other
  types.
- Caps (18.2) carry them like any other type name.

### Wire and libraries

- Core 6.1: `kind` added, required. `submit` removed. The paragraph on
  `to` with `submit` is replaced by "Members per kind" and "After a
  submit".
- Schema: `action` gets `kind` and per-kind rules (`if`/`then` on
  `kind`). Manifest schema gets `actions`.
- Go, TypeScript, Elixir: `Kind` replaces `Submit`. TypeScript can make
  `Action` a union discriminated by `kind`. Go and Elixir keep a flat
  struct with a strict check.
- Vectors: `actions.json` and `pending.json` regenerated with `kind`.
  New cases: unknown core word, vocabulary kind in and out of caps, a
  gesture of a vocabulary kind, a `drop` of kind `open` without a class,
  a member on the wrong kind, props that fail to decode.

### Migration

Libraries v0.1.0 to v0.1.2 are tagged and read `submit: true`. A client
built on them would see `{"kind": "submit"}` as a dead button, and would
skip the block and field class gates. So:

- The change ships as v0.2.0, with a breaking-change note.
- For the v0.2 series, a server library also writes `submit: true` on
  every action of kind `submit`. A v0.2 reader ignores `submit`. v0.3
  stops writing it.

## Examples

A Done button, with the navigation note:

```json
{"id": "done", "kind": "dismiss", "label": "Done", "scope": {"level": "page"}}
```

A filter, with the query-form note:

```json
{"id": "filter", "kind": "open", "label": "Filter", "scope": {"level": "page"},
 "to": "/tickets", "form": [{"name": "state", "label": "State", "type": "choice",
 "choices": [{"value": "open", "label": "Open"}, {"value": "closed", "label": "Closed"}]}]}
```

Open the device settings for this app, from a vocabulary `device`:

```json
{"id": "settings", "kind": "settings@1", "label": "Open settings", "scope": {"level": "page"}}
```

## Threat model

Assets: the integrity of server data; the user's control over their device
and what leaves it; the user's sense of what an action does.

Actors: the user; a malicious or buggy server; a malicious client; a
server author who misuses kinds.

| # | Threat | Effect | Mitigation | Residual risk |
|---|---|---|---|---|
| T1 | A client sends a Submit for an action of another kind. | A write the page did not offer. | The server resolves only `submit` actions (7.1). | None new. |
| T2 | A v0.1 client reads a page with `kind`. | Submits show as dead buttons, and the block and field class gates are skipped. | v0.2.0 is a breaking release, and v0.2 servers also write `submit: true`. The server re-checks every submit. | Clients still on v0.1 after v0.3. |
| T3 | A server starts a client-local effect without the user, such as repeated permission prompts. | Nagging, or consent given by mistake. | Client rules 1 to 3: only activation of the control, one effect per activation, never from an outcome or frame. | A server can still label an action misleadingly; the OS prompt shows the truth. |
| T4 | A server binds a local kind to a common `key`, such as Enter. | Ordinary typing fires a prompt or writes the clipboard. | `key` does not apply to vocabulary kinds (rule 1). | None. |
| T5 | A frame swaps an action under the pointer for a local kind. | The user's click runs an effect they did not choose. | Rule 4 ignores activations right after a change. | A user who waits and clicks anyway. |
| T6 | A vocabulary kind sends data out of the client: share, web address. | Data leaves the app, or the user is sent to a phishing site. | Rule 5 shows the destination. The manifest states what leaves. A client may refuse a kind. | A client that implements a kind carelessly. |
| T7 | A clipboard kind writes something other than its label says, such as a shell command. | The user pastes it somewhere harmful. | Rule 5 shows what was written. | A user who does not read it. |
| T8 | A label claims one thing and the kind does another. | The user acts on a false belief. | For core kinds the server is trusted as for any page text. For local kinds the platform prompt or rule 5 shows the real effect. | As today for labels. |
| T9 | A step depends on a kind the client does not run, including a new core word. | The user is stuck, or a button vanishes. | Vocabulary kinds and new core words are sent only when caps hold them. The page says in baseline types what to do. | Server author error. |
| T10 | A member on the wrong kind changes behaviour, such as `to` on a submit. | Navigation the server did not mean. | Such members are ignored and reported. | None. |
| T11 | A gesture triggers a local effect by accident. | Unwanted prompt or data sharing. | Gestures are `open` or `submit` only. Gesture class gates apply to every kind. | None. |
| T12 | Caps reveal device features, such as `permission@1`. | The server learns more about the client. | Caps already name the client's types; the server serves this client anyway. | Slightly more fingerprinting. |
| T13 | A kind name collides with a core word, or two vocabularies declare the same name. | A client runs the wrong code. | Core words have no `@` and are reserved as vocabulary names. Type names are unique across manifests (16). | None. |

## Later

- **Chaining.** A local action may need to tell the server its result,
  such as a push token. A later version could add a member such as `then`
  that names a submit action and passes the result as values. It needs its
  own threat model: the result is client data the server did not ask for in
  a form, and it bridges client rule 2.
- **Kinds that need the server's answer first**, such as a download. Today
  these are an `open` of a page that offers the file.

## Design review

One review. Changes made:

- New core words are gated by a reserved cap, like `edit@1` and `nav@1`.
  Old clients would otherwise lose a Done button with no way for the
  server to know.
- `dismiss`, if the navigation note adopts it as a kind, keeps an optional
  `to` and `intent`, so "dismiss, then open" still works on one action.
- The gesture class gates apply to every kind. The first draft loosened
  them for `open` drops and drags.
- `key` does not apply to vocabulary kinds (T4).
- The migration names the tagged v0.1 releases. v0.2 writes `submit: true`
  as well (T2).
- A vocabulary kind receives its props, the subject and the field, and
  nothing else.
- Action props of a vocabulary kind are declared and decoded; core 6.1, 14
  and 19, manifest.md 2.2 and 5, and core 18.1 and 18.3 are listed as
  changes.
- Clipboard writes are shown (T7). Activations right after an action
  changed are ignored (T5).
- The grammar of core words is stated, and core words are reserved as
  vocabulary names.
- `form` on `open` waits for the query-form note, and a gesture of kind
  `open` with a `form` is not offered, as that note says.
