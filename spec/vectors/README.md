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
| `apply_frame` | `page`, `frame` | The new page, `"reload"` or `"gone"`. |
| `diff` | `page`, `new` | `{"kind": "page"}`, or `{"kind": "patch", "blocks", "markup", "classes"}` with ids (classes sorted). |
| `move` | `page`, `id`, `target` | The page after an optimistic move. |
| `set` | `page`, `id`, `field`, `value` | The page after an optimistic set. |
| `flatten` | `page` | The page after `tree` then flatten. |
| `optimistic` | `page`, `submit` | The page with the submit's optimistic change, or `null` when it has none. |
| `display` | `page`, `pending` (submits) | The page shown with the pending changes applied in order. |
| `sse` | `chunks` (strings) | The frames parsed from the stream text. |

Do not edit the JSON by hand. Change `tools/genvectors.py` and run it.
