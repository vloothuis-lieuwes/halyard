# Proposal: query forms

Status: implemented in core 2.1-draft. `spec/core.md` 6.5.1 is the
normative text; it adds rules found in the code review (empty multichoice
items, invalid Unicode, how a server reads a query, the submit path limit).

## 1. Problem

A navigation action opens a fixed path. Its placeholders come from the
page (spec 6.6), never from the user. So a search box or a filter form
cannot build a path such as `/search?q=login&status=open`.

A query inside a path already works. The client sends `path`
percent-encoded as one query value, and the provider receives it intact.
This was checked with the Go client and with `fetch` plus
`URLSearchParams` against the Go server. The gap is only in how the
client builds the path from user input.

## 2. Decision

An action with `to`, a non-empty `form` and no `submit` is a **query
form**. It works like an HTML form with `method="get"`. The client asks
for the form values, then opens `to` with the values added as a query.

```json
{"id": "search", "label": "Search", "scope": {"level": "page"},
 "form": [{"name": "q", "label": "Text", "type": "text"},
          {"name": "status", "label": "Status", "type": "multichoice",
           "choices": [{"value": "open", "label": "Open"},
                       {"value": "blocked", "label": "Blocked"}]},
          {"name": "mine", "label": "Only mine", "type": "boolean"}],
 "to": "/search"}
```

With `q` = `login bug`, `status` = `["open", "blocked"]` and `mine` =
`false`, the client opens:

```
/search?q=login%20bug&status=open&status=blocked
```

Rejected: a new field such as `query: true`, form placeholders in `to`,
and URI Templates.

## 3. Spec changes

### 3.1 Section 2, `Page.path`

Replace the meaning of `path` with:

> The page's address on its server, including any query the page depends
> on. Opaque to the client except for the HTTP binding and query forms
> (6.5.1). A submit sends this path back (section 7), so a server that
> builds a page from a query MUST keep the query in `path`.

### 3.2 Section 6.1, the `to` and `form` rows

> `to`: A path to open. With no `submit`, the action is navigation only.
> With no `submit` and a `form`, it is a query form (6.5.1).
>
> `form`: Inputs to ask before submitting (6.5), or before opening `to`
> for a query form (6.5.1).

"No `submit`" means `submit` is absent or `false`.

### 3.3 New section 6.5.1, Query forms

> An action with `to`, a non-empty `form` and no `submit`, at any scope
> level except `gesture`, is a query form. A gesture action with a form,
> `to` and no `submit` is not offered.
>
> The action is not offered when:
>
> - a placeholder in `to` has no value (6.6);
> - the filled `to` contains `#`;
> - an input `name` is empty, or two inputs share a name;
> - an input's `value` is not of the shape its type allows below.
>
> Values. Every value of a query form is text, so that every client
> builds the same path:
>
> | Type | Value | Pairs |
> |---|---|---|
> | `boolean` | `true` or `false` | `true`: one pair with the value `true`. `false`: none. |
> | `multichoice` | a list of strings | One pair per item, in list order. The empty list: none. |
> | any other type, including unknown types | a string | One pair. The empty string: none. |
>
> An absent `value` or `null` is the empty value of the type: `false`,
> the empty list or the empty string. `number` and `date` values are
> strings as the user entered them; a `date` is `YYYY-MM-DD`.
>
> An input has **no value** when it gives no pairs. The client MUST NOT
> open the path while a `required` input has no value.
>
> Building the path:
>
> 1. Fill the placeholders of `to` (6.6).
> 2. Take the inputs in `form` order and write each pair as
>    `name=value`. Encode both with the percent-encoding of 6.6. The 6.6
>    rule for `.` and `..` does not apply: `q=.` is a normal pair. Join
>    the pairs with `&`.
> 3. When there are no pairs, the path is the filled `to`. Otherwise,
>    append `&` and the pairs when the filled `to` contains `?`, else
>    append `?` and the pairs.
> 4. When the result is longer than 2048 bytes, the client MUST NOT open
>    it and tells the user the input is too long.
>
> The client does not parse or merge the query in `to`.
>
> Server rules:
>
> - A server MUST NOT use a form name that is already a query key in
>   `to`.
> - A server MUST read an absent name as the empty value of its type.
>   So the default of a filter is always its empty value. For example,
>   use "show done" (default off), not "hide done" (default on).
> - To show the current filter, the server sets each input's `value`
>   from the query of the page it builds.
> - A page built from a query with no filter SHOULD say that no filter
>   is applied, because a 2.0 client opens it without asking for values.
>
> A query form is navigation. It needs no class, sends no submit and
> applies no optimistic change. Its values end up in the URL of a GET
> request, so a server MUST NOT use a query form for values that must
> not be logged (section 15).

