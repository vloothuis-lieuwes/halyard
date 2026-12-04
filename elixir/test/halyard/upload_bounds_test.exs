defmodule Halyard.UploadBoundsTest do
  @moduledoc "Upload limits that need the VM to themselves: time, memory and temporary files."
  use ExUnit.Case, async: false

  import Plug.Test
  import Plug.Conn

  alias Halyard.UploadTokens

  defmodule P do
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
    def upload(conn, name, _ct, path, _size) do
      send(conn.assigns.test, {:upload_called, name, File.read!(path)})
      {:ok, UploadTokens.new_id()}
    end
  end

  defmodule NoAuth do
    @behaviour Halyard.Provider
    @impl true
    def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.1", title: "T"}}
    @impl true
    def page(_conn, _path, _caps), do: {:error, :not_found}
    @impl true
    def submit(_conn, _s, _caps), do: {:ok, %Halyard.Outcome{outcome: "stored"}}
    @impl true
    def upload(_conn, _name, _ct, _path, _size), do: {:ok, "x"}
  end

  defp body(parts) do
    IO.iodata_to_binary([
      for {field, file, data} <- parts do
        fname = if file, do: ~s(; filename="#{file}"), else: ""

        [
          "--B\r\nContent-Disposition: form-data; name=\"",
          field,
          "\"",
          fname,
          "\r\n\r\n",
          data,
          "\r\n"
        ]
      end,
      "--B--\r\n"
    ])
  end

  defp post(body, dir, opts \\ []) do
    conn(:post, "/upload", body)
    |> put_req_header("content-type", "multipart/form-data; boundary=B")
    |> put_req_header("halyard-upload", "1")
    |> put_req_header("authorization", "Bearer ann")
    |> assign(:test, self())
    |> Halyard.Plug.call(Halyard.Plug.init([provider: P, upload_dir: dir] ++ opts))
  end

  @tag :tmp_dir
  test "the file part streams to a temporary file that is removed", %{tmp_dir: dir} do
    assert post(body([{"file", "a.txt", "hello"}]), dir).status == 200
    assert_received {:upload_called, "a.txt", "hello"}
    assert File.ls!(dir) == []
  end

  test "a provider with upload/5 needs authorize_upload/1" do
    assert_raise ArgumentError, ~r/authorize_upload/, fn ->
      Halyard.Plug.init(provider: NoAuth)
    end
  end

  @tag :tmp_dir
  test "an upload whose body a parser already read gets 500", %{tmp_dir: dir} do
    up = %Plug.Upload{path: Path.join(dir, "x"), filename: "a.txt", content_type: "text/plain"}
    File.write!(up.path, "x")
    conn = conn(:post, "/upload", %{"file" => up})
    conn = %{conn | req_headers: [], body_params: %{"file" => up}}

    {conn, log} =
      ExUnit.CaptureLog.with_log(fn ->
        conn
        |> put_req_header("content-type", "multipart/form-data; boundary=B")
        |> put_req_header("halyard-upload", "1")
        |> assign(:test, self())
        |> Halyard.Plug.call(Halyard.Plug.init(provider: P))
      end)

    assert conn.status == 500
    assert log =~ "already parsed"
    refute_received {:upload_called, _, _}
  end

  @tag :tmp_dir
  test "one file part only", %{tmp_dir: dir} do
    for parts <- [
          [{"file", "a.txt", "x"}, {"note", nil, "y"}],
          [{"file", "a.txt", "x"}, {"file", "b.txt", "y"}],
          [{"note", nil, "y"}, {"file", "a.txt", "x"}],
          [{"file", nil, "x"}],
          []
        ] do
      assert post(body(parts), dir).status == 400, inspect(parts)
    end

    refute_received {:upload_called, _, _}
    assert File.ls!(dir) == []
  end

  @tag :tmp_dir
  test "about the max size as thousands of tiny parts stays cheap", %{tmp_dir: dir} do
    max = 1_048_576
    tiny = List.duplicate({"n", nil, "y"}, 20_000)

    for parts <- [
          [{"file", "a.txt", "x"} | tiny],
          tiny ++ [{"file", "a.txt", "x"}],
          List.duplicate({"file", "f", "y"}, 14_000)
        ] do
      b = body(parts)
      assert byte_size(b) in div(max, 2)..max
      :erlang.garbage_collect()
      mem = :erlang.memory(:total)
      {us, conn} = :timer.tc(fn -> post(b, dir, max_upload: max) end)
      grown = :erlang.memory(:total) - mem
      assert conn.status == 400
      assert us < 200_000, "took #{us} µs"
      assert grown < 4 * max, "memory grew by #{grown} bytes"
      assert File.ls!(dir) == []
    end

    refute_received {:upload_called, _, _}
  end

  test "upload tokens need an owner" do
    {:ok, t} = UploadTokens.start_link()
    assert UploadTokens.store(t, "", 1) == {:error, :forbidden}
    assert UploadTokens.store(t, nil, 1) == {:error, :forbidden}
    assert UploadTokens.room(t, "") == {:error, :forbidden}
    assert UploadTokens.put(t, nil, 1) == nil
    {:ok, id} = UploadTokens.store(t, "ann", 1)
    assert UploadTokens.take(t, "", id) == :error
    assert UploadTokens.take(t, nil, id) == :error
    assert UploadTokens.take(t, "ann", id) == {:ok, 1}
  end
end
