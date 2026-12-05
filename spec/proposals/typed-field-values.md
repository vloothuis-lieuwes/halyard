# Proposal: typed field values

Status: implemented in core 2.1-draft (core 6.7, 14, 15, 17). Source:
`spec/notes/a2ui-ideas.md`, candidate 3.

## 1. Problem

A `halyard.field` (core 17) has a `value` that is a display string, such
as `"3 Dec"` or `"€ 12.50"`. A client can only show it. It cannot:

- sort or filter a column of dates or amounts;
- align numbers on the decimal point;
- show a time in the user's own time zone, or as "in 2 days";
- format for a locale the server did not expect.

A2UI sends raw values and formats them on the client with catalog
functions such as `formatDate` and `formatCurrency`. Halyard keeps
formatting on the server, but can send the raw value beside the display
string.

## 2. Decision

`halyard.field` gains three optional members:

| Member | Type | Default | Meaning |
|---|---|---|---|
| `kind` | enum `""`, `date`, `instant`, `number`, `money` | `""` | What `raw` holds. `""`: no raw value. |
| `raw` | string | `""` | The value in a fixed form, by `kind`. |
| `currency` | string | `""` | For `money`: an ISO 4217 code, such as `EUR`. |

Each `kind` has one form for `raw`. A `raw` is at most 64 characters.

| `kind` | Form of `raw` | Example |
|---|---|---|
| `date` | `YYYY-MM-DD`: a real calendar date. | `2026-12-03` |
| `instant` | `YYYY-MM-DDTHH:MM:SS`, an optional `.` and 1 to 9 digits, then `Z` or `+HH:MM` or `-HH:MM`. | `2026-12-03T14:00:00Z` |
| `number` | `-?(0\|[1-9][0-9]*)(\.[0-9]+)?`, but not a negative zero such as `-0` or `-0.00`. | `-12.50` |
| `money` | As `number`, in the unit of `currency`. | `12.50` |

For `instant`: `T` and `Z` are upper case. Hours run 00 to 23, minutes
and seconds 00 to 59, so there is no leap second. An offset has hours 00
to 23 and minutes 00 to 59; `-00:00` is not allowed. The date part is a
real calendar date in the Gregorian calendar, years 0000 to 9999.
`currency` is exactly three letters `A` to `Z`. There
is no check against the ISO 4217 list, and the number of decimals need not
match the currency.

```json
{"field": "due", "label": "Due", "value": "3 Dec", "kind": "date", "raw": "2026-12-03"}
{"field": "cost", "label": "Cost", "value": "€ 12.50", "kind": "money", "raw": "12.50", "currency": "EUR"}
```

Rules:

- `value` stays the display text. A server MUST send a non-empty `value`
  when `kind` is not empty. The outline prints `value` (core 13), and a
  client that ignores `kind` shows `value`.
- A client MAY use `raw` to sort, filter or align, and MAY show its own
  formatting of `raw` instead of `value`.
- An unknown `kind` reads as `""` and is reported, as any enum (core 19).
- An empty `raw` means no raw value and is not reported. A `currency`
  with a kind other than `money` is ignored, and so is a `raw` with kind
  `""`.
- A non-empty `raw` that does not match the form for its `kind`, or a
  `money` without a well-formed `currency`, reads as no raw value. The
  client shows `value` and reports it to developers (core 19). Manifest
  decoding cannot see this; the libraries' raw parser checks it.
- Numbers are strings, so no precision is lost and no float model is
  needed. A client that sorts may parse them as it likes. A client MUST
  NOT compare `money` values of different currencies.
- A client that formats `instant` uses the user's time zone. One that
  formats `date` MUST NOT shift it by a time zone.

### 2.1 Optimistic `set`

Core 6.7 `set` writes the submitted value into `value`. It now also
removes `kind`, `raw` and `currency` from each entry it writes, so a stale
raw value never shows. The outcome's frame brings the new raw value. A
rollback (core 7.3) restores the whole entry.

### 2.2 Baseline rule

Core 17 says the struct is fixed for core 2 and a change needs a new
struct name. Adding optional members is an ok change by `manifest.md`
section 5, and Halyard is pre-v1. The proposal changes core 17 to:

> Changes to it follow `manifest.md` section 5.

