defmodule Halyard.PrefetchScaleTest do
  use ExUnit.Case, async: true

  alias Halyard.{Action, Block, Page, Resolver, Scope}

  test "paths of a large page stay within 16 per block" do
    blocks = for i <- 1..5000, do: %Block{id: "b#{i}", type: "entry@1"}

    actions =
      for i <- 1..1000 do
        %Action{
          id: "a#{i}",
          kind: "open",
          label: "A",
          scope: %Scope{level: "block"},
          to: "/#{i}/{id}",
          prefetch: "intent"
        }
      end

    page = %Page{
      halyard: "2.0",
      path: "/a",
      title: "A",
      position: "1",
      blocks: blocks,
      actions: actions
    }

    {:ok, r} = Resolver.new(page)
    {us, got} = :timer.tc(fn -> Resolver.prefetch_paths(r) end)
    assert us < 10_000_000
    assert map_size(got) == 16 * 5000
  end
end
