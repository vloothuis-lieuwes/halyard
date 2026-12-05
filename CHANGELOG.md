# Changelog

## v0.2.0 (unreleased)

Breaking for libraries v0.1.x (Go, TypeScript, Elixir).
- Prefetch (core 10.3): `prefetch` on actions of kind `open` and on shell
  `nav` entries, and page requests marked `prefetch=1`. Go, TypeScript and
  Swift add a `Prefetcher` and held pages; the Lit and SwiftUI clients
  prefetch on intent. Go servers read the marker with `server.IsPrefetch`,
  Elixir with `Halyard.Plug.prefetch?/1`. The TUI does not prefetch.
- The Lit client can opt in to custom controls for unknown input types,
  including a text-authoritative native color picker.
- Form actions may provide `submitLabel` for the form's submit button,
  independently of the action label; missing or empty uses the action label.

- Actions have a `kind` (core 6.1). It replaces `submit: true` and the
  action member `dismiss`. Core kinds are `open`, `submit` and `dismiss`.
  Vocabulary kinds are type names that run on the client only. A client
  lists the ones it runs in its caps, and a manifest declares them in its
  new `actions` map.
- A client does not offer an action whose kind it does not run, and ignores
  members that do not belong to the action's kind. `to` on a submit no
  longer hides the action when a placeholder has no value.
- Class gates for blocks and fields apply to kind `submit`. Gesture gates
  apply to every kind. A gesture action has kind `open` or `submit`.
- Servers resolve a submit only against actions of kind `submit`.
- Migration: v0.1 readers do not know `kind`. For the v0.2 series, the Go
  and Elixir servers also write `"submit": true` on every action of kind
  `submit`. v0.2 readers ignore it. v0.3 stops writing it.
