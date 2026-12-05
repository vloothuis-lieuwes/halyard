# Proposal: typed field values

Status: proposed for core 2.1-draft. Design review pending. Source:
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

The fixed forms of `raw`:

| `kind` | `raw` | Example |
|---|---|---|
| `date` | A calendar date, `YYYY-MM-DD` (RFC 3339 `full-date`). | `2026-12-03` |
| `instant` | A point in time with offset (RFC 3339 `date-time`). | `2026-12-03T14:00:00Z` |
| `number` | A decimal: optional `-`, digits, optional `.` and digits. No exponent. | `-12.50` |
| `money` | As `number`, in the unit of `currency`. | `12.50` |

```json
{"field": "due", "label": "Due", "value": "3 Dec", "kind": "date", "raw": "2026-12-03"}
{"field": "cost", "label": "Cost", "value": "€ 12.50", "kind": "money", "raw": "12.50", "currency": "EUR"}
```

Rules:

- `value` stays the display text and stays required in practice: the
  outline prints `value` (core 13), and a client that ignores `kind`
  shows `value`.
- A client MAY use `raw` to sort, filter or align, and MAY show its own
  formatting of `raw` instead of `value`.
- A `raw` that does not match the form for its `kind`, a `money` without
  a well-formed `currency`, or an unknown `kind`, reads as no raw value.
  The client shows `value` and reports it.
- Numbers are strings, so no precision is lost and no float model is
  needed. A client that sorts may parse them as it likes.
- A client that formats `instant` uses the user's time zone. One that
  formats `date` MUST NOT shift it by a time zone.

### 2.1 Optimistic `set`

Core 6.7 `set` writes the submitted value into `value`. It now also sets
`kind` to `""` and `raw` and `currency` to `""` on that entry, so a stale
raw value never shows. The outcome's frame brings the new raw value.

### 2.2 Baseline rule

Core 17 says the struct is fixed for core 2 and a change needs a new
struct name. Adding optional members is an ok change by `manifest.md`
section 5, and Halyard is pre-v1. The proposal changes core 17 to:

> It changes only by changes that `manifest.md` section 5 calls ok.

## 3. Spec changes

### 3.1 Core 17

Add the three members to the `field` table and the forms table above.
Replace "It is fixed for core 2: a change to it needs a new struct name."
with the sentence in 2.2.

### 3.2 Core 6.7

Add to `set`: "It also clears `kind`, `raw` and `currency` on each entry
it writes."

### 3.3 Core 13

No change. The outline prints `value`.

### 3.4 Manifest

`manifests/halyard/structs/field.json` gains the three members. The `diff`
tool reports three ok findings.

### 3.5 Vectors

- `decode.json`: each `kind` with a good and a bad `raw`; `money` without
  `currency`; an unknown `kind`.
- `optimistic.json`: `set` clears `kind`, `raw` and `currency`.
- `outline.json`: an entry with `raw` prints `value` only.

### 3.6 Libraries

A helper per kind on the server side, such as `field.date(key, label,
display, date)`. A shared parser for the four forms, tested by the
vectors, so Go, Elixir and TypeScript agree on what is well formed.

## 4. Threat model

| # | Threat | Mitigation | Residual risk |
|---|---|---|---|
| T1 | `raw` holds data that `value` hides, such as an exact amount behind "about € 10". | `raw` is page content: a server sends only data the user may see (core 15). Clients may show `raw`. | Author error. |
| T2 | `value` and `raw` disagree, so two clients show different things. | `value` is what the outline shows. The server writes both from one source; a library helper takes both together. | Author error or library bug. |
| T3 | A huge or crafted `raw` makes a parser slow. | Fixed, simple forms; a parser rejects anything else. A client MAY treat a `raw` over 64 characters as malformed. | None worth noting. |
| T4 | A client shifts a `date` by its time zone and shows the wrong day. | Explicit rule in 2. A vector checks that a `date` is not an instant. | Client bug. |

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
