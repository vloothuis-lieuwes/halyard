# Pluggable hub and Phoenix.PubSub: design

Status: implemented in `lib/halyard/hub.ex` and `lib/halyard/hub/pubsub.ex`.

## 1. Goal

`Halyard.Hub` is a local `Registry`. On a cluster, a submit handled on node A
does not wake streams on node B, so their clients see changes late or never.
Phoenix applications already run `Phoenix.PubSub` across their nodes. This
change makes the hub pluggable and adds an adapter on `Phoenix.PubSub`.

Out of scope: a separate `halyard_phoenix` package, router macros, telemetry.

## 2. Interface

The `:hub` option of `Halyard.Plug`, and the first argument of
`Halyard.Hub.subscribe/2`, `unsubscribe/1` and `notify/2`, is a hub:

- an atom: the name of a local `Halyard.Hub`, as today;
- `{module, arg}`: a module that implements the behaviour
  `Halyard.Hub.Adapter`, with its argument.

```elixir
# Local, unchanged:
forward "/halyard", Halyard.Plug, provider: MyApp.Pages, hub: MyApp.Hub

# Across the cluster:
forward "/halyard", Halyard.Plug,
  provider: MyApp.Pages,
  hub: {Halyard.Hub.PubSub, MyApp.PubSub}

# After a write outside Halyard.Plug:
Halyard.Hub.notify({Halyard.Hub.PubSub, MyApp.PubSub}, ["ticket"])
```

`Halyard.Hub.Adapter` has three callbacks:

```elixir
@callback subscribe(arg :: term(), topics :: [term()]) :: :ok | {:error, term()}
@callback unsubscribe(arg :: term()) :: :ok
@callback notify(arg :: term(), topics :: [term()]) :: :ok | {:error, term()}
```

The contract is the one `Halyard.Hub` has today:

- After `subscribe(arg, topics)`, the calling process receives
  `{Halyard.Hub, {module, arg}}` when a notify matches. The hub term in the
  message equals the `:hub` option, so the stream's existing `receive`
  matches it.
- A notify with topics wakes subscribers of any of them, and subscribers
  without topics. A notify without topics wakes every subscriber. Topics
  are compared with `==`, so any term works, as with the local hub.
- A second `subscribe` adds a second subscription, as `Registry` does. The
  stream subscribes once.
- `unsubscribe(arg)` ends every subscription of the calling process for
  that hub, without being told the topics, because the stream process may
  serve another request afterwards (Bandit reuses it).

A notify can fail with the PubSub adapter (an unknown PubSub name, a
transport error). `Halyard.Plug` calls notify after the provider has stored
the write, so a failed notify is logged and the submit is answered as
usual. A raise in notify is handled the same way.

`Halyard.Plug.init/1` checks the option: an atom other than `nil`, `true`
and `false`, or a tuple whose module is loaded (`Code.ensure_loaded?/1`)
and exports the three callbacks. Anything else raises `ArgumentError`. The
check cannot catch a misspelled registry or PubSub name. Under a Phoenix
router `forward`, Phoenix calls `init/1` on every request, so the error
appears on the first request rather than at start. A `Plug.Router`
`forward` calls `init/1` at compile time.

The stream subscribes inside its cleanup block, so a failed or raising
subscribe still unsubscribes. The client then gets the generic 500 error. A
raise in subscribe or unsubscribe is logged and does not replace the
stream's own result.

## 3. Halyard.Hub.PubSub

`arg` is the name of a running `Phoenix.PubSub` server. The adapter uses one
PubSub topic, `"halyard:hub"`, and Phoenix.PubSub's custom dispatching:

- `subscribe(name, topics)` calls `Phoenix.PubSub.subscribe(name,
  "halyard:hub", metadata: {:halyard_topics, topics})`. The tuple is
  needed because Phoenix.PubSub refuses metadata shaped like
  `[module | term]`, which a list of atom topics is.
- `notify(name, topics)` broadcasts `{:halyard_notify, name, topics}` with the
  dispatcher `Halyard.Hub.PubSub.Dispatcher`. On every node, the dispatcher
  receives the local subscriptions with their topics, applies the filter of
  `Halyard.Hub.notify/2`, and sends `{Halyard.Hub, {Halyard.Hub.PubSub,
  name}}` to each match.
- `unsubscribe(name)` calls `Phoenix.PubSub.unsubscribe(name, "halyard:hub")`.
- When `Phoenix.PubSub.broadcast/4` returns an error, the local subscribers
  were skipped too, so the adapter then calls `local_broadcast/4` and
  returns the error. Local streams are woken at least.