## 3. Spec changes

### 3.1 Core 17

Add the three members to the `field` table, the forms and the rules
above. Replace "It is fixed for core 2: a change to it needs a new struct
name." with the sentence in 2.2.

### 3.2 Core 6.7

Add to `set`: "It also removes `kind`, `raw` and `currency` from each
entry it writes."

### 3.3 Core 13

No change. The outline prints `value`.

### 3.4 Core 15

Add: "`raw` is page content: it carries only data the user may read, and
a client may show it."

### 3.5 Core 14

Add `kind`, `raw` and `currency` to the 2.1 change note. A 2.0 client
ignores them and shows `value`.

### 3.6 Manifest

`manifests/halyard/structs/field.json` gains `kind` (an `enum` with
`values` `""`, `date`, `instant`, `number`, `money` and default `""`), and
`raw` and `currency` (strings, default `""`). Against a released manifest,
`diff` reports three ok findings ("Add an optional member"). A new kind
later is "Add an enum value to an optional member", also ok.

### 3.7 Vectors

- `decode.json`: an entry with all three members; an unknown `kind`.
- `raw.json`, op `field_raw`: each form with good and bad values,
  including the edge cases above and 64 and 65 characters; `money`
  without or with a bad `currency`; the member combinations.
- `optimistic.json`: `set` removes `kind`, `raw` and `currency`.
- `outline.json`: an entry with `raw` prints `value` only.

### 3.8 Libraries

A helper per kind on the server side, such as `field.date(key, label,
display, date)`. A shared parser for the four forms, tested by the
vectors, so Go, Elixir and TypeScript agree on what is well formed.

## 4. Threat model

| # | Threat | Mitigation | Residual risk |
|---|---|---|---|
| T1 | `raw` holds data that `value` hides, such as an exact amount behind "about € 10". | `raw` is page content: a server sends only data the user may see (core 15). Clients may show `raw`. | Author error. |
| T2 | `value` and `raw` disagree, so two clients show different things. | `value` is what the outline shows. The server writes both from one source; a library helper takes both together. | Author error or library bug. |
| T3 | A huge or crafted `raw` makes a parser slow. | Fixed, simple forms and at most 64 characters; a parser rejects anything else. | None worth noting. |
| T4 | A client shifts a `date` by its time zone and shows the wrong day. | Explicit rule in 2. A vector checks that a `date` is not an instant. | Client bug. |
| T5 | A client sorts amounts in different currencies as one scale. | Rule in 2: no comparison across currencies. | Client bug. |

## 5. Decided questions

1. **Keep the display string.** The server stays the authority on what
   the user sees. Raw values are an extra the client may use.
2. **Flat members, not a nested object.** The struct stays simple to
   decode, and `manifest.md` already handles optional members.
3. **Four kinds only.** Durations, percentages and units come later if
   needed. An unknown `kind` reads as none, so adding one is safe.
4. **No format functions on the wire.** A2UI sends format calls. Halyard
   leaves formatting to the client's platform, which already knows the
   user's locale.
5. **On `halyard.field` only.** Vocabulary types can declare typed props
   in their own manifests. The baseline is where every client benefits.

## 6. Design review

An independent review found these problems in the first draft. All are
fixed above.

- The forms of `raw` left leading zeros, `-0`, `.5`, lower case `t` and
  `z`, leap seconds, fraction length, `-00:00` and impossible dates open.
  The forms are now exact.
- "Well-formed currency" was undefined. It is now three letters `A` to
  `Z`, with no list check.
- The 64-character limit was a MAY in the threat model. It is now part
  of the form.
- "Reports it" mixed manifest decoding with a new check. An unknown
  `kind` now follows core 19; a bad `raw` is a separate developer report.
- Empty `raw`, `raw` with kind `""`, and `currency` on other kinds had no
  rule.
- `value` was only "required in practice", so a field with only `raw`
  vanished from the outline. A server now MUST send a non-empty `value`.
- The `set` wording differed between 2.1 and 3.2, and rollback was not
  covered.
- The manifest change did not show the enum `values` and defaults.
- The new core 17 sentence restated manifest 5 in a weaker form.
- T1 had no text in core 15, and comparing amounts across currencies had
  no rule.
