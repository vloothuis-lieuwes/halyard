defmodule Halyard.UploadTokens do
  @moduledoc """
  Maps upload ids to values the application keeps, such as the id of a
  stored attachment (spec 11.1). Each id is random (128 bits), bound to an
  owner and expires one hour after `store/3` unless `take/3` used it.

      {:ok, _} = Halyard.UploadTokens.start_link(name: MyApp.Uploads, on_expire: &MyApp.delete/2)
      {:ok, id} = Halyard.UploadTokens.store(MyApp.Uploads, owner, attachment_id)
      {:ok, attachment_id} = Halyard.UploadTokens.take(MyApp.Uploads, owner, id)

  The store caps the pending ids per owner and in total, and sweeps expired
  ids in amortized constant time: ids expire in the order they were
  stored, so a sweep only looks at the front of a queue.

  The store is in memory. Ids do not survive a restart and are not shared
  between nodes: route a user's upload and submit to the same node, or keep
  ids in a shared store with the same rules. Files whose ids were lost that
  way never reach `:on_expire`; the application deletes stored files older
  than the TTL that no submit claimed.
  """
  use GenServer
  require Logger

  @ttl_ms 3_600_000
  @per_owner 50
  @total 10_000

  @doc "How long an upload id lives without a submit using it, in milliseconds."
  @spec ttl_ms() :: pos_integer()
  def ttl_ms, do: @ttl_ms

  @doc """
  Starts the store. Options:

  - `:name`: the process name.
  - `:per_owner`: the most pending ids of one owner. Default: 50.
  - `:total`: the most pending ids of all owners. Default: 10000.
  - `:on_expire`: a function `(owner, value)` called once for each id that
    expires before a submit took it, so the application can delete the
    stored file (spec 11.1). It runs in the store's process; keep it short.
  - `:sweep_every`: milliseconds between sweeps. Default: 60000. `nil`:
    sweep only on `store/3`, `room/2`, `take/3` and `sweep/1`.
  - `:clock`: a zero-arity function returning milliseconds (for tests).
  """
  def start_link(opts \\ []) do
    GenServer.start_link(__MODULE__, opts, Keyword.take(opts, [:name]))
  end

  @doc "Returns a random upload id with 128 bits, base64url-encoded."
  @spec new_id() :: String.t()
  def new_id, do: :crypto.strong_rand_bytes(16) |> Base.url_encode64(padding: false)

  @doc """
  Stores value for owner and returns `{:ok, id}` with a new upload id, or
  `{:error, :too_many}` when owner already holds `:per_owner` pending ids
  or all owners together hold `:total`. It also drops expired ids.
  """
  @spec store(GenServer.server(), String.t(), term()) ::
          {:ok, String.t()} | {:error, :too_many | :forbidden}
  def store(store, owner, value) when is_binary(owner) and owner != "",
    do: GenServer.call(store, {:store, owner, value})

  def store(_store, _owner, _value), do: {:error, :forbidden}

  @doc "`store/3` without the error: returns nil when it refuses. Prefer `store/3`."
  @spec put(GenServer.server(), String.t(), term()) :: String.t() | nil
  def put(store, owner, value) do
    case store(store, owner, value) do
      {:ok, id} -> id
      {:error, _} -> nil
    end
  end

  @doc """
  Returns `{:error, :forbidden}` for an empty or nil owner,
  `{:error, :too_many}` when `store/3` would refuse owner now, else `:ok`. Call it from `c:Halyard.Provider.authorize_upload/1` to refuse
  before the body is read. Another request can still fill the room first.
  """
  @spec room(GenServer.server(), String.t()) :: :ok | {:error, :too_many | :forbidden}
  def room(store, owner) when is_binary(owner) and owner != "",
    do: GenServer.call(store, {:room, owner})

  def room(_store, _owner), do: {:error, :forbidden}

  @doc """
  Returns `{:ok, value}` and removes the id when it exists, has not expired
  and belongs to owner, which is not empty. Otherwise returns `:error` and
  keeps the id, so another user cannot use up someone else's upload.
  Refuse all these cases with the same problem; `claim/4` does that.
  """
  @spec take(GenServer.server(), String.t(), String.t()) :: {:ok, term()} | :error
  def take(store, owner, id) when is_binary(owner) and owner != "" and is_binary(id),
    do: GenServer.call(store, {:take, owner, id})

  def take(_store, _owner, _id), do: :error

  @doc """
  Takes the upload id that the submit carries as the value of the file
  input `input`, for owner. When the value is not a string, or `take/3`
  refuses it, returns `{:error, problem}` with code `invalid` and path
  `/values/<input>`, the same for an unknown, expired and foreign id.
  """
  @spec claim(GenServer.server(), String.t(), Halyard.Submit.t(), String.t()) ::
          {:ok, term()} | {:error, Halyard.Problem.t()}
  def claim(store, owner, %Halyard.Submit{values: values}, input) do
    case take(store, owner, Map.get(values || %{}, input)) do
      {:ok, v} ->
        {:ok, v}

      :error ->
        path = "/values/" <> (input |> String.replace("~", "~0") |> String.replace("/", "~1"))

        {:error,
         %Halyard.Problem{
           code: "invalid",
           path: path,
           detail: "The upload is unknown or expired. Upload the file again."
         }}
    end
  end

  @doc "Drops expired ids and calls `:on_expire` for each."
  @spec sweep(GenServer.server()) :: :ok
  def sweep(store), do: GenServer.call(store, :sweep)

  @doc false
  def size(store), do: GenServer.call(store, :size)

  @impl true
  def init(opts) do
    s = %{
      clock: Keyword.get(opts, :clock, fn -> System.monotonic_time(:millisecond) end),
      per_owner: Keyword.get(opts, :per_owner, @per_owner),
      total: Keyword.get(opts, :total, @total),
      on_expire: Keyword.get(opts, :on_expire),
      every: Keyword.get(opts, :sweep_every, 60_000),
      m: %{},
      owners: %{},
      queue: :queue.new(),
      qlen: 0
    }

    schedule(s)
    {:ok, s}
  end

  @impl true
  def handle_call({:store, owner, value}, _from, s) do
    s = sweep_now(s)

    case room_for(s, owner) do
      :ok ->
        id = new_id()
        exp = s.clock.() + @ttl_ms

        s = %{
          s
          | m: Map.put(s.m, id, {owner, value, exp}),
            owners: Map.update(s.owners, owner, 1, &(&1 + 1)),
            queue: :queue.in({id, exp}, s.queue),
            qlen: s.qlen + 1
        }

        {:reply, {:ok, id}, s}

      err ->
        {:reply, err, s}
    end
  end

  def handle_call({:room, owner}, _from, s) do
    s = sweep_now(s)
    {:reply, room_for(s, owner), s}
  end

  def handle_call({:take, owner, id}, _from, s) do
    s = sweep_now(s)

    case Map.fetch(s.m, id) do
      {:ok, {^owner, value, _}} -> {:reply, {:ok, value}, compact(drop(s, id, owner))}
      _ -> {:reply, :error, s}
    end
  end

  def handle_call(:sweep, _from, s), do: {:reply, :ok, sweep_now(s)}
  def handle_call(:size, _from, s), do: {:reply, {map_size(s.m), s.qlen}, s}

  @impl true
  def handle_info(:sweep, s) do
    s = sweep_now(s)
    schedule(s)
    {:noreply, s}
  end

  defp schedule(%{every: nil}), do: :ok
  defp schedule(%{every: ms}), do: Process.send_after(self(), :sweep, ms)

  defp room_for(s, owner) do
    if map_size(s.m) >= s.total or Map.get(s.owners, owner, 0) >= s.per_owner,
      do: {:error, :too_many},
      else: :ok
  end

  defp drop(s, id, owner) do
    owners =
      case Map.fetch!(s.owners, owner) do
        1 -> Map.delete(s.owners, owner)
        n -> Map.put(s.owners, owner, n - 1)
      end

    %{s | m: Map.delete(s.m, id), owners: owners}
  end

  # Pops expired ids from the front of the queue. Each id enters and leaves
  # the queue once. Taken ids stay queued until they would have expired or
  # until compact/1 drops them.
  defp sweep_now(s), do: sweep_now(s, s.clock.())

  defp sweep_now(s, now) do
    case :queue.peek(s.queue) do
      {:value, {id, exp}} when exp <= now ->
        s = %{s | queue: :queue.drop(s.queue), qlen: s.qlen - 1}

        case Map.fetch(s.m, id) do
          {:ok, {owner, value, ^exp}} ->
            expired(s, owner, value)
            sweep_now(drop(s, id, owner), now)

          _ ->
            sweep_now(s, now)
        end

      _ ->
        s
    end
  end

  defp compact(s) do
    if s.qlen > 2 * map_size(s.m) + 64 do
      q = :queue.filter(fn {id, _} -> Map.has_key?(s.m, id) end, s.queue)
      %{s | queue: q, qlen: :queue.len(q)}
    else
      s
    end
  end

  defp expired(%{on_expire: nil}, _owner, _value), do: :ok

  defp expired(%{on_expire: f}, owner, value) do
    f.(owner, value)
  rescue
    e -> Logger.error("halyard upload tokens: on_expire raised: " <> Exception.message(e))
  end
end