So a notify sends one message per node, and a subscriber is woken at most
once per notify. Topics never become PubSub topic names. The dispatcher
module must exist on every node. A change to the `{:halyard_notify, name, topics}`
message would break a rolling deploy with mixed versions.

The module compiles only when `Phoenix.PubSub` is loaded, as `Halyard.Plug`
does with Plug. `phoenix_pubsub` becomes an optional dependency (MIT
licence, the same as this package).

Requirement for the application: a stream on another node fetches its page
right after the wake-up. The provider must then read the write, so it must
read from a source that every node sees at once (the primary database, no
per-node cache). Otherwise the stream sees the old position and waits for
the next wake-up.

The Go server keeps its concrete hub. This is a difference between the two
runtimes and is listed in `DESIGN.md` section 7.

## 4. Threat model

The hub carries wake-ups only. A woken stream fetches the page again through
the provider, with the stream's own connection and authorisation, so a
wake-up cannot reveal or change data. The threats are about cost and about
messages that cross the PubSub transport.

| Threat | Mitigation |
|---|---|
| Someone who can write to the PubSub transport sends fake wake-ups. With the default adapter that is any node of the Erlang cluster; with `Phoenix.PubSub.Redis` it is anyone with write access to that Redis server. | Accepted. Cluster nodes already trust each other fully, and a Redis server used for PubSub must be protected by the application. A wake-up only makes streams fetch their page again. |
| A malformed message from another node, an older version or Redis crashes the PubSub worker. | The dispatcher drops any message or subscription entry of another shape. Tested. |
| Topics leave the node. They travel in the broadcast to every node, or to Redis. | Topics come from the application. The `Halyard.Provider` and `Halyard.Hub.PubSub` docs say not to put secrets or personal data in them. The README asks for TLS on distribution and Redis links that cross a network. |
| A burst of notifies makes every stream fetch its page many times. | The stream drops repeated messages before it fetches, and the dispatcher sends at most one message per subscriber per notify. Limits on notify rate belong to the application, as with the local hub. |
| A notify or a stream with many topics costs memory or time. | Topics are computed by the application (`Provider.topics/2` and `Outcome.topics`), possibly from the request path. The `Provider` doc asks to keep the list short. The dispatcher compares them per subscriber, as the local hub does. |
| A failed notify turns a stored submit into an error, or skips local streams. | The plug logs and continues; the adapter falls back to a local broadcast. Tested. |
| A stream process keeps subscriptions after the stream ends. | The stream subscribes inside its cleanup block, unsubscribes when it ends and drops leftover messages. A message already in flight can still arrive afterwards; it causes at most one extra page fetch in the next stream on that process. A test reuses one process for two streams. |
| A wrong `:hub` option silently disables wake-ups. | `init/1` raises `ArgumentError` for a value of the wrong shape. A misspelled name is not detected. |
| A lost notify, or a split cluster, leaves a client behind. | Accepted, as in Phoenix.PubSub. The client gets the current page on its next reconnect or action. |
| Messages from another hub wake a stream. | The stream matches the exact hub term `{Halyard.Hub, hub}`. |

No new endpoint and no new data stored. The only new input is wake-up
messages from cluster nodes or Redis, checked in the dispatcher and trusted
as in the first row.

## 5. Tests

- The adapter contract, run against both the local hub and the PubSub
  adapter: topics, no topics, non-binary topics, unsubscribe, at most one
  message per notify.
- A failing or raising notify: the submit is answered as usual, and the
  PubSub adapter still wakes local streams.
- A failing subscribe: the stream answers 500 and logs both errors.
- The dispatcher drops malformed messages and subscription entries.
- `Halyard.Plug` with the PubSub hub: a submit wakes a stream; a stream
  process that served one stream does not receive wake-ups for the next.
- `init/1` refuses a bad `:hub` option.
- Two nodes, using OTP's `:peer`: a notify on one node wakes a subscriber on
  the other. The test helper starts `epmd` and distribution; when that
  fails, the test is excluded and the run says so. The peer gets the test
  code paths and starts a PubSub server of the same name.

## 6. Docs

- `Halyard.Hub`, `Halyard.Plug` and README: the hub forms, and a Phoenix
  section on mounting (`forward` in the router calls `init/1` per request,
  `Plug.Parsers` in the endpoint and its body limit), the PubSub hub and the
  read-your-writes requirement.
- `DESIGN.md`: the module table.
