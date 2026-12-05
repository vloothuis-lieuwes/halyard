defmodule Halyard.CapsStoreTest do
  use ExUnit.Case, async: true

  alias Halyard.Caps
  alias Halyard.Caps.Store

  defp start(opts) do
    name = :"caps_store_#{System.unique_integer([:positive])}"
    start_supervised!({Store, [name: name] ++ opts})
    name
  end

  @card ["x.card@1"]
  @both ["x.board@1", "x.card@1"]

  test "pinned profiles and the empty profile are known from the start" do
    s = start(mode: :closed, profiles: [@card])
    assert {:ok, %Caps{} = c} = Store.lookup(s, Caps.hash(@card))
    assert Caps.names(c) == @card
    assert {:ok, %Caps{names: empty}} = Store.lookup(s, Caps.hash([]))
    assert MapSet.size(empty) == 0
    assert Store.lookup(s, Caps.hash(@both)) == :error
  end

  test "closed mode answers the largest pinned subset and stores nothing" do
    s = start(mode: :closed, profiles: [@card])
    assert Store.post(s, @both) == Caps.hash(@card)
    assert Store.post(s, @card) == Caps.hash(@card)
    assert Store.post(s, ["x.board@1"]) == Caps.hash([])
    assert Store.lookup(s, Caps.hash(@both)) == :error
  end

  test "open mode stores lists in a bounded LRU" do
    s = start(max: 2)
    a = Store.post(s, ["x.a@1"])
    b = Store.post(s, ["x.b@1"])
    assert a == Caps.hash(["x.a@1"])
    assert {:ok, _} = Store.lookup(s, a)
    # The lookup made a the most recent, so c pushes b out.
    _ = :sys.get_state(s)
    c = Store.post(s, ["x.c@1"])
    assert {:ok, _} = Store.lookup(s, a)
    assert {:ok, _} = Store.lookup(s, c)
    assert Store.lookup(s, b) == :error
  end

  test "mixed mode snaps to a profile once its LRU is full" do
    s = start(mode: :mixed, max: 1, profiles: [@card])
    assert Store.post(s, ["x.a@1"]) == Caps.hash(["x.a@1"])
    assert Store.post(s, @both) == Caps.hash(@card)
    assert Store.post(s, ["x.a@1"]) == Caps.hash(["x.a@1"])
  end

  test "unknown core caps are kept out of the stored caps" do
    s = start([])
    t = Store.post(s, ["later@1", "nav@1", "x.card@1"])
    assert t == Caps.hash(["later@1", "nav@1", "x.card@1"])
    assert {:ok, c} = Store.lookup(s, t)
    assert Caps.names(c) == ["nav@1", "x.card@1"]
  end

  test "a bad mode is refused" do
    Process.flag(:trap_exit, true)
    assert {:error, _} = Store.start_link(name: :caps_store_bad, mode: :wide)
  end
end
