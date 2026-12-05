defmodule Halyard.Caps.Store do
  @moduledoc """
  The caps tokens a server knows (spec 18.2.2, 18.2.3): pinned profiles,
  which are never forgotten, and, in modes `:open` and `:mixed`, a
  size-bounded LRU of other lists. The empty profile is always pinned.

      {Halyard.Caps.Store, name: MyApp.Caps, mode: :open, profiles: [["halyard-ui.card@1"]]}

  Options:

  - `:name` (required): the name to register.
  - `:mode`: `:open` (default) stores every posted list in an LRU of
    `:max` entries; `:mixed` stores lists until its LRU of `:max`
    entries is full and then answers a subset profile; `:closed` stores
    nothing.
  - `:max`: the LRU size. Default: 4096 in `:open`, 256 in `:mixed`, as
    in Go.
  - `:profiles`: the pinned profiles, as lists of names.

  A list is stored only under the hash the store computes itself. Lookups
  read an ETS table and do not go through the process.
  """
  use GenServer

  alias Halyard.Caps

  @type mode :: :open | :mixed | :closed

  @doc false
  def child_spec(opts),
    do: %{id: Keyword.fetch!(opts, :name), start: {__MODULE__, :start_link, [opts]}}

  @doc "Starts a store."
  @spec start_link(keyword()) :: GenServer.on_start()
  def start_link(opts) do
    name = Keyword.fetch!(opts, :name)
    GenServer.start_link(__MODULE__, opts, name: name)
  end

  @doc "Returns the caps a token stands for, or `:error` when the store does not know it."
  @spec lookup(GenServer.server(), String.t()) :: {:ok, Caps.t()} | :error
  def lookup(store, token) do
    table = table(store)

    case :ets.lookup(table, {:pinned, token}) do
      [{_, caps}] ->
        {:ok, caps}

      [] ->
        case :ets.lookup(table, {:lru, token}) do
          [{_, caps, _tick}] ->
            GenServer.cast(store, {:touch, token})
            {:ok, caps}

          [] ->
            :error
        end
    end
  end

  @doc """
  Answers `POST {base}/caps` for the posted names (spec 18.2.3): the token
  for a subset of them. The names must have passed `Halyard.Caps.new/1`.
  `keep`, a subset of `names`, is what the store keeps under the hash of
  `names`: the plug passes only the names its catalog or the core defines.
  """
  @spec post(GenServer.server(), [String.t()], [String.t()]) :: String.t()
  def post(store, names, keep \\ nil), do: GenServer.call(store, {:post, names, keep || names})

  defp table(store), do: :persistent_term.get({__MODULE__, GenServer.whereis(store)})

  @impl true
  def init(opts) do
    mode = Keyword.get(opts, :mode, :open)

    unless mode in [:open, :mixed, :closed],
      do: raise(ArgumentError, "Halyard.Caps.Store: bad mode #{inspect(mode)}")

    max = Keyword.get(opts, :max, if(mode == :mixed, do: 256, else: 4096))
    profiles = Caps.profiles(Keyword.get(opts, :profiles, []))
    table = :ets.new(__MODULE__, [:set, :protected, read_concurrency: true])
    order = :ets.new(__MODULE__, [:ordered_set, :private])

    for {h, set} <- profiles, do: :ets.insert(table, {{:pinned, h}, %Caps{names: set}})
    :persistent_term.put({__MODULE__, self()}, table)

    {:ok, %{mode: mode, max: max, profiles: profiles, table: table, order: order, tick: 0}}
  end

  @impl true
  def terminate(_reason, _s), do: :persistent_term.erase({__MODULE__, self()})

  @impl true
  def handle_call({:post, names, keep}, _from, s) do
    {:ok, posted} = Caps.new(names)
    {:ok, caps} = Caps.new(keep)
    own = Caps.hash(names)

    cond do
      Map.has_key?(s.profiles, own) ->
        {:reply, own, s}

      :ets.member(s.table, {:lru, own}) ->
        {:reply, own, touch(s, own)}

      s.mode == :open or (s.mode == :mixed and lru_size(s) < s.max) ->
        {:reply, own, store(s, own, caps)}

      true ->
        {:reply, Caps.snap(s.profiles, posted.names), s}
    end
  end

  @impl true
  def handle_cast({:touch, token}, s) do
    if :ets.member(s.table, {:lru, token}), do: {:noreply, touch(s, token)}, else: {:noreply, s}
  end

  defp lru_size(s), do: :ets.info(s.order, :size)

  defp store(s, h, caps) do
    s = if lru_size(s) >= s.max, do: evict(s), else: s
    tick = s.tick + 1
    :ets.insert(s.table, {{:lru, h}, caps, tick})
    :ets.insert(s.order, {tick, h})
    %{s | tick: tick}
  end

  defp touch(s, h) do
    [{_, caps, old}] = :ets.lookup(s.table, {:lru, h})
    :ets.delete(s.order, old)
    tick = s.tick + 1
    :ets.insert(s.table, {{:lru, h}, caps, tick})
    :ets.insert(s.order, {tick, h})
    %{s | tick: tick}
  end

  defp evict(s) do
    case :ets.first(s.order) do
      :"$end_of_table" ->
        s

      tick ->
        [{_, h}] = :ets.lookup(s.order, tick)
        :ets.delete(s.order, tick)
        :ets.delete(s.table, {:lru, h})
        s
    end
  end
end
