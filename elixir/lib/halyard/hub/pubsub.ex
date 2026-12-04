if Code.ensure_loaded?(Phoenix.PubSub) do
  defmodule Halyard.Hub.PubSub do
    @moduledoc """
    A hub on `Phoenix.PubSub`, so a notify on one node wakes streams on
    every node. Pass the name of a running PubSub server:

        forward "/halyard", Halyard.Plug,
          provider: MyApp.Pages,
          hub: {Halyard.Hub.PubSub, MyApp.PubSub}

        # After a write outside Halyard.Plug:
        Halyard.Hub.notify({Halyard.Hub.PubSub, MyApp.PubSub}, ["ticket"])

    The adapter uses the PubSub topic `"halyard:hub"`. A notify sends one
    message to each node, and wakes each matching stream once.

    Requirements:

      * A stream on another node fetches its page right after the wake-up.
        The provider must read the write by then, so read from a source
        that every node sees at once, not from a per-node cache.
      * Topics travel to every node, or to Redis with
        `Phoenix.PubSub.Redis`. Do not put secrets or personal data in them.
      * Every node must run a version of this module that reads the same
        message.

    When the broadcast fails, the adapter still wakes the streams on this
    node and returns the error.
    """
    @behaviour Halyard.Hub.Adapter

    @topic "halyard:hub"

    @impl true
    # The topics are wrapped: Phoenix.PubSub refuses metadata shaped like
    # [module | term], which a topic list of atoms is.
    def subscribe(pubsub, topics),
      do: Phoenix.PubSub.subscribe(pubsub, @topic, metadata: {:halyard_topics, topics})

    @impl true
    def unsubscribe(pubsub), do: Phoenix.PubSub.unsubscribe(pubsub, @topic)

    @impl true
    def notify(pubsub, topics) do
      msg = {:halyard_notify, pubsub, topics}

      case Phoenix.PubSub.broadcast(pubsub, @topic, msg, __MODULE__.Dispatcher) do
        :ok ->
          :ok

        err ->
          # The local subscribers were skipped too; wake them at least.
          Phoenix.PubSub.local_broadcast(pubsub, @topic, msg, __MODULE__.Dispatcher)
          err
      end
    end

    defmodule Dispatcher do
      @moduledoc false
      # Runs on every node with the local subscriptions and their topics.
      # The message comes from another node or from Redis, so anything of
      # another shape is dropped rather than raised on.
      def dispatch(entries, _from, {:halyard_notify, pubsub, topics}) when is_list(topics) do
        wake = {Halyard.Hub, {Halyard.Hub.PubSub, pubsub}}

        for {pid, {:halyard_topics, sub}} when is_list(sub) <- entries,
            Halyard.Hub.wakes?(sub, topics),
            do: send(pid, wake)

        :ok
      end

      def dispatch(_entries, _from, _msg), do: :ok
    end
  end
end