### 3.4 Section 6.5, last sentence

> The client sends the values as `values` in the submit, or as the query
> of a query form (6.5.1).

### 3.5 Section 7.1, new note

> When `path` holds a query, the server resolves the action against the
> page for that query. If a change moved the subject out of the query's
> results, the submit is refused with `unknown_action`. The client then
> shows the problem and the page as it now is.

### 3.6 Section 11, after the table

> `<path>` and the other query values are percent-encoded as query
> values, so a `?`, `&`, `=` or `#` inside a path reaches the server
> intact. The server decodes each value once.
>
> A `path` longer than 2048 bytes after decoding gives 400 with a Problem
> of code `invalid`. The answer MUST NOT echo the value.
>
> A page request and a stream request MUST NOT change data.

### 3.7 Section 15, new items

> - A query in a path is user input, like submit values. The server MUST
>   authorize the data a query selects, for example a filter on another
>   user's items, and MUST compute results and counts over what the user
>   may see.
> - Query form values appear in URLs, so they reach access logs and
>   proxies. Values that must not be logged belong in a submit.
> - Form values cannot change the shape of a path: names and values are
>   percent-encoded, so `&`, `=`, `?` and `#` in them stay data.
> - Text from a query that the server puts in a label can be chosen by
>   whoever wrote the link. It is shown as text only.

### 3.8 Section 14, the 2.1 change note

> Core 2.1 adds query forms (6.5.1) and a 2048-byte limit on `path`. A
> 2.0 client opens `to` without the query, which shows the unfiltered
> page.

### 3.9 Vectors

New op `query` in `spec/vectors/README.md` and `tools/genvectors.py`:

| op | Inputs | `expect` |
|---|---|---|
| `query` | `page`, `action`, `subject`, `target`, `values` | The path to open, `null` when the action is not offered, or `"too_long"`. |

Cases:

- no values: the path is the filled `to`, with no `?`;
- the empty string, the empty list, `false`, `null` and an absent value
  give no pair;
- a list gives repeated pairs in list order;
- `to` with a query: the pairs follow `&`;
- `q=.` and `q=..` are normal pairs;
- names and values with space, `&`, `=`, `+`, `?`, `#`, `%`, `/` and
  non-ASCII are percent-encoded;
- a placeholder and a query together: `/item/{id}/history` plus `since`;
- not offered: `to` with `#`; a placeholder with no value; an empty
  name; a duplicate name; a number value; an object value; a list
  holding a number; a gesture action;
- a result of 2049 bytes gives `"too_long"`, and 2048 bytes passes.

New op `parse_query`: input `path`, expect the query as ordered
`[name, value]` pairs, decoded once.

### 3.10 Libraries

Each library gets two functions:

- `query`, next to `fill`: Go `Resolver.Query`, TS `Resolver.query`,
  Elixir `Halyard.Resolver.query/5`.
