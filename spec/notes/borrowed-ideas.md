# Ideas from other systems

Status: discussion. No spec change yet.

This note checks six ideas from other server-driven UI and API systems
against Halyard core (sections 6.3, 7, 9, 10 and 18). For each it says
whether Halyard already covers it, what problem it would solve, what it
costs, and what we recommend.

Sources:

- SAP Common vocabulary, `SideEffects`:
  https://github.com/SAP/odata-vocabularies/blob/main/vocabularies/Common.md
- OData Core vocabulary, `OperationAvailable`:
  https://github.com/oasis-tcs/odata-vocabularies/blob/main/vocabularies/Org.OData.Core.V1.md
- Teams up-to-date views (Adaptive Cards `refresh`):
  https://learn.microsoft.com/en-us/microsoftteams/platform/task-modules-and-cards/cards/universal-actions-for-adaptive-cards/up-to-date-views
- Slack `views.update` and `chat.postMessage`:
  https://docs.slack.dev/reference/methods/views.update
- Siren: https://github.com/kevinswiber/siren

The Adaptive Cards schema explorer and the Bluesky rich text guide did not
load. The points on Adaptive Cards `fallback` and `requires`, and on AT
Protocol facets, come from earlier knowledge and need a check before
anyone relies on them.

## Summary

| Idea | Covered? | Recommendation |
|---|---|---|
| OData side effects | Partly. Live pages are covered by streams. Static pages and closed streams are not. | Fix with client rules, not annotations. |
| `Core.OperationAvailable` | Yes, by classes. | Do not adopt. Consider "shown but unavailable, with a reason" separately. |
| Adaptive Cards per-element fallback | Yes, server side, by caps and manifest fallback. | Do not adopt. |
| Adaptive Cards refresh | Yes, by streams. | Do not adopt. |
| Slack view hash | Yes, and finer, by per-field preconditions. | Do not adopt. |
| Slack top-level fallback text | Mostly, by labels and the outline. | Do not adopt now. Revisit with notifications. |
| Siren actions | Yes, and safer. | Do not adopt. |
| AT Protocol facets | Not applicable to block markup. | Leave to a vocabulary if inline rich text is needed. |

## 1. OData side effects

**What it is.** An annotation says which data to read again after a
change. On an action, the call itself is the trigger, and only
`TargetProperties` and `TargetEntities` apply. Fiori Elements then
refreshes those targets.

**What Halyard does.** An outcome carries a `frame` for the page the
submit came from (7.2). Every other page the client holds stays fresh only
through its own stream (9, 11).

**Where pages can go stale.**

1. **Static side page.** The side page has its own stream (10.2). If the
   server declares it static, the stream answers 204 and the client "MUST
   NOT reconnect" (11). The client keeps the side page while the side path
   stays the same. So a sidebar with counts, marked static, shows old
   counts after every submit until the side path changes. The fix today is
   "do not mark it static", but nothing in the spec warns about this.
2. **Screens lower in the stack.** The spec does not say whether a client
   keeps streams open for screens it does not show. The regions note
   (4.4) says a client SHOULD close them and fetch again when it shows the
   page. Core 10.1 only says the new current screen fetches its page when
   an outcome dismisses or replaces. It says nothing for a user going
   back. A client that closes hidden streams and does not refetch on back
   shows a stale list after a drill-down edit.
3. **Static pages in the stack.** Same as 2, for any page that answered
   204.

**Do streams cover it?** Yes, for every page with an open, live stream:
the server sees the write and every affected stream gets a frame. This is
stronger than side-effect annotations, because it also covers other
users' changes. Streams do not cover static pages or pages whose stream
the client closed.

**Would annotations help?** Not much. In OData the client owns a cache
and must be told what to invalidate. In Halyard the server owns the page,
and it already knows what changed. A list of affected paths on the
outcome would leak structure the client cannot use beyond "fetch again",
and the server would have to compute it per user.

**Cost of the simple fix.** Two client rules, no wire change:

- A client fetches a page again when it shows it, unless it held the
  page's live stream the whole time it was hidden. This moves the regions
  rule into core 10.1.
