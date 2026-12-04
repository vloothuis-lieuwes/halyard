defmodule Halyard.Hub.Adapter do
  @moduledoc """
  A hub that wakes streams, other than the local `Halyard.Hub`. Pass it as
  `{adapter, arg}`, such as `{Halyard.Hub.PubSub, MyApp.PubSub}`.

  After `c:subscribe/2`, the calling process receives
  `{Halyard.Hub, {adapter, arg}}` when a notify matches. A notify with
  topics wakes subscribers of any of them, and subscribers without topics.
  A notify without topics wakes every subscriber. Topics are compared with
  `==`.
  """

  @doc "Subscribes the calling process to `topics`."
  @callback subscribe(arg :: term(), topics :: [term()]) :: :ok | {:error, term()}

  @doc """
  Ends every subscription of the calling process. It takes no topics,
  because the process may serve another request afterwards.
  """
  @callback unsubscribe(arg :: term()) :: :ok

  @doc "Wakes the subscribers that match `topics`."
  @callback notify(arg :: term(), topics :: [term()]) :: :ok | {:error, term()}
end

defmodule Halyard.Hub do
  @moduledoc """
  Wakes streams when something changed. The local hub is a named
  `Registry`. Start it in the application's supervision tree:

      children = [{Halyard.Hub, name: MyApp.Hub}]

  and pass `hub: MyApp.Hub` to `Halyard.Plug`. A subscriber receives
  `{Halyard.Hub, hub}` on a wake-up. Wake-ups coalesce in the stream,
  which drops repeated messages before it fetches the page.

  The local hub wakes streams on one node only. On a cluster, use an
  adapter such as `Halyard.Hub.PubSub` and pass `{adapter, arg}` as the
  hub. The functions here take either form.

  Topics come from the application. They may travel to other nodes, so
  they must not hold secrets or personal data.
  """

  @key :subscribers

  @typedoc "The name of a local hub, or `{adapter, arg}`."
  @type t :: atom() | {module(), term()}

  @doc "Returns the child spec of a local hub named `opts[:name]`."
  @spec child_spec(keyword()) :: Supervisor.child_spec()
  def child_spec(opts) do
    name = Keyword.fetch!(opts, :name)
    %{Registry.child_spec(keys: :duplicate, name: name) | id: {__MODULE__, name}}
  end

  @doc """
  Subscribes the calling process to `topics`. With no topics it is woken
  by every notify.
  """
  @spec subscribe(t(), [term()]) :: :ok | {:error, term()}
  def subscribe(hub, topics \\ [])
  def subscribe({adapter, arg}, topics), do: adapter.subscribe(arg, topics)

  def subscribe(hub, topics) do
    {:ok, _} = Registry.register(hub, @key, topics)
    :ok
  end

  @doc "Ends every subscription of the calling process."
  @spec unsubscribe(t()) :: :ok
  def unsubscribe({adapter, arg}), do: adapter.unsubscribe(arg)
  def unsubscribe(hub), do: Registry.unregister(hub, @key)

  @doc """
  Wakes the subscribers of any of `topics`. With no topics it wakes every
  subscriber. A subscriber with no topics is woken by every notify.
  """
  @spec notify(t(), [term()]) :: :ok | {:error, term()}
  def notify(hub, topics \\ [])
  def notify({adapter, arg}, topics), do: adapter.notify(arg, topics)

  def notify(hub, topics) do
    Registry.dispatch(hub, @key, fn entries ->
      for {pid, sub} <- entries, wakes?(sub, topics), do: send(pid, {__MODULE__, hub})
    end)
  end

  @doc false
  # Whether a subscriber of `sub` is woken by a notify of `topics`.
  def wakes?(sub, topics), do: topics == [] or sub == [] or Enum.any?(topics, &(&1 in sub))

  @doc false
  # Whether `hub` has the shape of a hub. A misspelled name passes.
  def valid?({adapter, _arg}) when is_atom(adapter) do
    Code.ensure_loaded?(adapter) and function_exported?(adapter, :subscribe, 2) and
      function_exported?(adapter, :unsubscribe, 1) and function_exported?(adapter, :notify, 2)
  end

  def valid?(hub), do: is_atom(hub) and hub not in [nil, true, false]
end
