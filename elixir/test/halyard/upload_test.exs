defmodule Halyard.UploadTest do
  use ExUnit.Case, async: true

  import Plug.Test
  import Plug.Conn

  alias Halyard.UploadTokens

  defmodule Provider do
    @behaviour Halyard.Provider

    @impl true
    def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.1", title: "T"}}
    @impl true
    def page(_conn, _path, _caps), do: {:error, :not_found}
    @impl true
    def submit(_conn, _s, _caps), do: {:ok, %Halyard.Outcome{outcome: "stored"}}

    @impl true
    def authorize_upload(_conn), do: :ok

    @impl true
    def upload(conn, "refuse.exe", _ct, _path, _size), do: send_back(conn, :refused)

    def upload(conn, name, ct, path, size) do
      body = File.read!(path)
      true = byte_size(body) == size
      send(conn.assigns.test, {:uploaded, name, ct, body})
      {:ok, UploadTokens.put(conn.assigns.tokens, Halyard.Plug.authorization(conn), body)}
    end

    defp send_back(conn, reason) do
      send(conn.assigns.test, :refused)
      {:error, reason}
    end
  end

  defmodule NoUploads do
    @behaviour Halyard.Provider
    @impl true
    def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.1", title: "T"}}
    @impl true
    def page(_conn, _path, _caps), do: {:error, :not_found}
    @impl true
    def submit(_conn, _s, _caps), do: {:ok, %Halyard.Outcome{outcome: "stored"}}
  end

  @boundary "xyzboundary"

  defp multipart(part, name, body) do
    "--#{@boundary}\r\nContent-Disposition: form-data; name=\"#{part}\"; filename=\"#{name}\"\r\n" <>
      "Content-Type: text/plain\r\n\r\n#{body}\r\n--#{@boundary}--\r\n"
  end

  defp upload(body, opts \\ [], headers \\ [{"halyard-upload", "1"}]) do
    {:ok, tokens} = UploadTokens.start_link()
    provider = Keyword.get(opts, :provider, Provider)

    conn =
      Enum.reduce(
        [
          {"content-type", "multipart/form-data; boundary=#{@boundary}"},
          {"authorization", "Bearer ann"}
        ] ++
          headers,
        conn(:post, "/upload", body),
        fn {k, v}, c -> put_req_header(c, k, v) end
      )
      |> assign(:test, self())
      |> assign(:tokens, tokens)
      |> Halyard.Plug.call(
        Halyard.Plug.init([provider: provider] ++ Keyword.delete(opts, :provider))
      )

    {conn, tokens}
  end

  test "stores a file and answers an owner-bound id" do
    {conn, tokens} = upload(multipart("file", "a.txt", "hello"))
    assert conn.status == 200
    %{"id" => id} = JSON.decode!(conn.resp_body)
    assert byte_size(id) >= 22
    assert_received {:uploaded, "a.txt", "text/plain", "hello"}
    assert UploadTokens.take(tokens, "Bearer bob", id) == :error
    assert UploadTokens.take(tokens, "Bearer ann", id) == {:ok, "hello"}
    assert UploadTokens.take(tokens, "Bearer ann", id) == :error
  end

  test "refusals" do
    body = multipart("file", "a.txt", "x")
    assert elem(upload(body, [], []), 0).status == 400
    assert elem(upload(body, [], [{"halyard-upload", "yes"}]), 0).status == 400
    assert elem(upload(multipart("other", "a.txt", "x")), 0).status == 400

    assert elem(upload(multipart("file", "a.txt", String.duplicate("x", 100)), max_upload: 10), 0).status ==
             413

    assert elem(
             upload(multipart("file", "a.txt", String.duplicate("x", 2_200_000)), max_upload: 10),
             0
           ).status ==
             413

    assert elem(upload(multipart("file", "refuse.exe", "x")), 0).status == 400
    assert_received :refused
    refute_received {:uploaded, _, _, _}

    {conn, _} = upload(body, [], [{"halyard-upload", "1"}, {"content-type", "text/plain"}])
    assert conn.status == 400
  end

  test "no endpoint without the callback" do
    assert elem(upload(multipart("file", "a.txt", "x"), provider: NoUploads), 0).status == 404
  end

  test "tokens expire after an hour" do
    now = :counters.new(1, [])
    {:ok, t} = UploadTokens.start_link(clock: fn -> :counters.get(now, 1) end)
    id = UploadTokens.put(t, "ann", 1)
    :counters.add(now, 1, UploadTokens.ttl_ms())
    assert UploadTokens.take(t, "ann", id) == :error
    refute UploadTokens.new_id() == UploadTokens.new_id()
  end

  defp clock do
    now = :counters.new(1, [])
    {now, fn -> :counters.get(now, 1) end}
  end

  test "tokens are capped per owner and in total" do
    {now, f} = clock()
    {:ok, t} = UploadTokens.start_link(clock: f, per_owner: 2, total: 3)
    {:ok, a1} = UploadTokens.store(t, "ann", 1)
    {:ok, _} = UploadTokens.store(t, "ann", 2)
    assert UploadTokens.store(t, "ann", 3) == {:error, :too_many}
    assert UploadTokens.room(t, "ann") == {:error, :too_many}
    assert UploadTokens.put(t, "ann", 3) == nil
    {:ok, _} = UploadTokens.store(t, "bob", 1)
    assert UploadTokens.store(t, "cat", 1) == {:error, :too_many}
    assert {:ok, 1} = UploadTokens.take(t, "ann", a1)
    assert UploadTokens.room(t, "ann") == :ok
    :counters.add(now, 1, UploadTokens.ttl_ms())
    assert {:ok, _} = UploadTokens.store(t, "cat", 1)
    assert {1, 1} = UploadTokens.size(t)
  end

  test "on_expire gets each unclaimed upload once" do
    {now, f} = clock()
    me = self()
    {:ok, t} = UploadTokens.start_link(clock: f, on_expire: &send(me, {:expired, &1, &2}))
    {:ok, taken} = UploadTokens.store(t, "ann", "taken")
    {:ok, _} = UploadTokens.store(t, "ann", "left")
    :counters.add(now, 1, 60_000)
    {:ok, _} = UploadTokens.store(t, "bob", "later")
    {:ok, "taken"} = UploadTokens.take(t, "ann", taken)
    :counters.add(now, 1, UploadTokens.ttl_ms() - 60_000)
    :ok = UploadTokens.sweep(t)
    assert_received {:expired, "ann", "left"}
    refute_received {:expired, _, _}
    :counters.add(now, 1, 60_000)
    :ok = UploadTokens.sweep(t)
    :ok = UploadTokens.sweep(t)
    assert_received {:expired, "bob", "later"}
    refute_received {:expired, _, _}
  end

  test "the store sweeps on a timer" do
    {now, f} = clock()
    me = self()

    {:ok, t} =
      UploadTokens.start_link(clock: f, sweep_every: 5, on_expire: fn _, v -> send(me, v) end)

    {:ok, _} = UploadTokens.store(t, "ann", :gone)
    :counters.add(now, 1, UploadTokens.ttl_ms())
    assert_receive :gone, 1000
  end

  test "taken ids do not pile up in the queue" do
    {:ok, t} = UploadTokens.start_link()

    for i <- 1..20_000 do
      {:ok, id} = UploadTokens.store(t, "ann", i)
      {:ok, ^i} = UploadTokens.take(t, "ann", id)
    end

    {live, queued} = UploadTokens.size(t)
    assert queued <= 2 * live + 64
  end
end