- After a stored outcome, a client fetches its side page again when that
  side page is static (its stream answered 204). Optionally the same for
  static pages in the stack, lazily when shown.

**Recommendation.** Add the two client rules to 10.1 and 10.2. Do not add
side-effect annotations. If a server needs to force a refresh of one
other page, a later outcome member such as `refresh: ["side"]` is the
smallest step, but we see no case for it yet.

## 2. `Core.OperationAvailable`

**What it is.** A nullable Boolean on an action, usually an expression
over the bound entity. Fiori disables the button when it is false. Null
means "cannot be known in advance".

**What Halyard does.** Classes (6.3) list, per block, which actions and
field edits apply. They fail closed, and the server re-checks every
submit (7.1). This is the same idea, computed on the server instead of
evaluated by the client.

**The one gap.** Halyard can only hide an action. It cannot show it as
unavailable with a reason ("Close needs a resolution"). Users learn more
from a disabled control with a reason than from a missing one.

**Cost.** A class member such as `unavailable: {"close": "Needs a
resolution"}`, plus client rules for drawing it. Small on the wire, but it
adds a second state to every action and to the outline.

**Recommendation.** Do not adopt expressions. Discuss "unavailable with a
reason" as its own small proposal if a real screen needs it.

## 3. Adaptive Cards fallback and refresh

**Fallback.** An element can carry `fallback`: `"drop"` or a replacement
element, used when the host does not support it. `requires` names host
features. Halyard does this on the server: the client sends caps, and the
server sends only types the client renders, using manifest `fallback`
routes (18.3). The client never sees a type it cannot draw, and the
payload carries no alternatives. Per-element fallback would only help
when caps are absent, and then the baseline applies.

**Refresh.** A card carries `refresh` with an `Action.Execute` and
`userIds`, so that listed users get a fresh, per-user view when they open
it. Halyard pages are always per user and kept fresh by streams.

**Recommendation.** Adopt neither.

## 4. Slack view hash and fallback text

**Hash.** `views.update` takes an optional `hash`. If the view changed
since, Slack refuses with `hash_conflict`. This is a lock on the whole
view.

Halyard chose the opposite on purpose: `position` is informational and
never a lock (7.1, rule 4), and concurrency is per field through
preconditions. A whole-page lock would refuse a submit because of an
unrelated change elsewhere on the page. Halyard already covers the race
that the hash guards against, more precisely.

**Fallback text.** With blocks, the top-level `text` is used for
notifications and screen readers. Halyard has `label` on every block and
markup, a page `title`, and the outline (13) as a full text form. The
only missing case is a short text for a notification about a page, and
Halyard has no notifications yet.

**Recommendation.** Adopt neither. Revisit fallback text if Halyard adds
push notifications.

## 5. Siren actions

A Siren action has `name`, `href`, `method`, `type` and `fields`. The
client builds the HTTP request. Halyard sends only the action id and the
server resolves it against the page as it now is (7.1). This keeps the
client from sending operations of its own and lets the server refuse an
action that is no longer on the page. Halyard forms (6.5) already match
Siren `fields`.

**Recommendation.** Do not adopt. Siren has nothing Halyard lacks here.

## 6. AT Protocol facets

Facets mark character ranges in a post's text (UTF-8 byte offsets, to be
checked) with features such as a mention, a link or a tag. Halyard markup
is stand-off too, but over block ranges (4.1), not character ranges. The
ideas solve different problems.

Facets would matter only if Halyard wants inline rich text, such as
mentions or links inside an `entry@1` `text`. That belongs in a
vocabulary prop, not in core markup. Lessons to keep if we do it: name
the offset unit exactly, require ranges not to overlap, and define what a
client does with a range that splits a character.

**Recommendation.** No core change. Note the lessons for a future rich
text vocabulary.

## Questions for discussion

1. Decided: core 10.1 now requires a fetch when a hidden screen becomes
   current again, unless its live stream stayed open.
2. Should a stored outcome make the client fetch a static side page
   again, or should the spec say a side page with counts must not be
   static?
3. Is "unavailable with a reason" worth a proposal?
