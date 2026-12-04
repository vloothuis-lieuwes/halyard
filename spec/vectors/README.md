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
| `nav_fallback_outcome` | `item` (an outcome) | The outcome as sent to a client without `nav@1`. |
| `nav_fallback_action` | `item` (an action) | The action as sent to a client without `nav@1`, or `null` when it is left out. |
| `side_path` | `page`, `shell` | The side path the client uses for the page (spec 10.2), or `null` when there is none or it is dropped. |
| `side_navigate` | `stack`, `nav`, `home` | The stack after a navigation from the side page (spec 10.2). |
| `check` | `page`, `submit` | What the server's re-check gives (spec 7.1, 6.8): `{"action": id}`, or the refusal as `{"code", "subject"}` without `detail`. |
| `caps_fallback` | `page`, `caps` | The page as a server sends it for the caps (spec 6.5.2, 6.8, 10.1, 10.2). |
| `caps_fallback_shell` | `shell`, `caps` | The shell as a server sends it for the caps (spec 10.2). |
| `relation_path` | `source`, `text` | The path a relation input fetches (spec 6.5.2), or `null` when the client treats the input as `text`. |
| `query` | `page`, `action`, `subject`, `target`, `values` | The path a query form opens (spec 6.5.1); `null` when the action is not a query form or is not offered; `"required"` when a required input has no value; `"too_long"` when the path is over 2048 bytes. A name absent from `values` takes the input's `value`; `null` clears it. |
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
| `stream_status` | `status` (an HTTP status) | What the client does with the answer to a stream request (spec 11): `frames`, `static`, `gone` or `retry`. |
| `decode` | `kind`, `type`, `props` | `{"ok", "value", "problems"}` (manifest.md 4), or `null` when no manifest has a type of that kind and name. |
| `caps` | `caps` (string) | The names in canonical form, sorted by code point, without duplicates; or `null` when the value is refused (spec 18.2). |
| `format_caps` | `names` | The caps string: canonical names, sorted, without duplicates, joined by commas. |
| `decor` | `kind` (`block` or `markup`), `type`, `caps` (the client's caps string), `decor` | The decorations the client draws on the item, in order: `[{"name", "props"}]` with canonical names and decoded props (spec 20.3). |
| `refresh_preconditions` | `submit`, `answers` (`[{"submit", "touches", "outcome"}]`, in the order received) | The submit's preconditions just before it is sent (spec 7.3): for each field, the token from the frame of the last stored answer on the same path and subject whose `touches` hold the field, or the recorded token when that frame has none. |
| `fallback` | `caps` (the client's caps string), `page`, optional `strict` (`true`: strict checking) | The page after the server's type fallback (manifest.md 6), or `"error"` when strict checking fails. A server op: a library without a server, such as Swift, may skip it. |

Cases of the ops `page_actions` to `drop_targets` may carry `caps`: the
client's caps string. The client runs the vocabulary action kinds in its
caps whose manifest it has, and whose props decode (spec 6.1.1). Without
`caps`, it runs none.

Some cases also carry `manifests`: manifests to use besides the baseline.
The client knows exactly the baseline and these manifests. Ops `set`,
`optimistic`, `display`, `decode`, `decor`, `fallback` and the action ops use them; without
`manifests` they use the baseline only.

Do not edit the JSON by hand. Change `tools/genvectors.py` and run it.
