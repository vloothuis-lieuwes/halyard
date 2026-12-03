defmodule Halyard.HubTest do
  use ExUnit.Case, async: true

  alias Halyard.Hub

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
end
