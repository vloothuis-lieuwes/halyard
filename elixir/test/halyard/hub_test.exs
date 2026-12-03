defmodule Halyard.HubTest do
  use ExUnit.Case, async: true

  import Plug.Test
  import Plug.Conn

  alias Halyard.{Hub, Outcome, Page}

  defmodule Provider do
    @behaviour Halyard.Provider

    @impl true
    def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.0"}}

    @impl true
    def page(_conn, path, _caps), do: {:ok, %Page{halyard: "2.0", path: path, position: "1"}}

    @impl true
    def submit(conn, s, _caps) do
      outcome = if s.action == "refuse", do: "refused", else: "stored"
      {:ok, %Outcome{outcome: outcome, topics: conn.assigns.topics}}
    end
  end

  setup do
    hub = :"hub_#{System.unique_integer([:positive])}"
    start_supervised!({Hub, name: hub})
    %{hub: hub}
  end

  defp subscriber(hub, topics) do
    test = self()

    spawn_link(fn ->
      Hub.subscribe(hub, topics)
      send(test, {:ready, self()})
      loop(test, hub)
    end)
    |> tap(fn pid -> assert_receive {:ready, ^pid} end)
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

  test "topics", %{hub: hub} do
    all = subscriber(hub, [])
    board = subscriber(hub, ["ticket"])
    other = subscriber(hub, ["bug"])

    Hub.notify(hub, ["ticket"])
    assert_receive {:woken, ^all}
    assert_receive {:woken, ^board}
    refute_receive {:woken, ^other}, 50

    Hub.notify(hub)
    for pid <- [all, board, other], do: assert_receive({:woken, ^pid})

    send(other, :stop)
    assert_receive {:stopped, ^other}
    Hub.notify(hub, ["bug"])
    assert_receive {:woken, ^all}
    refute_receive {:woken, ^other}, 50
  end

  defp submit(hub, topics, body) do
    conn =
      conn(:post, "/submit", body)
      |> put_req_header("content-type", "application/json")
      |> assign(:topics, topics)
      |> Halyard.Plug.call(Halyard.Plug.init(provider: Provider, hub: hub))

    assert conn.status == 200
    conn.resp_body
  end

  test "a stored submit notifies its outcome topics", %{hub: hub} do
    all = subscriber(hub, [])
    board = subscriber(hub, ["ticket:1", "tickets"])
    other = subscriber(hub, ["bug:2"])

    body = submit(hub, ["tickets"], ~s({"path":"/t","action":"store","topics":["bug:2"]}))
    assert_receive {:woken, ^all}
    assert_receive {:woken, ^board}
    refute_receive {:woken, ^other}, 50
    refute body =~ "topics"
    refute body =~ "tickets"

    submit(hub, [], ~s({"path":"/t","action":"store"}))
    for pid <- [all, board, other], do: assert_receive({:woken, ^pid})

    submit(hub, ["tickets"], ~s({"path":"/t","action":"refuse"}))
    refute_receive {:woken, _}, 50
  end

  test "outcome topics are never encoded or decoded" do
    out = %Outcome{outcome: "stored", topics: ["x"]}
    refute Map.has_key?(Outcome.to_map(out), "topics")
    refute JSON.encode!(out) =~ "topics"

    assert {:ok, %Outcome{topics: []}} =
             Outcome.from_map(%{"outcome" => "stored", "topics" => ["x"]})
  end
end
