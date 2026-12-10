# Test vectors

Each file holds cases for one part of the core. A case has a `name`, an
`op`, its inputs and `expect`. Compare `expect` as a JSON value. An absent
list or map equals an empty one.

| op | Inputs | `expect` |
|---|---|---|
| `tree` | `page` | Root children: a block id, or `{"m": id, "c": [...]}` for markup. |
| `validate` | `page` | `null`, or the error code (spec 12). |
| `outline` | `page` | The outline text (spec 13). |
| `page_actions` | `page` | Action ids, in page order. |
| `markup_actions` | `page`, `id` | Action ids. |
| `block_actions` | `page`, `id` | Action ids, including gesture twins. |
| `field_actions` | `page`, `id`, `field` | Action ids. |
| `drop_targets` | `page`, `id`, `action` | Markup ids, in markup order. |
| `preconditions` | `page`, `id`, `action` | Field to token. |
| `fill` | `page`, `action`, `subject`, `target` | The filled `to`, or `null` when the action is hidden. |
| `fill_until` | `page`, `action`, `subject`, `target` | The filled `until`, or `null` when a placeholder has no value. |
| `navigate` | `stack`, `nav` (`to`, `intent`, `dismiss`, `until`), `home` | The stack after the navigation (spec 10.1). |
| `screens` | `submit` | The submit's stack as a server may use it (spec 10.1). |
| `prefetch_paths` | `page` | The paths that may be prefetched (spec 10.3): an object from path to its level, `intent` or `visible`. |
| `menu_of` | `shell`, `page` | The menu of the page's screen (spec 10.6): a path, or `null` for none. |
| `menu_entries` | `page` | The menu entries of a menu page (spec 10.6), in block order: a list of `{id, label, path}`. |
| `menu_main` | `page` | The main entries a client honours (spec 10.6): a list of block ids. |
| `current_entry` | `page`, `path` | The id of the entry of the menu page a client marks as current for the anchor at `path` (spec 10.6), or `null`. |
| `menu_too_many_main` | `page` | Whether a strict check reports more than 3 main entries (spec 10.6). |
| `menu_keys` | `page` | The usable keys of a menu page (spec 10.4): an object from key to the entry's `path`. |
| `search_path` | `shell`, `text` | The path a client fetches to search items (spec 10.5), or `null` when it fetches nothing. |
| `search_results` | `page` (a search page) | The results a client shows (spec 10.5), in block order, at most 20: `[{"path", "label", "detail"}]`, with `detail` absent when there is none. |
| `nav_fallback_outcome` | `item` (an outcome) | The outcome as sent to a client without `nav@1`. |
| `nav_fallback_action` | `item` (an action) | The action as sent to a client without `nav@1`, or `null` when it is left out. |
| `regions_of` | `page`, `shell` | The region entries the client uses for the page's screen (spec 10.2.1), in order, after it drops bad entries. An empty `path` is absent. Props are not decoded here. |
| `region_open` | `regions`, `stacks` (region id to its region stack of paths, without the region's own `path`; absent: empty), `from` (the region id of the page the action is on, or `null` for the screen), `from_depth` (the index of that page in `from`'s region stack, `-1` for the region's own `path`; absent: the top; below `-1`: the stacks stay as they are), `open` (an action of kind `open`) | The region stacks of every region in `regions` after the user activates the action (spec 10.2.3), or `null` when the client opens `to` as a screen. A bad `to` leaves the stacks unchanged. |
| `region_in_place` | `regions`, `stacks`, `from` (a region id), `from_depth` (as for `region_open`), `to` (a path) | The region stacks after navigation to `to` from that page updates it in place (spec 10.2.3), or `null` when `to` is not the same page with another query. |
| `menu_open` | `regions`, `stacks` (as for `region_open`), `path` and `action` (a menu entry's path and its whole entry action), `task` (true when the current entry of the screen stack is a task; absent: false) | The region stacks of every region in `regions` after the user chooses the entry (spec 10.6), or `null` when it opens on the screen stack. |
| `menu_stack` | `stack`, `path`, `action` (as for `menu_open`) | The screen stack after the user chooses an entry that opens no region (spec 10.6): a task with intent `task`, else one entry `{path}`. |
| `region_navigate` | `rule` (`push`, `reset` or `null`), `stack`, `nav` (`to`, `intent`, `dismiss`, `until`) | `{"stack", "close"}`: the screen stack after a navigation from a region page, and whether the region's top page closes (spec 10.2.5). A bad `to` ignores the whole navigation. |
| `region_keep` | `before`, `after` (region entries), `stacks` | The region stacks of the entries of `after` after the screen changes (spec 10.2.4). |
| `check` | `page`, `submit` | What the server's re-check gives (spec 7.1, 6.8): `{"action": id}`, or the refusal as `{"code", "subject"}` without `detail`. |
| `select_key` | `page`, `id` | The group key of the block (spec 6.8): its class's `select`, `""` when absent or malformed; `null` when the block is not selectable. |
| `bulk_actions` | `page`, `ids` (the selection) | `[{"action", "subjects"}]`: each bulk action with at least one applicable subject, in page order, with those subjects in selection order (spec 6.8). A bulk drop's subjects are the blocks with at least one drop target. |
| `drop_zones` | `page`, `action`, `ids` | `[{"target", "subjects"}]`: the drop targets of bulk drop `action` that at least one block in `ids` may drop on, in markup order, with those blocks in selection order (spec 6.8). |
| `caps_fallback` | `page`, `caps` | The page as a server sends it for the caps (spec 6.5.2, 6.8, 10.1, 10.2). Region entries whose type is not in the caps are removed; an empty list stays. |
| `caps_fallback_shell` | `shell`, `caps` | The shell as a server sends it for the caps (spec 10.2). |
| `relation_path` | `source`, `text` | The path a relation input fetches (spec 6.5.2), or `null` when the client treats the input as `text`. |
| `create_entries` | `create` (entries of a relation input), `text` | `[{"label", "path"}]`: the create controls the client shows for the search text (spec 6.5.2), in order. |
| `suggest_entries` | `suggest` (entries of a Markdown input) | The entries the client uses (spec 6.5.2), in order. |
| `suggest_query` | `suggest`, `text`, `caret` (in code points) | `{"trigger", "query", "start"}` for the query before the caret, with `start` the code point index of the trigger, or `null` when there is none (spec 6.5.2). Uses the entries `suggest_entries` keeps. |
| `suggest_choices` | `page` (a suggestion page) | `[{"value", "label", "insert"}]`: the choices it offers, in block order, with `insert` cleaned (spec 6.5.2). |
| `query` | `page`, `action`, `values` | The path a query form opens (spec 6.5.1); `null` when the action is not a query form or is not offered; `"required"` when a required input has no value; `"too_long"` when the path is over 2048 bytes. A name absent from `values` takes the input's `value`; `null` clears it. |
| `form_actions` | `page`, `id` (a form) | The form's actions (spec 6.5): the offered form actions whose `form` is `id`, in page order, wherever their scope draws them. |
| `form_enter` | `page`, `id` (a form) | The id of the action Enter in a one-line input of the form runs (spec 6.5), or `null`: none, or the form has an autosave action. |
| `commit` | `page`, `id` (a form), `input` (an input name), `kept` (its value), optional `effective` (the value of its last pending change) | What the change of the form's autosave action sends (spec 6.5.4): `{"action", "values", "preconditions"}`; `"required"` when a required input has no value; `"unchanged"` when the value equals the effective value, else the input's value on the page; `null` when the form has no autosave action or the input is readonly, unknown or of the wrong shape. |
| `parse_query` | `path` | The query of `path` as ordered `[name, value]` pairs. The query starts after the first `?`. Pairs split on `&`, empty parts are skipped, the name ends at the first `=`, `+` is a space, and both are percent-decoded once. A pair with a bad escape or invalid UTF-8 is left out. |
| `apply_frame` | `page`, `frame` | The new page, `"reload"` or `"gone"`. |
| `diff` | `page`, `new`, optional `edit` (`true`: the caps hold `edit@1`) | `{"kind": "page"}`, or `{"kind": "patch", "blocks", "markup", "classes"}` with ids (classes sorted), or `{"kind": "edit", "ops", "blocks", "markup", "classes"}` with the ops in full and ids otherwise. For `patch` and `edit`, applying the frame to `page` must also give `new`. |
| `move` | `page`, `id`, `target` | The page after an optimistic move. |
| `set` | `page`, `id`, `field`, `value` | The page after an optimistic set. |
| `flatten` | `page` | The page after `tree` then flatten. |
| `optimistic` | `page`, `submit` | The page with the submit's optimistic change, or `null` when it has none. |
| `display` | `page`, `pending` (submits) | The page shown with the pending changes applied in order. |
| `sse` | `chunks` (strings) | The frames parsed from the stream text. |
| `pair` | `page`, `new`, `same` (`true`: two states of one page) | The pairs of old id and new id by match key and, for one page, by id (spec 4.5): new blocks first, in block order, then markup. Empty for an invalid page. |
| `sse_bytes` | `chunks_b64` (base64 strings) | As `sse`, with each chunk given as bytes. A chunk may end inside a UTF-8 character, so a decoder must not decode text per chunk. |
| `scale` | `gen`, `small`, `run`, `ratio` | See "Scale" below. |
| `stream_status` | `status` (an HTTP status) | What the client does with the answer to a stream request (spec 11): `frames`, `static`, `gone` or `retry`. |
| `decode` | `kind`, `type`, `props` | `{"ok", "value", "problems"}` (manifest.md 4), or `null` when no manifest has a type of that kind and name. |
| `field_raw` | `kind`, `raw`, `currency` | The typed value of a field (spec 17): `{"kind", "raw", "currency"}` with `currency` empty unless the kind is `money`; `null` when there is no raw value; `"malformed"` when `raw` or `currency` is not well formed. |
| `caps` | `caps` (string) | A caps list as a server parses it (spec 18.2.1): the names it keeps, sorted by code point, without duplicates, without unknown core caps; or `null` when the value is refused. The known core caps are `edit@1`, `nav@1`, `many@1` and `upload@1`. |
| `format_caps` | `names` | The caps string: names sorted by code point, without duplicates, joined by commas. |
| `caps_hash` | `names` | The caps hash of the names (spec 18.2.2). |
| `caps_value` | `caps` (string) | `{"kind": "list", "names"}` with the names as the op `caps` gives them, `{"kind": "token", "token"}`, or `null` when the value is refused (spec 18.2). |
| `caps_snap` | `profiles` (lists of names), `posted` (names) | The token a server answers for a posted list in closed mode (spec 18.2.3): the caps hash of the posted list when a profile equals it, else the caps hash of the largest profile that is a subset of it, ties to the hash first in code-point order. The empty profile is always pinned. A server op. |
| `decor` | `kind` (`block` or `markup`), `type`, `caps` (the client's caps string), `decor` | The decorations the client draws on the item, in order: `[{"name", "props"}]` with canonical names and decoded props (spec 20.3). |
| `refresh_preconditions` | `submit`, `answers` (`[{"submit", "touches", "outcome"}]`, in the order received) | The submit's preconditions just before it is sent (spec 7.3): for each field, the token from the frame of the last stored answer on the same path and subject whose `touches` hold the field, or the recorded token when that frame has none. |
| `facts` | `page` | `{"facts", "problems"}` (spec 2.2, 19). `facts`: the facts a client keeps, in order, each with every member of the struct `fact` (17), defaults filled in, label and value cleaned and cut. `problems`: `{"path", "code"}` with `path` a JSON pointer into the page, sorted by `path` and then `code`, in code-point order. Codes are those of `manifest.md` 4.1, and also: `value` at `/facts/<i>/value` for an empty value and at `/facts/<i>/action` for an action that names no page action; `cut` at `/facts` for more than 8 entries and at a label or value cut to 256 code points; `budget` at `/facts` when the list has more than 4 entries, or the facts kept have more than 120 code points of label and value before cutting. |
| `fallback` | `caps` (the client's caps string), `page`, optional `strict` (`true`: strict checking) | The page after the server's type fallback (manifest.md 6), or `"error"` when strict checking fails. A server op: a library without a server, such as Swift, may skip it. |

Cases of the ops `page_actions` to `drop_targets` may carry `caps`: the
client's caps string. The client runs the vocabulary action kinds in its
caps whose manifest it has, and whose props decode (spec 6.1.1). Without
`caps`, it runs none.

Some cases also carry `manifests`: manifests to use besides the baseline.
The client knows exactly the baseline and these manifests. Ops `set`,
`optimistic`, `display`, `decode`, `decor`, `fallback` and the action ops use them; without
`manifests` they use the baseline only.

## Scale

`scale.json` checks that work grows about linearly. A case names a
generated input instead of holding it, so the file stays small. `gen` is
the input to check; `small` is the same input at an eighth of the size.

A runner builds `gen` and runs each task in `run` on it, and compares the
result with `expect[task]`. It then times all tasks of the case on `gen`
and on `small`, best of three runs each. When the case has `ratio`, the
time on `gen` must be at most `ratio` times the time on `small`, unless the
time on `gen` is under 200 ms. Linear work gives a ratio of about 8 and
quadratic work about 64, so the check does not depend on the machine's
speed. Measure in the same process, after one warm-up run of `small`. A
runner may collect garbage before each timed run.

Generators (`<i>` is a decimal number, and `n - 1` means the last index):

| `kind` | Members | Input |
|---|---|---|
| `flat` | `n` | A page with `halyard` `"2.1"`, `path` `"/scale"`, `title` `"Scale"`, `position` `"1"`; `n` blocks `{"id": "b<i>", "type": "halyard.entry@1", "label": "Item <i>"}`; one markup entry `{"id": "s", "kind": "halyard.section@1", "label": "All", "start": "b0", "end": "b<n-1>"}`. |
| `sections` | `s`, `k` | As `flat` with `s × k` blocks, and markup `{"id": "s<j>", "kind": "halyard.section@1", "label": "Section <j>", "start": "b<j×k>", "end": "b<j×k+k-1>"}` for each j below `s`. |
| `deep` | `d` | As `flat` with one block `b0`, and markup `{"id": "m<j>", "kind": "halyard.section@1", "label": "Level <j>", "start": "b0", "end": "b0"}` for each j below `d`, with `"parent": "m<j-1>"` for j above 0. |
| `actions` | `n` | `flat` with `n` = 1, and `n` page actions `{"id": "a<i>", "label": "Action <i>", "scope": {"level": "page"}, "submit": true}`. |
| `stream` | `frames`, `chunk` | The text `event: frame\ndata: {"position": "<i>", "reload": true}\n\n` for each i below `frames`, joined, then cut into chunks of `chunk` bytes. |
| `bigframe` | `n`, `chunk` | The text `event: frame\ndata: ` + the JSON of `{"position": "1", "page": P}` on one line, where P is `flat` with `n`, + `\n\n`, cut into chunks of `chunk` bytes. |
| `query` | `pairs` | The path `/b?` + `a<i>=v<i>` for each i below `pairs`, joined with `&`. |

Tasks:

| Task | Does | `expect` |
|---|---|---|
| `validate` | Validates the page. | `null` |
| `outline` | The outline text. | `{"sha256", "bytes"}` of its UTF-8 bytes. |
| `diff_patch` | Copies the page with position `"2"` and the last block's label `"Changed"`, then computes the diff without `edit`. Applying the frame to the page must give the copy. | `{"kind", "blocks"}` as in `diff`. |
| `diff_edit` | Copies the page with position `"2"`, the last block moved to the front of `blocks`, every markup that started at the old first block starting at the moved block, and every markup that ended at the moved block ending at the block before it. Computes the diff with `edit`. Applying the frame to the page must give the copy. | `{"kind"}` |
| `apply_reverse` | Applies `{"position": "2", "base": "1", "edit": {"ops": [...]}}` with, for each i from 1 to `n - 1`, `{"op": "move", "id": "b<i>", "into": "s"}`. | `{"sha256", "bytes"}` of the result's outline. |
| `sse` | Parses the stream text. | `{"count", "last"}`: the number of frames and the last frame's position. |
| `parse_query` | `parse_query` on the path. | `{"count", "last"}`: the number of pairs and the last pair. |

Type names in cases that use no manifest for a type get the vocabulary
`x`, such as `x.mystery@1`.

Do not edit the JSON by hand. Change `tools/genvectors.py` and run it.
