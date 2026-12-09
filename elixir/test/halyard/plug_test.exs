defmodule Halyard.PlugTest do
  use ExUnit.Case, async: true

  import Plug.Test
  import Plug.Conn
  import ExUnit.CaptureLog

  alias Halyard.{Block, Caps, Catalog, Frame, Outcome, Page, Problem, Shell, SSE}

  defmodule Provider do
    @behaviour Halyard.Provider

    @impl true
    def shell(_conn), do: {:ok, %Shell{halyard: "2.0", title: "T"}}

    # Tells the test after the data is read, so a test that changes the
    # agent after {:page, ...} never races the read.
    @impl true
    def page(conn, path, caps) do
      result = read(conn, path)
      if test = conn.assigns[:test], do: send(test, {:page, path, caps})
      result
    end

    defp read(conn, path) do
      case path do
        "/missing" -> {:error, :not_found}
        "/secret" -> {:error, :forbidden}
        "/boom" -> {:error, :db_down}
        "/raise" -> raise "secret detail"
        "/bad" -> {:ok, page("1", "x.nope@1")}
        "/badprops" -> {:ok, bad_props()}
        "/reload" -> {:error, :reload}
        "/nav" -> {:ok, nav_page()}
        "/facts" -> {:ok, facts_page(4)}
        "/many-facts" -> {:ok, facts_page(5)}
        live when live in ["/live", "/race"] -> Agent.get(conn.assigns.agent, & &1)
        _ -> {:ok, page("1", "halyard.entry@1")}
      end
    end

    def page(position, type) do
      %Page{
        halyard: "2.0",
        path: "/p",
        title: "P",
        position: position,
        blocks: [%Block{id: "a", type: type}]
      }
    end

    # The outcome dismisses back to /p; focus carries the screens the server read.
    defp nav_outcome(s) do
      screens = s |> Halyard.Nav.screens() |> Enum.map_join(",", & &1["path"])
      %Outcome{outcome: "stored", dismiss: true, until: "/p", focus: screens}
    end

    @impl true
    def submit(_conn, s, _caps) do
      case s.action do
        "store" -> {:ok, %Outcome{outcome: "stored"}}
        "refuse" -> {:ok, %Outcome{outcome: "refused", refused: [%Problem{code: "conflict"}]}}
        "framed" -> {:ok, %Outcome{outcome: "stored", frame: %Frame{position: "9", reload: true}}}
        "nav" -> {:ok, nav_outcome(s)}
        "raise" -> raise "secret detail"
      end
    end

    def facts_page(n) do
      facts = for i <- 1..n, do: %Halyard.Fact{label: "F#{i}", value: "v", tone: "waiting"}
      %{page("1", "halyard.entry@1") | halyard: "2.1", facts: facts}
    end

    def bad_props do
      p = page("1", "halyard.entry@1")
      %{p | blocks: [%Block{id: "a", type: "halyard.entry@1", props: %{"nope" => 1}}]}
    end

    def nav_page do
      scope = %Halyard.Scope{level: "page"}

      %{
        page("1", "halyard.entry@1")
        | actions: [
            %Halyard.Action{id: "done", kind: "dismiss", label: "Done", scope: scope},
            %Halyard.Action{
              id: "back",
              kind: "dismiss",
              label: "Back",
              scope: scope,
              until: "/p"
            },
            %Halyard.Action{
              id: "new",
              kind: "open",
              label: "New",
              scope: scope,
              to: "/n",
              intent: "task"
            },
            %Halyard.Action{id: "save", kind: "submit", label: "Save", scope: scope},
            %Halyard.Action{id: "notify", kind: "x.permission@1", label: "Notify", scope: scope}
          ]
      }
    end

    def label(%Page{blocks: [b]} = p, l), do: %{p | blocks: [%{b | label: l}]}

    @impl true
    def topics(_conn, "/other"), do: {:ok, ["other"]}
    def topics(_conn, "/static"), do: {:error, :static}

    def topics(conn, "/race") do
      Agent.update(conn.assigns.agent, fn _ -> {:ok, label(page("2", "halyard.entry@1"), "B")} end)

      {:ok, []}
    end

    def topics(_conn, _path), do: {:ok, []}
  end

  @bad_caps ~s({"code":"invalid","detail":"Malformed caps."}\n)
  @bad_submit ~s({"code":"invalid","detail":"Malformed submit."}\n)
  @failed ~s({"code":"unavailable","detail":"The server failed."}\n)

  defp opts(extra \\ []), do: Halyard.Plug.init([provider: Provider] ++ extra)

  defp get(path, o \\ opts()),
    do: conn(:get, path) |> assign(:test, self()) |> Halyard.Plug.call(o)

  defp post(path, body, o \\ opts()) do
    conn(:post, path, body)
    |> put_req_header("content-type", "application/json")
    |> Halyard.Plug.call(o)
  end

  defp assert_json(conn, status) do
    assert conn.status == status
    assert get_resp_header(conn, "cache-control") == ["no-store"]
    assert get_resp_header(conn, "content-type") == ["application/json; charset=utf-8"]
    conn.resp_body
  end

  test "init needs a provider" do
    assert_raise ArgumentError, fn -> Halyard.Plug.init([]) end
    assert_raise ArgumentError, fn -> Halyard.Plug.init(provider: NoSuchModule) end
  end

  test "shell, catalog and manifests" do
    assert get("/shell") |> assert_json(200) == ~s({"halyard":"2.0","title":"T"}\n)
    assert get("/catalog") |> assert_json(200) == Catalog.catalog_json(Catalog.baseline())
    assert get("/manifests") |> assert_json(200) == Catalog.manifests_json(Catalog.baseline())
  end

  test "page passes path and caps" do
    body = get("/page?path=%2Fx&caps=x.card@1,x.glow@2") |> assert_json(200)
    assert String.ends_with?(body, "}\n")
    assert {:ok, %Page{position: "1"}} = Halyard.decode(Page, body)
    assert_receive {:page, "/x", caps}
    assert Caps.names(caps) == ["x.card@1", "x.glow@2"]
  end

  test "bad caps answer 400 without the value" do
    for q <- [
          "caps=x.Card@1",
          "caps=x.a@1&caps=x.b@1",
          "caps=x." <> String.duplicate("a", 4093) <> "@1",
          "caps=" <> String.duplicate("a", 65),
          "caps=a%0A"
        ] do
      assert get("/page?path=/x&" <> q) |> assert_json(400) == @bad_caps
      assert get("/stream?path=/x&" <> q) |> assert_json(400) == @bad_caps

      assert post("/submit?" <> q, ~s({"path":"/x","action":"store"})) |> assert_json(400) ==
               @bad_caps
    end

    refute_received {:page, _, _}
  end

  @caps_unknown %{"code" => "caps-unknown", "detail" => "Unknown caps token."}

  test "an unknown caps token answers 409 before the provider acts" do
    token = Caps.hash(["x.card@1"])

    assert get("/page?path=/x&caps=" <> token) |> assert_json(409) |> JSON.decode!() ==
             @caps_unknown

    assert post("/submit?caps=" <> token, ~s({"path":"/x","action":"store"})) |> assert_json(409)
    refute_received {:page, _, _}
    refute_received {:submit, _, _}
  end

  defp post_caps(o, body), do: post("/caps", body, o) |> assert_json(200) |> JSON.decode!()

  test "POST caps without a store answers a pinned subset profile" do
    o = opts(caps_store: nil, caps_profiles: [["x.card@1"]])
    card = Caps.hash(["x.card@1"])
    assert post_caps(o, ~s({"caps": ["x.glow@2", "x.card@1", "nav@1"]})) == %{"caps" => card}
    assert post_caps(o, ~s({"caps": ["x.glow@2"]})) == %{"caps" => Caps.hash([])}
    assert get("/page?path=/x&caps=" <> card, o) |> assert_json(200)
    assert get("/page?path=/x&caps=" <> Caps.hash([]), o) |> assert_json(200)

    for bad <- [~s({"caps": ["Card"]}), ~s({"caps": "x.a@1"}), ~s([]), "{", ~s({"caps": [1]})] do
      assert post("/caps", bad, o) |> assert_json(400) == @bad_caps
    end

    many = Enum.map_join(0..1024, ",", &~s("x.t#{&1}@1"))
    assert post("/caps", ~s({"caps": [#{many}]}), o) |> assert_json(400)
    assert post("/caps", String.duplicate(" ", 65_537), o) |> assert_json(400)
  end

  test "POST caps with an open store stores the list under its own hash" do
    name = :"caps_store_#{System.unique_integer([:positive])}"
    start_supervised!({Caps.Store, name: name})
    o = opts(caps_store: name)
    token = Caps.hash(["nav@1", "x.card@1"])
    assert get("/page?path=/x&caps=" <> token, o) |> assert_json(409)
    assert post_caps(o, ~s({"caps": ["x.card@1", "nav@1", "x.card@1"]})) == %{"caps" => token}
    get("/page?path=/x&caps=" <> token, o) |> assert_json(200)
    assert_received {:page, "/x", caps}
    # x.card@1 is in no manifest of the catalog, so the store does not keep it.
    assert Caps.names(caps) == ["nav@1"]
  end

  test "by default the plug stores lists in the open default store" do
    o = opts(caps_profiles: [["x.card@1"]])
    card = Caps.hash(["x.card@1"])
    assert post_caps(o, ~s({"caps": ["x.card@1"]})) == %{"caps" => card}
    names = ["x.card@1", "x.glow@#{System.unique_integer([:positive])}"]
    token = Caps.hash(names)
    assert get("/page?path=/x&caps=" <> token, o) |> assert_json(409)
    assert post_caps(o, JSON.encode!(%{"caps" => names})) == %{"caps" => token}
    get("/page?path=/x&caps=" <> token, o) |> assert_json(200)
  end

  test "a path over 2048 bytes answers 400 without the value" do
    long = "/b?q=" <> String.duplicate("x", 2044)
    ok = "/b?q=" <> String.duplicate("x", 2043)

    wide = "/b?q=" <> String.duplicate("é", 1022)

    for ep <- ["/page", "/stream"], path <- [long, wide] do
      body = get(ep <> "?path=" <> URI.encode_www_form(path)) |> assert_json(400)
      assert body == ~s({"code":"invalid","detail":"Path too long."}\n)
    end

    submit = JSON.encode!(%{"path" => long, "action" => "store"})
    assert post("/submit", submit) |> assert_json(400) == @bad_submit

    refute_received {:page, _, _}
    get("/page?path=" <> URI.encode_www_form(ok)) |> assert_json(200)
    assert_receive {:page, ^ok, _}
  end

  test "provider errors" do
    assert get("/page?path=/missing") |> assert_json(404) ==
             ~s({"code":"not_found","detail":"No such page."}\n)

    assert get("/page?path=/secret") |> assert_json(403) ==
             ~s({"code":"forbidden","detail":"You do not have access to this page."}\n)

    log =
      capture_log(fn ->
        assert get("/page?path=/boom") |> assert_json(500) == @failed
        assert get("/page?path=/raise") |> assert_json(500) == @failed
      end)

    assert log =~ "db_down"
    assert log =~ "secret detail"
  end

  test "a page over the facts budget answers a generic 500 and logs why" do
    assert get("/page?path=/facts") |> assert_json(200) =~
             ~s("facts":[{"label":"F1","value":"v","tone":"waiting"})

    log =
      capture_log(fn ->
        assert get("/page?path=/many-facts") |> assert_json(500) == @failed
      end)

    assert log =~ "page facts over budget: 5 facts, at most 4"
  end

  test "validate answers a generic 500 and logs the problems" do
    assert get("/page?path=/badprops") |> assert_json(200) =~ "nope"

    log =
      capture_log(fn ->
        assert get("/page?path=/badprops", opts(validate: true)) |> assert_json(500) == @failed
      end)

    assert log =~ ~s(block a: prop "nope" is not declared by halyard.entry@1)
  end

  test "a type outside the catalog takes the last resort; validate fails it" do
    log =
      capture_log(fn ->
        body = get("/page?path=/bad") |> assert_json(200)
        assert body =~ ~s("type":"halyard.entry@1")
        refute body =~ "x.nope@1"
      end)

    assert log =~ ~s(fallback id="a" from="x.nope@1" to="" reason=no_route)

    capture_log(fn ->
      assert get("/page?path=/bad", opts(validate: true)) |> assert_json(500) == @failed
    end)
  end

  test "submit" do
    hub = start_hub()
    o = opts(hub: hub)
    Halyard.Hub.subscribe(hub)

    body =
      post("/submit", ~s({"path":"/x","position":"1","action":"store"}), o) |> assert_json(200)

    assert %{
             "outcome" => "stored",
             "frame" => %{"position" => "1", "page" => %{"position" => "1"}}
           } = JSON.decode!(body)

    assert_received {Halyard.Hub, ^hub}

    body = post("/submit", ~s({"path":"/x","action":"refuse"}), o) |> assert_json(200)

    assert %{"outcome" => "refused", "refused" => [%{"code" => "conflict"}]} =
             out = JSON.decode!(body)

    refute Map.has_key?(out, "frame")

    refute_received {Halyard.Hub, ^hub}

    body = post("/submit", ~s({"path":"/x","action":"framed"}), o) |> assert_json(200)
    assert %{"frame" => %{"position" => "9", "reload" => true}} = JSON.decode!(body)

    body = post("/submit", ~s({"path":"/boom","action":"store"}), o) |> assert_json(200)
    assert %{"frame" => %{"reload" => true}} = JSON.decode!(body)

    capture_log(fn ->
      assert post("/submit", ~s({"path":"/x","action":"raise"}), o) |> assert_json(500) == @failed
    end)
  end

  test "navigation falls back without nav@1" do
    p = get("/page?path=/nav") |> assert_json(200) |> JSON.decode!()

    page = %{"level" => "page"}

    assert p["actions"] == [
             %{
               "id" => "back",
               "kind" => "open",
               "label" => "Back",
               "scope" => page,
               "to" => "/p"
             },
             %{"id" => "new", "kind" => "open", "label" => "New", "scope" => page, "to" => "/n"},
             %{
               "id" => "save",
               "kind" => "submit",
               "submit" => true,
               "label" => "Save",
               "scope" => page
             }
           ]

    out = post("/submit", ~s({"path":"/x","action":"nav"})) |> assert_json(200) |> JSON.decode!()
    assert out["to"] == "/p"
    refute Map.has_key?(out, "dismiss") or Map.has_key?(out, "until")
  end

  test "navigation with nav@1, and a bad stack does not fail the submit" do
    p = get("/page?path=/nav&caps=nav@1") |> assert_json(200) |> JSON.decode!()
    assert Enum.map(p["actions"], & &1["id"]) == ["done", "back", "new", "save"]
    assert Enum.at(p["actions"], 2)["intent"] == "task"

    p = get("/page?path=/nav&caps=nav@1,x.permission@1") |> assert_json(200) |> JSON.decode!()
    assert Enum.map(p["actions"], & &1["id"]) == ["done", "back", "new", "save", "notify"]

    body = ~s({"path":"/x","action":"nav","stack":[{"path":"/p"},{"path":"/x","intent":"task"}]})
    out = post("/submit?caps=nav@1", body) |> assert_json(200) |> JSON.decode!()
    assert %{"dismiss" => true, "until" => "/p", "focus" => "/p,/x"} = out
    refute Map.has_key?(out, "to")

    out =
      post("/submit?caps=nav@1", ~s({"path":"/x","action":"nav","stack":"x"}))
      |> assert_json(200)
      |> JSON.decode!()

    refute Map.has_key?(out, "focus")
  end

  test "bad submits answer 400" do
    for body <- [
          "{",
          "[]",
          ~s({"path":"/x"}),
          ~s({"action":"a"}),
          ~s({"path":1,"action":"a"}),
          ~s({"path":"/x","action":"a"} x)
        ] do
      assert post("/submit", body) |> assert_json(400) == @bad_submit
    end

    big =
      ~s({"path":"/x","action":"store","values":{"a":") <> String.duplicate("x", 200) <> ~s("}})

    assert post("/submit", big, opts(max_body: 100)) |> assert_json(400) == @bad_submit
    assert post("/submit", big, opts(max_body: 1000)) |> assert_json(200)
  end

  # A refused submit must answer with the conn that read the body. Otherwise
  # Bandit reads the next request on the connection as the rest of the body.
  test "a kept-alive connection serves the next request after a bad submit" do
    pid =
      start_supervised!(
        {Bandit, plug: {Halyard.Plug, provider: Provider}, port: 0, ip: :loopback}
      )

    {:ok, {_, port}} = ThousandIsland.listener_info(pid)
    {:ok, s} = :gen_tcp.connect(~c"127.0.0.1", port, [:binary, active: false])

    for body <- [
          ~s({"path":"/x","values":{"a":") <> String.duplicate("x", 300_000) <> ~s("}}),
          ~s({"path":"/x","action":"raise","values":{"a":") <>
            String.duplicate("x", 300_000) <> ~s("}})
        ] do
      :ok =
        :gen_tcp.send(s, [
          "POST /submit HTTP/1.1\r\nhost: x\r\ncontent-type: application/json\r\n",
          "content-length: #{byte_size(body)}\r\n\r\n",
          body
        ])

      capture_log(fn ->
        assert recv_until(s, "\"code\":") =~ ~r/^HTTP\/1.1 (400|500)/
      end)

      :ok = :gen_tcp.send(s, "GET /shell HTTP/1.1\r\nhost: x\r\n\r\n")
      assert recv_until(s, "\"title\":\"T\"") =~ ~r/^HTTP\/1.1 200/
    end
  end

  defp recv_until(s, want, got \\ "") do
    if String.contains?(got, want) do
      got
    else
      case :gen_tcp.recv(s, 0, 2000) do
        {:ok, data} -> recv_until(s, want, got <> data)
        {:error, reason} -> flunk("no answer: #{inspect(reason)} after #{inspect(got)}")
      end
    end
  end

  test "submit needs application/json" do
    body = ~s({"path":"/x","action":"store"})
    bad = ~s({"code":"invalid","detail":"Submit needs application/json."}\n)

    assert conn(:post, "/submit", body) |> Halyard.Plug.call(opts()) |> assert_json(415) == bad

    for ct <- ["text/plain", "application/x-www-form-urlencoded", "application/jsonx"] do
      conn = conn(:post, "/submit", body) |> put_req_header("content-type", ct)
      assert Halyard.Plug.call(conn, opts()) |> assert_json(415) == bad
    end

    conn =
      conn(:post, "/submit", body)
      |> put_req_header("content-type", "application/json; charset=utf-8")

    assert Halyard.Plug.call(conn, opts()).status == 200
  end

  test "submit uses body params a parser has read" do
    conn =
      conn(:post, "/submit", %{"path" => "/x", "action" => "store"})
      |> put_req_header("content-type", "application/json")
      |> Halyard.Plug.call(opts())

    assert conn.status == 200
  end

  test "frame checks fail a submit with validate" do
    log =
      capture_log(fn ->
        assert post("/submit", ~s({"path":"/badprops","action":"store"}), opts(validate: true))
               |> assert_json(500) == @failed
      end)

    assert log =~ ~s(prop "nope" is not declared)
  end

  test "unknown routes and methods" do
    conn = get("/nope")
    assert conn.status == 404
    assert get_resp_header(conn, "cache-control") == ["no-store"]

    conn = conn(:post, "/page") |> Halyard.Plug.call(opts())
    assert conn.status == 405
    assert get_resp_header(conn, "allow") == ["GET, HEAD"]

    assert (conn(:get, "/submit") |> Halyard.Plug.call(opts())).status == 405
  end

  test "authorization" do
    assert Halyard.Plug.authorization(
             conn(:get, "/")
             |> put_req_header("authorization", "Bearer t")
           ) == "Bearer t"

    assert Halyard.Plug.authorization(conn(:get, "/")) == ""
  end

  test "stream errors before the stream starts" do
    assert get("/stream?path=/missing") |> assert_json(404)

    capture_log(fn ->
      assert get("/stream?path=/bad", opts(validate: true)) |> assert_json(500) == @failed
    end)
  end

  test "stream sends the page, heartbeats, a diff and gone, then unsubscribes" do
    hub = start_hub()
    {:ok, agent} = Agent.start_link(fn -> {:ok, Provider.page("1", "halyard.entry@1")} end)
    task = start_stream("/stream?path=/live&position=0", agent, opts(hub: hub, heartbeat: 10))
    assert_receive {:page, "/live", _}
    wait_subscribed(hub)
    assert_receive {:page, "/live", _}
    Process.sleep(50)

    Agent.update(agent, fn _ ->
      {:ok, %{Provider.page("2", "halyard.entry@1") | title: "P"} |> label("A")}
    end)

    Halyard.Hub.notify(hub)
    assert_receive {:page, "/live", _}

    Agent.update(agent, fn _ -> {:error, :not_found} end)
    Halyard.Hub.notify(hub)
    conn = Task.await(task)

    assert conn.status == 200
    assert get_resp_header(conn, "content-type") == ["text/event-stream"]
    assert get_resp_header(conn, "cache-control") == ["no-store"]
    assert conn.resp_body =~ ": hb\n\n"

    {:ok, [first, patch, gone], _} = SSE.feed(SSE.new(), conn.resp_body)
    assert %Frame{position: "1", page: %Page{}} = first
    assert %Frame{position: "2", base: "1", patch: %{blocks: [%Block{label: "A"}]}} = patch
    assert %Frame{position: "2", gone: %Problem{code: "not_found"}} = gone
    assert Registry.lookup(hub, :subscribers) == []
  end

  test "stream skips the first frame at the same position and reloads on an invalid page" do
    hub = start_hub()
    {:ok, agent} = Agent.start_link(fn -> {:ok, Provider.page("1", "halyard.entry@1")} end)
    task = start_stream("/stream?path=/live&position=1", agent, opts(hub: hub, validate: true))

    assert_receive {:page, "/live", _}
    assert_receive {:page, "/live", _}
    Agent.update(agent, fn _ -> {:ok, Provider.page("2", "x.nope@1")} end)

    log =
      capture_log(fn ->
        Halyard.Hub.notify(hub)
        send(self(), {:conn, Task.await(task)})
      end)

    assert log =~ "x.nope@1"

    assert_received {:conn, conn}
    {:ok, frames, _} = SSE.feed(SSE.new(), conn.resp_body)
    assert [%Frame{position: "1", reload: true}] = frames
  end

  test "stream topics" do
    hub = start_hub()
    {:ok, agent} = Agent.start_link(fn -> {:ok, Provider.page("1", "halyard.entry@1")} end)
    task = start_stream("/stream?path=/other&position=1", agent, opts(hub: hub))
    wait_subscribed(hub)
    assert [{_, ["other"]}] = Registry.lookup(hub, :subscribers)
    Process.exit(task.pid, :kill)
  end

  test "stream sends a change made before it subscribed" do
    hub = start_hub()
    {:ok, agent} = Agent.start_link(fn -> {:ok, Provider.page("1", "halyard.entry@1")} end)
    task = start_stream("/stream?path=/race&position=1", agent, opts(hub: hub))
    assert_receive {:page, "/race", _}
    assert_receive {:page, "/race", _}

    Agent.update(agent, fn _ -> {:error, :not_found} end)
    Halyard.Hub.notify(hub)
    conn = Task.await(task)

    {:ok, frames, _} = SSE.feed(SSE.new(), conn.resp_body)

    assert [
             %Frame{position: "2", base: "1", patch: %{blocks: [%Block{label: "B"}]}},
             %Frame{gone: %Problem{code: "not_found"}}
           ] = frames
  end

  test "stream sends edits only when the caps hold edit@1" do
    for {query, edits?} <- [{"", false}, {"&caps=edit@1", true}] do
      hub = start_hub()
      {:ok, agent} = Agent.start_link(fn -> {:ok, Provider.page("1", "halyard.entry@1")} end)
      task = start_stream("/stream?path=/live&position=1" <> query, agent, opts(hub: hub))
      assert_receive {:page, "/live", _}
      wait_subscribed(hub)
      assert_receive {:page, "/live", _}
      Process.sleep(50)

      Agent.update(agent, fn {:ok, p} ->
        {:ok,
         %{p | position: "2", blocks: p.blocks ++ [%Block{id: "b", type: "halyard.entry@1"}]}}
      end)

      Halyard.Hub.notify(hub)
      assert_receive {:page, "/live", _}
      Process.sleep(50)
      Agent.update(agent, fn _ -> {:error, :not_found} end)
      Halyard.Hub.notify(hub)
      conn = Task.await(task)

      {:ok, [frame, _gone], _} = SSE.feed(SSE.new(), conn.resp_body)
      assert frame.edit != nil == edits?
      assert frame.page != nil == not edits?

      assert {:ok, %Page{blocks: [_, %Block{id: "b"}]}} =
               Halyard.Frames.apply_frame(Provider.page("1", "halyard.entry@1"), frame)
    end
  end

  test "stream answers 204 for a static page" do
    hub = start_hub()

    for o <- [opts(hub: hub), opts()] do
      conn = get("/stream?path=/static&position=1", o)
      assert conn.status == 204
      assert conn.resp_body == ""
      assert get_resp_header(conn, "cache-control") == ["no-store"]
    end

    assert Registry.lookup(hub, :subscribers) == []
  end

  test "stream reloads quietly on :reload" do
    log =
      capture_log([level: :error], fn ->
        conn = get("/stream?path=/reload&position=7", opts(hub: start_hub()))
        assert conn.status == 200

        assert {:ok, [%Frame{position: "7", reload: true}], _} =
                 SSE.feed(SSE.new(), conn.resp_body)

        hub = start_hub()
        {:ok, agent} = Agent.start_link(fn -> {:ok, Provider.page("1", "halyard.entry@1")} end)
        task = start_stream("/stream?path=/live&position=1", agent, opts(hub: hub))
        assert_receive {:page, "/live", _}
        assert_receive {:page, "/live", _}
        Agent.update(agent, fn _ -> {:error, :reload} end)
        Halyard.Hub.notify(hub)
        conn = Task.await(task)

        assert {:ok, [%Frame{position: "1", reload: true}], _} =
                 SSE.feed(SSE.new(), conn.resp_body)
      end)

    # Async tests log meanwhile (capture_log sees every process), so only
    # this test's own sources count.
    refute log =~ "halyard server"
    refute log =~ "stream"
  end

  defp label(p, l), do: Provider.label(p, l)

  defp start_hub do
    hub = :"hub_#{System.unique_integer([:positive])}"
    start_supervised!({Halyard.Hub, name: hub})
    hub
  end

  defp start_stream(path, agent, o) do
    test = self()

    Task.async(fn ->
      conn(:get, path) |> assign(:agent, agent) |> assign(:test, test) |> Halyard.Plug.call(o)
    end)
  end

  defp wait_subscribed(hub, tries \\ 100) do
    cond do
      Registry.lookup(hub, :subscribers) != [] -> :ok
      tries == 0 -> flunk("no subscriber")
      true -> Process.sleep(5) && wait_subscribed(hub, tries - 1)
    end
  end
end
