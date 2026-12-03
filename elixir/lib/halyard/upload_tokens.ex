defmodule Halyard.UploadTokens do
  @moduledoc """
  Maps upload ids to values the application keeps, such as the id of a
  stored attachment (spec 11.1). Each id is random (128 bits), bound to an
  owner and expires one hour after `put/3` unless `take/3` used it.

      {:ok, _} = Halyard.UploadTokens.start_link(name: MyApp.Uploads)
      id = Halyard.UploadTokens.put(MyApp.Uploads, owner, attachment_id)
      {:ok, attachment_id} = Halyard.UploadTokens.take(MyApp.Uploads, owner, id)
  """
  use Agent

  @ttl_ms 3_600_000

  @doc "How long an upload id lives without a submit using it, in milliseconds."
  @spec ttl_ms() :: pos_integer()
  def ttl_ms, do: @ttl_ms

  @doc "Starts the store. Options: `:name`, and `:clock`, a zero-arity function returning milliseconds (for tests)."
  def start_link(opts \\ []) do
    clock = Keyword.get(opts, :clock, fn -> System.monotonic_time(:millisecond) end)
    Agent.start_link(fn -> %{clock: clock, m: %{}} end, Keyword.take(opts, [:name]))
  end

  @doc "Returns a random upload id with 128 bits, base64url-encoded."
  @spec new_id() :: String.t()
  def new_id, do: :crypto.strong_rand_bytes(16) |> Base.url_encode64(padding: false)

  @doc "Stores value for owner and returns a new upload id. It also drops expired ids."
  @spec put(Agent.agent(), String.t(), term()) :: String.t()
  def put(store, owner, value) do
    id = new_id()

    Agent.update(store, fn %{clock: clock, m: m} = s ->
      now = clock.()
      m = m |> Enum.reject(fn {_, {_, _, exp}} -> now >= exp end) |> Map.new()
      %{s | m: Map.put(m, id, {owner, value, now + @ttl_ms})}
    end)

    id
  end

  @doc """
  Returns `{:ok, value}` and removes the id when it exists, has not expired
  and belongs to owner. Otherwise returns `:error` and keeps the id, so
  another user cannot use up someone else's upload. Refuse all three cases
  with the same problem.
  """
  @spec take(Agent.agent(), String.t(), String.t()) :: {:ok, term()} | :error
  def take(store, owner, id) do
    Agent.get_and_update(store, fn %{clock: clock, m: m} = s ->
      case Map.fetch(m, id) do
        {:ok, {^owner, value, exp}} ->
          if clock.() < exp,
            do: {{:ok, value}, %{s | m: Map.delete(m, id)}},
            else: {:error, %{s | m: Map.delete(m, id)}}

        _ ->
          {:error, s}
      end
    end)
  end
end
