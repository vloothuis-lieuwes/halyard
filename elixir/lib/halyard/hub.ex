defmodule Halyard.Hub do
  @moduledoc """
  Wakes streams when something changed. The hub is a named `Registry`.
  Start it in the application's supervision tree:

      children = [{Halyard.Hub, name: MyApp.Hub}]

  and pass `hub: MyApp.Hub` to `Halyard.Plug`. A subscriber receives
  `{Halyard.Hub, hub}` on a wake-up. Wake-ups coalesce in the stream,
  which drops repeated messages before it fetches the page.
  """

  @key :subscribers

  @doc "Returns the child spec of a hub named `opts[:name]`."
  @spec child_spec(keyword()) :: Supervisor.child_spec()
  def child_spec(opts) do
    name = Keyword.fetch!(opts, :name)
    %{Registry.child_spec(keys: :duplicate, name: name) | id: {__MODULE__, name}}
  end

  @doc """
  Subscribes the calling process to `topics`. With no topics it is woken
  by every notify.
  """
  @spec subscribe(atom(), [String.t()]) :: :ok
  def subscribe(hub, topics \\ []) do
    {:ok, _} = Registry.register(hub, @key, topics)
    :ok
  end

  @doc "Ends every subscription of the calling process."
  @spec unsubscribe(atom()) :: :ok
  def unsubscribe(hub), do: Registry.unregister(hub, @key)

  @doc """
  Wakes the subscribers of any of `topics`. With no topics it wakes every
  subscriber. A subscriber with no topics is woken by every notify.
  """
  @spec notify(atom(), [String.t()]) :: :ok
  def notify(hub, topics \\ []) do
    Registry.dispatch(hub, @key, fn entries ->
      for {pid, sub} <- entries, topics == [] or sub == [] or Enum.any?(topics, &(&1 in sub)) do
        send(pid, {__MODULE__, hub})
      end
    end)
  end
end
