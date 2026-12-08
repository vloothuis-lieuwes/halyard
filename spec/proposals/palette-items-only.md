# Proposal: the command palette finds items only

Status: decided by Jeroen ("Drop menu entries").

## 1. Problem

Core 10.5 said a quick-access dialog finds items "as well as shell
entries". The web palette listed shell `nav` entries, the entries of
leading region pages (the sidebar) and the actions of the current page,
then the found items. A menu that needs a search is too large, and a
palette of menu entries rewards large menus (`tui-find.md` 2). Page
actions already have their buttons, their menu and their keys.

## 2. Design

- Core 10.5: a client that offers a find dialog uses the search page to
  find items. The dialog lists only the found items.
- Web: the palette (Cmd-K or Ctrl-K) lists only found items. Without a
  usable `search`, the keys open nothing and are not taken, so the
  browser keeps them; the shortcut list leaves the row out. An empty
  query shows the hint, not "Nothing found". The title says "Find".
- TUI: already finds items only (`find.go`). Not changed.
- SwiftUI: no palette; the phone Search tab already lists found items
  only. Not changed.

## 3. Threat model

The change removes client-side entries; it adds no input, request or
path.

| Threat | Effect | Mitigation |
|---|---|---|
| Typed text leaves the client | As before | Unchanged: core 10.5 rules on `q`, pause and same server. Without a usable `search` the palette no longer opens, so no text is typed into it. |
| A found item leads somewhere unexpected | As before | Unchanged: only valid `open` paths, at most 20, opened as a drill. |
| An action no longer reachable by keyboard | Less access | Page actions keep their buttons, menu and keys. |
| A nav entry no longer reachable | Less access | When a leading region shows a page, the web sidebar draws that page, not `nav`. A `nav` entry without a `key` that the leading page leaves out is then reachable only by its path. Residual, by design: the leading page is the server's list of places; `nav` is a fallback. |
