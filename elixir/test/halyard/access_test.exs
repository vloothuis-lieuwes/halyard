defmodule Halyard.AccessTest do
  @moduledoc """
  Router tests with a reference provider that checks access for real: Ann
  may close A and B and may upload; Bob may close only A and may not
  upload. Submits resolve the action with `Halyard.Server.check/2`,
  authorize each subject and claim upload ids.
  """
  use ExUnit.Case, async: true

  import Plug.Test
  import Plug.Conn

  alias Halyard.{Action, Block, Class, Input, Outcome, Page, Problem, Scope, Server, Submit}
  alias Halyard.UploadTokens

  defmodule Ref do
    @behaviour Halyard.Provider

    @impl true
    def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.1", title: "T"}}

    @impl true
    def page(_conn, path, _caps), do: {:ok, %{Halyard.AccessTest.page() | path: path}}

    @impl true
    def submit(conn, %Submit{} = s, caps) do
      {:ok, p} = page(conn, s.path, caps)
      user = Halyard.Plug.authorization(conn)

      with {:ok, a} <- Server.check(p, s),
           {:ok, stored} <- act(conn, user, a.id, s) do
        send(conn.assigns.test, {:stored, stored})
        {:ok, %Outcome{outcome: "stored"}}
      else
        {:error, %Problem{} = prob} -> {:ok, %Outcome{outcome: "refused", refused: [prob]}}
      end
    end

    defp act(_conn, user, "close", %Submit{subjects: ids, subject: one}) do
      ids = if ids == [], do: [one], else: ids

      # Authorize every subject before storing any (spec 6.8).
      case Enum.find(ids, &(not may_close?(user, &1))) do
        nil ->
          {:ok, ids}

        id ->
          {:error, %Problem{code: "forbidden", subject: id, detail: "You may not close this."}}
      end
    end

    defp act(conn, user, "attach", s) do
      with {:ok, v} <- UploadTokens.claim(conn.assigns.tokens, user, s, "f"),
           do: {:ok, [s.subject <> "<-" <> v]}
    end

    # The relation re-check: the same problem for a missing, hidden and
    # forbidden target (spec 6.5.2, 15).
    defp act(_conn, user, "link", %Submit{values: values} = s) do
      id = values["p"]

      if may_link?(user, id),
        do: {:ok, [s.subject <> "->" <> id]},
        else:
          {:error,
           %Problem{code: "invalid", path: "/values/p", detail: "Pick a project from the list."}}
    end

    defp may_close?(user, id), do: user == "Bearer ann" or id == "A"

    # Bob cannot see P2 and may see but not link P4; P9 does not exist.
    defp may_link?(_user, "P1"), do: true
    defp may_link?("Bearer ann", id), do: id in ["P2", "P4"]
    defp may_link?(_user, _id), do: false

    @impl true
    def authorize_upload(conn) do
      case Halyard.Plug.authorization(conn) do
        "Bearer ann" = u -> UploadTokens.room(conn.assigns.tokens, u)
        _ -> {:error, :forbidden}
      end
    end

    @impl true
    def upload(conn, name, _ct, path, _size) do
      send(conn.assigns.test, {:upload_called, name})

      UploadTokens.store(
        conn.assigns.tokens,
        Halyard.Plug.authorization(conn),
        name <> ":" <> File.read!(path)
      )
    end
  end

  def page do
    block = %Scope{level: "block"}

    %Page{
      halyard: "2.1",
      path: "/x",
      title: "X",
      position: "1",
      blocks: [
        %Block{id: "A", type: "halyard.entry@1", class: "c"},
        %Block{id: "B", type: "halyard.entry@1", class: "c"}
      ],
      classes: %{"c" => %Class{actions: ["close", "attach", "link"]}},
      actions: [
        %Action{id: "close", label: "Close", scope: block, kind: "submit", many: true},
        %Action{
          id: "link",
          label: "Project",
          scope: block,
          kind: "submit",
          form: [%Input{name: "p", label: "Project", type: "relation", source: "/projects"}]
        },
        %Action{
          id: "attach",
          label: "Attach",
          scope: block,
          kind: "submit",
          form: [%Input{name: "f", label: "File", type: "file"}]
        }
      ]
    }
  end

  setup do
    {:ok, tokens} = UploadTokens.start_link(per_owner: 2)
    %{tokens: tokens}
  end

  defp run(conn, tokens, opts \\ []) do
    conn
    |> assign(:test, self())
    |> assign(:tokens, tokens)
    |> Halyard.Plug.call(Halyard.Plug.init([provider: Ref] ++ opts))
  end

  defp submit(tokens, user, body) do
    conn =
      conn(:post, "/submit?caps=many@1,upload@1", body)
      |> put_req_header("content-type", "application/json")
      |> put_req_header("authorization", user)
      |> run(tokens)

    {conn.status, JSON.decode!(conn.resp_body)}
  end

  @boundary "xyzboundary"

  defp upload_conn(user, name, body) do
    payload =
      "--#{@boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"#{name}\"\r\n" <>
        "Content-Type: text/plain\r\n\r\n#{body}\r\n--#{@boundary}--\r\n"

    conn(:post, "/upload", payload)
    |> put_req_header("content-type", "multipart/form-data; boundary=#{@boundary}")
    |> put_req_header("authorization", user)
    |> put_req_header("halyard-upload", "1")
  end

  test "a bulk submit with one forbidden subject is refused and stores nothing", %{tokens: t} do
    assert {200, out} =
             submit(t, "Bearer bob", ~s({"path":"/x","action":"close","subjects":["A","B"]}))

    assert %{
             "outcome" => "refused",
             "refused" => [%{"code" => "forbidden", "subject" => "B"}]
           } = out

    refute_received {:stored, _}

    assert {200, %{"refused" => [%{"code" => "unknown_action", "subject" => "Z"}]}} =
             submit(t, "Bearer bob", ~s({"path":"/x","action":"close","subjects":["A","Z"]}))

    assert {200, %{"outcome" => "stored"}} =
             submit(t, "Bearer ann", ~s({"path":"/x","action":"close","subjects":["A","B"]}))

    assert_received {:stored, ["A", "B"]}
  end

  test "a relation value is checked again, with one problem for missing, hidden and forbidden",
       %{tokens: t} do
    bodies =
      for id <- ["P2", "P4", "P9"] do
        body = ~s({"path":"/x","action":"link","subject":"A","values":{"p":"#{id}"}})
        assert {200, out} = submit(t, "Bearer bob", body)
        out
      end

    assert [%{"refused" => [%{"code" => "invalid", "path" => "/values/p"}]} = first | _] = bodies
    assert Enum.all?(bodies, &(&1 == first))
    refute_received {:stored, _}

    body = ~s({"path":"/x","action":"link","subject":"A","values":{"p":"P1"}})
    assert {200, %{"outcome" => "stored"}} = submit(t, "Bearer bob", body)
    assert_received {:stored, ["A->P1"]}
  end

  test "an upload the provider refuses gets 403 before the body is read", %{tokens: t} do
    conn = upload_conn("Bearer bob", "a.txt", "x") |> run(t)
    assert conn.status == 403
    assert %{"code" => "forbidden"} = JSON.decode!(conn.resp_body)
    assert %Plug.Conn.Unfetched{} = conn.body_params
    refute_received {:upload_called, _}
  end

  test "a Content-Length over the limit gets 413 before authorization", %{tokens: t} do
    conn =
      upload_conn("Bearer bob", "a.txt", "x")
      |> put_req_header("content-length", "1099511627776")
      |> run(t, max_upload: 10)

    assert conn.status == 413
    assert %Plug.Conn.Unfetched{} = conn.body_params
  end

  test "a repeated Halyard-Upload header is refused", %{tokens: t} do
    conn = upload_conn("Bearer ann", "a.txt", "x")
    conn = %{conn | req_headers: conn.req_headers ++ [{"halyard-upload", "1"}]}
    assert run(conn, t).status == 400
  end

  test "too many pending uploads get 429", %{tokens: t} do
    assert run(upload_conn("Bearer ann", "a.txt", "x"), t).status == 200
    assert run(upload_conn("Bearer ann", "b.txt", "x"), t).status == 200
    conn = run(upload_conn("Bearer ann", "c.txt", "x"), t)
    assert conn.status == 429
    assert %{"code" => "unavailable"} = JSON.decode!(conn.resp_body)
    refute_received {:upload_called, "c.txt"}
  end

  test "a foreign, unknown, reused or expired upload id is invalid at /values/f" do
    now = :counters.new(1, [])
    {:ok, t} = UploadTokens.start_link(clock: fn -> :counters.get(now, 1) end)

    up = fn ->
      conn = run(upload_conn("Bearer ann", "a.txt", "hi"), t)
      assert conn.status == 200
      JSON.decode!(conn.resp_body)["id"]
    end

    attach = fn user, id ->
      body = JSON.encode!(%{path: "/x", action: "attach", subject: "A", values: %{f: id}})
      {200, out} = submit(t, user, body)
      out
    end

    invalid = %{
      "outcome" => "refused",
      "refused" => [%{"code" => "invalid", "path" => "/values/f"}]
    }

    id = up.()
    assert ^invalid = attach.("Bearer bob", id) |> strip()
    assert ^invalid = attach.("Bearer ann", UploadTokens.new_id()) |> strip()
    assert ^invalid = attach.("Bearer ann", 7) |> strip()
    assert %{"outcome" => "stored"} = attach.("Bearer ann", id)
    assert_received {:stored, ["A<-a.txt:hi"]}
    assert ^invalid = attach.("Bearer ann", id) |> strip()

    id = up.()
    :counters.add(now, 1, UploadTokens.ttl_ms())
    assert ^invalid = attach.("Bearer ann", id) |> strip()
    refute_received {:stored, _}
  end

  defp strip(out) do
    %{
      "outcome" => out["outcome"],
      "refused" => Enum.map(out["refused"] || [], &Map.take(&1, ["code", "path"]))
    }
  end

  test "hostile JSON types in subjects are refused", %{tokens: t} do
    for subjects <- [~s("A"), ~s([1]), ~s({"0":"A"})] do
      body = ~s({"path":"/x","action":"close","subjects":#{subjects}})
      assert {400, %{"code" => "invalid"}} = submit(t, "Bearer ann", body)
    end

    for subjects <- [~s(["A","A"]), ~s([""]), ~s([null])] do
      body = ~s({"path":"/x","action":"close","subjects":#{subjects}})
      assert {200, %{"refused" => [%{"code" => "invalid"}]}} = submit(t, "Bearer ann", body)
    end
  end

  test "hintText round-trips on an input" do
    input = %Input{name: "c", label: "C", type: "text", pattern: "[A-Z]+", hint_text: "Capitals."}
    wire = Input.to_map(input)
    assert wire["hintText"] == "Capitals."
    assert {:ok, %Input{hint_text: "Capitals."}} = Halyard.decode(Input, wire)
  end

  test "hostile JSON types in source and format do not decode" do
    base = %{"name" => "p", "label" => "P"}

    for bad <- [
          %{"type" => "relation", "source" => 5},
          %{"type" => "relation", "source" => ["/x"]},
          %{"type" => "longtext", "format" => true},
          %{"type" => "longtext", "format" => %{"kind" => "markdown"}}
        ] do
      assert {:error, %Halyard.DecodeError{}} = Halyard.decode(Input, Map.merge(base, bad))
    end
  end

  test "line separators in relation text are percent-encoded" do
    for {cp, enc} <- [{0x2028, "%E2%80%A8"}, {0x2029, "%E2%80%A9"}, {0x85, "%C2%85"}] do
      assert Halyard.Upload.relation_path("/p", "a" <> <<cp::utf8>> <> "b") == "/p?q=a#{enc}b"
    end
  end

  test "check of 500 subjects stays well under 50 ms" do
    block = %Scope{level: "block"}
    ids = for i <- 1..Halyard.Bulk.max_subjects(), do: "B#{i}"

    p = %Page{
      halyard: "2.1",
      path: "/x",
      title: "X",
      position: "1",
      blocks: Enum.map(ids, &%Block{id: &1, type: "halyard.entry@1", class: "c"}),
      classes: %{"c" => %Class{actions: ["close"]}},
      actions: [%Action{id: "close", label: "Close", scope: block, kind: "submit", many: true}]
    }

    s = %Submit{action: "close", subjects: ids}
    {us, {:ok, _}} = :timer.tc(fn -> Server.check(p, s) end)
    assert us < 50_000, "check took #{us} µs"
  end
end
