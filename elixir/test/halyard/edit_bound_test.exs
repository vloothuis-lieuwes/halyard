defmodule Halyard.EditBoundTest do
  use ExUnit.Case, async: true

  alias Halyard.{Block, Edit, Edits, Frame, Frames, Op, Page}

  # n root blocks and an edit of k moves, each moving block i after block
  # i-1: every op walks the tree.
  defp bound_page(n, k) do
    blocks = for i <- 0..(n - 1), do: %Block{id: "b#{i}", type: "halyard.entry@1"}

    ops =
      for i <- 0..(k - 1)//1 do
        j = rem(i, n)

        if j > 0,
          do: %Op{op: "move", id: "b#{j}", after: "b#{j - 1}"},
          else: %Op{op: "move", id: "b0"}
      end

    page = %Page{halyard: "2.0", path: "/b", title: "B", position: "p1", blocks: blocks}
    {page, %Frame{position: "p2", base: "p1", edit: %Edit{ops: ops}}}
  end

  test "an edit over the op cap reloads" do
    {p, _} = bound_page(10, 0)
    {_, over} = bound_page(10, Edits.max_ops(p) + 1)
    assert Frames.apply_frame(p, over) == :reload
  end

  test "an edit at the op cap applies in bounded time" do
    n = 5000
    {p, f} = bound_page(n, n + 64)
    {us, result} = :timer.tc(fn -> Frames.apply_frame(p, f) end)
    assert {:ok, %Page{}} = result
    assert us < 10_000_000
  end
end
