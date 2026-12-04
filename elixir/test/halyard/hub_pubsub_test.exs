defmodule Halyard.HubPubSubTest do
  use ExUnit.Case, async: true

  import ExUnit.CaptureLog
  import Plug.Test
  import Plug.Conn

  alias Halyard.{Hub, Outcome, Page, Problem}

  # A Phoenix.PubSub adapter whose cluster broadcast always fails.
  defmodule DownAdapter do
    @behaviour Phoenix.PubSub.Adapter
    def node_name(_), do: node()
    def child_spec(opts), do: %{id: __MODULE__, start: {Agent, :start_link, [fn -> opts end]}}
    def broadcast(_, _, _, _), do: {:error, :down}
    def direct_broadcast(_, _, _, _, _), do: {:error, :down}
  end

  defmodule Provider do
    @behaviour Halyard.Provider

    @impl true
    def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.0"}}

    @impl true
    def page(conn, path, _caps) do
      case Agent.get(conn.assigns.agent, & &1) do
        :gone ->
          {:error, :not_found}

        position ->
          if test = conn.assigns[:test], do: send(test, {:fetched, position})
          {:ok, %Page{halyard: "2.0", path: path, position: position}}
      end
    end

    @impl true
    def submit(conn, _s, _caps) do
      Agent.update(conn.assigns.agent, &Integer.to_string(String.to_integer(&1) + 1))
      {:ok, %Outcome{outcome: "stored", topics: ["ticket"]}}
    end

    @impl true
    def topics(_conn, _path), do: {:ok, ["ticket"]}
  end

  defp start_pubsub(opts \\ []) do
    name = :"pubsub_#{System.unique_integer([:positive])}"
    start_supervised!({Phoenix.PubSub, [name: name] ++ opts})
    name
  end

  defp start_local do
    name = :"hub_#{System.unique_integer([:positive])}"
    start_supervised!({Hub, name: name})
    name
  end

  defp subscriber(hub, topics) do
    test = self()

    pid =
      spawn_link(fn ->
        :ok = Hub.subscribe(hub, topics)
        send(test, {:ready, self()})
        loop(test, hub)
      end)

    assert_receive {:ready, ^pid}
    pid
  end

  defp loop(test, hub) do
    receive do
      {Hub, ^hub} ->
        send(test, {:woken, self()})

      :stop ->
        :ok = Hub.unsubscribe(hub)
        send(test, {:stopped, self()})
    end

    loop(test, hub)
  end

  defp woken(pids) do
    receive do
      {:woken, pid} -> woken([pid | pids])
    after
      50 -> Enum.sort(pids)
    end
  end

  for kind <- [:local, :pubsub] do
    test "the hub contract: #{kind}" do
      hub =
        case unquote(kind) do
          :local -> start_local()
          :pubsub -> {Hub.PubSub, start_pubsub()}
        end

      all = subscriber(hub, [])
      a = subscriber(hub, ["a", "c"])
      b = subscriber(hub, [:b])

      assert Hub.notify(hub, ["a", "c"]) == :ok
      # At most one wake-up per subscriber and notify.
      assert woken([]) == Enum.sort([all, a])

      Hub.notify(hub, [:b])
      assert woken([]) == Enum.sort([all, b])

      Hub.notify(hub, [])
      assert woken([]) == Enum.sort([all, a, b])

      send(a, :stop)
      assert_receive {:stopped, ^a}
      Hub.notify(hub, ["a"])
      assert woken([]) == [all]
    end
  end

  test "a failed cluster broadcast still wakes local streams" do
    pubsub = start_pubsub(adapter: DownAdapter)
    hub = {Hub.PubSub, pubsub}
    pid = subscriber(hub, ["a"])
    assert Hub.notify(hub, ["a"]) == {:error, :down}
    assert_receive {:woken, ^pid}
  end

  defp submit(o, agent) do
    conn(:post, "/submit", ~s({"path":"/t","action":"store"}))
    |> put_req_header("content-type", "application/json")
    |> assign(:agent, agent)
    |> Halyard.Plug.call(o)
  end

  test "a failed notify does not fail a stored submit" do
    {:ok, agent} = Agent.start_link(fn -> "1" end)
    o = Halyard.Plug.init(provider: Provider, hub: {Hub.PubSub, :no_such_pubsub})

    log = capture_log(fn -> assert submit(o, agent).status == 200 end)
    assert log =~ "halyard notify"
    assert Agent.get(agent, & &1) == "2"
  end

  test "a notify error does not fail a stored submit" do
    pubsub = start_pubsub(adapter: DownAdapter)
    {:ok, agent} = Agent.start_link(fn -> "1" end)
    o = Halyard.Plug.init(provider: Provider, hub: {Hub.PubSub, pubsub})

    log = capture_log(fn -> assert submit(o, agent).status == 200 end)
    assert log =~ "halyard notify: {:error, :down}"
  end

  test "a failed subscribe ends the stream with a generic error" do
    {:ok, agent} = Agent.start_link(fn -> "1" end)
    o = Halyard.Plug.init(provider: Provider, hub: {Hub.PubSub, :no_such_pubsub})

    log =
      capture_log(fn ->
        conn = conn(:get, "/stream?path=/t&position=1") |> assign(:agent, agent)
        conn = Halyard.Plug.call(conn, o)
        assert conn.status == 500
        refute conn.resp_body =~ "no_such_pubsub"
      end)

    assert log =~ "halyard server: {:error, {:subscribe,"
    assert log =~ "halyard unsubscribe:"
  end

  test "the dispatcher drops messages of another shape" do
    pubsub = start_pubsub()
    pid = subscriber({Hub.PubSub, pubsub}, ["a"])

    for msg <- [:junk, {:halyard_notify, pubsub, "a"}, {:halyard_notify, pubsub}, {:other, 1}] do
      Phoenix.PubSub.broadcast(pubsub, "halyard:hub", msg, Hub.PubSub.Dispatcher)
    end

    # A malformed subscription entry is skipped too.
    entries = [{self(), :junk}, {self(), {:halyard_topics, :junk}}]
    assert Hub.PubSub.Dispatcher.dispatch(entries, nil, {:halyard_notify, pubsub, ["a"]}) == :ok
    refute_received {Hub, _}

    refute_receive {:woken, ^pid}, 50
    # The PubSub server still works.
    Hub.notify({Hub.PubSub, pubsub}, ["a"])
    assert_receive {:woken, ^pid}
  end

  test "a submit wakes a stream through PubSub, and the stream process keeps no subscription" do
    pubsub = start_pubsub()
    o = Halyard.Plug.init(provider: Provider, hub: {Hub.PubSub, pubsub})
    {:ok, agent} = Agent.start_link(fn -> "1" end)
    test = self()

    task =
      Task.async(fn ->
        conn =
          conn(:get, "/stream?path=/t&position=1") |> assign(:agent, agent) |> assign(:test, test)

        first = Halyard.Plug.call(conn, o)
        send(test, :first_done)
        # The same process serves a second request, as Bandit does.
        receive do
          :go -> :ok
        end

        {first, Process.info(self(), :messages)}
      end)

    wait_subscribed(pubsub)
    assert submit(o, agent).status == 200
    assert_receive {:fetched, "2"}, 1000
    Agent.update(agent, fn _ -> :gone end)
    Hub.notify({Hub.PubSub, pubsub}, ["ticket"])
    assert_receive :first_done, 1000

    assert Registry.lookup(pubsub, "halyard:hub") == []
    Hub.notify({Hub.PubSub, pubsub}, ["ticket"])
    send(task.pid, :go)
    {conn, {:messages, messages}} = Task.await(task)

    refute Enum.any?(messages, &match?({Hub, _}, &1))
    {:ok, frames, _} = Halyard.SSE.feed(Halyard.SSE.new(), conn.resp_body)
    assert [%{position: "2"}, %{gone: %Problem{code: "not_found"}}] = frames
  end

  defp wait_subscribed(pubsub, tries \\ 100) do
    cond do
      Registry.lookup(pubsub, "halyard:hub") != [] -> :ok
      tries == 0 -> flunk("no subscriber")
      true -> Process.sleep(5) && wait_subscribed(pubsub, tries - 1)
    end
  end

  test "init refuses a hub of the wrong shape" do
    for hub <- [true, "hub", {NoSuchModule, 1}, {String, 1}, {1, 2}] do
      assert_raise ArgumentError, ~r/:hub must be/, fn ->
        Halyard.Plug.init(provider: Provider, hub: hub)
      end
    end

    for hub <- [nil, MyApp.Hub, {Hub.PubSub, MyApp.PubSub}] do
      assert %{hub: ^hub} = Halyard.Plug.init(provider: Provider, hub: hub)
    end
  end

  @tag :distributed
  test "a notify on one node wakes a stream subscriber on another" do
    pubsub = start_pubsub()

    {:ok, peer, node} =
      :peer.start_link(%{
        name: :peer.random_name(),
        host: ~c"127.0.0.1",
        longnames: true,
        args: [~c"-kernel", ~c"inet_dist_use_interface", ~c"{127,0,0,1}"]
      })

    on_exit(fn -> catch_exit(:peer.stop(peer)) end)

    true = :erpc.call(node, :code, :set_path, [:code.get_path()])
    {:ok, _} = :erpc.call(node, Application, :ensure_all_started, [:phoenix_pubsub])

    # Start a PubSub server of the same name on the peer, and a subscriber
    # that tells this process when it is woken.
    {_, _} =
      :erpc.call(node, Code, :eval_string, [
        """
        {:ok, ready} = Task.start(fn ->
          {:ok, _} = Phoenix.PubSub.Supervisor.start_link(name: pubsub)
          :ok = Halyard.Hub.subscribe({Halyard.Hub.PubSub, pubsub}, ["ticket"])
          send(test, :peer_ready)

          for _ <- 1..2 do
            receive do
              {Halyard.Hub, {Halyard.Hub.PubSub, ^pubsub}} -> send(test, :peer_woken)
            end
          end

          Process.sleep(:infinity)
        end)
        """,
        [pubsub: pubsub, test: self()]
      ])

    assert_receive :peer_ready, 5000
    # Wait until both nodes see each other's PubSub group.
    Process.sleep(200)

    Hub.notify({Hub.PubSub, pubsub}, ["ticket"])
    assert_receive :peer_woken, 5000
    Hub.notify({Hub.PubSub, pubsub}, ["other"])
    refute_receive :peer_woken, 200
  end
end