- `parse_query(path)`, which returns ordered pairs and keeps repeated
  names. Go `halyard.ParseQuery`, TS `parseQuery`, Elixir
  `Halyard.parse_query/1`, written by hand so that the three agree on
  `+`, bad escapes and invalid UTF-8 (core 6.5.1). Providers
  should use it. `Plug.Conn.Query.decode/1` keeps only the last
  repeated value, and Go's `Query().Get` keeps only the first.

The server packages change too:

- The page and stream handlers in Go and Elixir answer 400 for a `path`
  over 2048 bytes.
- `CheckPage` and `Halyard.Server.check_page/3` report a query form
  whose name is already a query key in `to`, and a query form on a
  gesture.

## 4. Threat model

Assets: the user's data and the data of other users on the same server;
the privacy of what users search for; server capacity.

Attackers: a user who edits paths or form values by hand; a third party
who gets a user to open a crafted link; someone who reads logs.

| Threat | Mitigation |
|---|---|
| A value changes the shape of the path, for example `x&admin=1` or `../`. | Names and values are percent-encoded with the 6.6 rule, so `&`, `=`, `?`, `#`, `/` and `%` stay data. Vectors cover each character. |
| A user edits the query to see data they may not see, such as `?owner=other`. | The provider authorizes the data the query selects (section 15). A client can already send any `path`, so this is not new. |
| Results or counts reveal hidden items, for example a search that finds a hidden title. | The section 15 rule on counts, widened to query results. |
| Search text lands in access logs, proxy logs and browser history. | Section 15: values that must not be logged belong in a submit. Accepted as residual risk. |
| A crafted link makes a GET change data. | Section 11: page and stream requests do not change data. |
| Libraries parse repeated names differently, so a provider sees a different filter than the client sent. | `parse_query` in every library, and a server check that form names do not repeat keys in `to`. |
| A crafted link puts attacker text on the page, such as "Results for: your account is locked, call …". | Labels are text only (section 15). Accepted as residual risk. |
| The provider passes the query to SQL, a shell or a search engine. | Outside the protocol. Section 15 calls the query user input. |
| A long or expensive query costs CPU, memory or database time. | A 2048-byte limit on `path` in the client and in both server handlers. The provider limits query cost. A stream rebuilds the page on each wake-up, so a search page should be static (`ErrStatic` or `:static`) unless it must be live. |
| An error reflects the query back. | The 400, 404 and 403 bodies are fixed strings and do not name the path. |
| A shared cache serves one user's results to another. | Every answer carries `Cache-Control: no-store`, and pages are per user. |

## 5. Decided questions

1. **No new field.** A field such as `query: true` gives 2.0 clients
   nothing and adds an invalid state (`query` together with `submit`).
   The `form` row in 6.1 is amended, so section 14 ("a field keeps its
   meaning") still holds.
2. **`false` is left out**, as in HTML. An absent name is the empty
   value, so a server default can always be cleared.
3. **The client appends and does not merge**, so `path` stays opaque.
   Servers must not reuse a key, and the server check enforces it.
4. **Gestures are excluded.** A navigating drop with a form has no use.

## 6. Design review

An independent review found these problems in the first draft. All are
fixed above.

- Numbers as JSON text would differ between libraries (`1e21`, `-0`,
  big integers in Elixir). Values are now text only.
- Value shapes, empty names and duplicate names were undefined.
- Elixir and Go parse repeated query names differently, and Plug keeps
  only the last value. Added `parse_query` and a server check.
- There was no length limit and no error for a long path. Percent-encoding
  makes a 1,500-character CJK search about 22 KB on the wire (3 bytes per
  character, encoded twice), which the reviewer expected to exceed the
  Cowboy and Bandit request-line limits. Added the 2048-byte limit.
- `required` and the 6.6 dot rule were ambiguous for query forms.
- A server default of "on" could not be cleared.
- A 2.0 client silently shows unfiltered results, and a submit can be
  refused once its subject leaves the filter. Both are now described.
- Smaller points: "no `submit`" includes `false`, the date format,
  content spoofing, and gestures.
