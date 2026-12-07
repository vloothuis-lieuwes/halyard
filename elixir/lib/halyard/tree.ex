defmodule Halyard.InvalidPage do
  @moduledoc """
  Why a page's tree cannot be built (spec 12). `code` is one of
  `duplicate_id`, `unknown_block`, `unknown_parent`, `parent_cycle`,
  `half_range`, `reversed_range`, `outside_parent`, `overlap` and
  `at_on_range`. `id` names the item at fault.
  """
  defexception [:code, :id]

  @type t :: %__MODULE__{code: String.t(), id: String.t()}

  @impl true
  def message(%{code: code, id: id}), do: "invalid page: #{code} (#{id})"
end

defmodule Halyard.Tree.Node do
  @moduledoc """
  One node of the resolved tree. Exactly one of `markup` and `block` is
  set, except for the root, which has neither.
  """
  defstruct markup: nil, block: nil, children: []

  @type t :: %__MODULE__{
          markup: Halyard.Markup.t() | nil,
          block: Halyard.Block.t() | nil,
          children: [t()]
        }
end

defmodule Halyard.Tree do
  @moduledoc "The markup tree (spec 4.3 and 4.4) and page validation (spec 12)."

  alias Halyard.{Block, InvalidPage, Markup, Page}
  alias Halyard.Tree.Node

  @doc "Resolves the page's blocks and markup into one tree (spec 4.3)."
  @spec build(Page.t()) :: {:ok, Node.t()} | {:error, InvalidPage.t()}
  def build(%Page{} = p) do
    with {:ok, r} <- index(p),
         :ok <- check_parents(p, r) do
      build_node(r, "", {0, length(p.blocks) - 1})
    end
  catch
    {:invalid, code, id} -> {:error, %InvalidPage{code: code, id: id}}
  end

  @doc "Returns `:ok`, or the first reason the page is invalid."
  @spec validate(Page.t()) :: :ok | {:error, InvalidPage.t()}
  def validate(%Page{} = p) do
    with {:ok, _} <- build(p) do
      p.actions
      |> Enum.reduce_while(MapSet.new(), fn a, seen ->
        if MapSet.member?(seen, a.id),
          do: {:halt, {:dup, a.id}},
          else: {:cont, MapSet.put(seen, a.id)}
      end)
      |> case do
        {:dup, id} -> {:error, %InvalidPage{code: "duplicate_id", id: id}}
        _ -> :ok
      end
    end
  end

  defp invalid(code, id), do: throw({:invalid, code, id})

  defp index(p) do
    block_at =
      p.blocks
      |> Enum.with_index()
      |> Enum.reduce(%{}, fn {b, i}, acc ->
        if Map.has_key?(acc, b.id), do: invalid("duplicate_id", b.id)
        Map.put(acc, b.id, i)
      end)

    marks =
      p.blocks
      |> Enum.flat_map(&Halyard.Marks.ids/1)
      |> Enum.reduce(MapSet.new(), fn id, acc ->
        if Map.has_key?(block_at, id) or MapSet.member?(acc, id), do: invalid("duplicate_id", id)
        MapSet.put(acc, id)
      end)

    markup =
      Enum.reduce(p.markup, %{}, fn m, acc ->
        if Map.has_key?(block_at, m.id) or Map.has_key?(acc, m.id) or MapSet.member?(marks, m.id),
          do: invalid("duplicate_id", m.id)

        Map.put(acc, m.id, m)
      end)

    ranges = Enum.reduce(p.markup, %{}, &range(&1, &2, block_at))

    {:ok,
     %{
       p: p,
       block_at: block_at,
       markup: markup,
       ranges: ranges,
       # Indexed once, so building a node does not scan every block or
       # every markup entry.
       blocks: List.to_tuple(p.blocks),
       children: Enum.group_by(p.markup, & &1.parent)
     }}
  end

  defp range(m, ranges, block_at) do
    if m.start == "" != (m.end == ""), do: invalid("half_range", m.id)

    cond do
      Markup.empty?(m) ->
        if m.at != "" and not Map.has_key?(block_at, m.at), do: invalid("unknown_block", m.id)
        ranges

      m.at != "" ->
        invalid("at_on_range", m.id)

      true ->
        lo = Map.get(block_at, m.start)
        hi = Map.get(block_at, m.end)
        if lo == nil or hi == nil, do: invalid("unknown_block", m.id)
        if hi < lo, do: invalid("reversed_range", m.id)
        Map.put(ranges, m.id, {lo, hi})
    end
  end

  defp check_parents(p, r) do
    Enum.each(p.markup, fn m -> walk_parents(r, m.id, m.parent, MapSet.new([m.id])) end)
  end

  defp walk_parents(_r, _id, "", _seen), do: :ok

  defp walk_parents(r, id, cur, seen) do
    pm = Map.get(r.markup, cur) || invalid("unknown_parent", id)
    if MapSet.member?(seen, cur), do: invalid("parent_cycle", id)
    walk_parents(r, id, pm.parent, MapSet.put(seen, cur))
  end

  # Builds the node of markup id ("" for the root) whose range is {lo, hi};
  # an empty parent has lo > hi.
  defp build_node(r, id, {lo, hi}) do
    {ranged, empty} = children_of(r, id, {lo, hi})
    ranged = Enum.sort_by(ranged, &elem(r.ranges[&1.id], 0))

    ranged
    |> Enum.chunk_every(2, 1, :discard)
    |> Enum.each(fn [a, b] ->
      if elem(r.ranges[b.id], 0) <= elem(r.ranges[a.id], 1), do: invalid("overlap", b.id)
    end)

    items = items(r, ranged, lo, hi, [])
    {before, tail} = place_empty(r, empty, items)

    children =
      items
      |> Enum.with_index()
      |> Enum.flat_map(fn {{node, _first, _last}, i} ->
        Enum.map(Map.get(before, i, []), &empty_node(r, &1)) ++ [node]
      end)

    children = children ++ Enum.map(tail, &empty_node(r, &1))
    markup = if id == "", do: nil, else: r.markup[id]
    {:ok, %Node{markup: markup, children: children}}
  end

  defp empty_node(r, m) do
    {:ok, node} = build_node(r, m.id, {0, -1})
    node
  end

  defp children_of(r, id, {lo, hi}) do
    {ranged, empty} =
      Enum.reduce(Map.get(r.children, id, []), {[], []}, fn m, {ranged, empty} ->
        cond do
          Markup.empty?(m) ->
            if m.at != "" do
              at = r.block_at[m.at]
              if at < lo or at > hi, do: invalid("outside_parent", m.id)
            end

            {ranged, [m | empty]}

          true ->
            {s_lo, s_hi} = r.ranges[m.id]
            if s_lo < lo or s_hi > hi, do: invalid("outside_parent", m.id)
            {[m | ranged], empty}
        end
      end)

    {Enum.reverse(ranged), Enum.reverse(empty)}
  end

  # The children of a range in block order: child markup and loose blocks,
  # each with its first and last block index.
  defp items(_r, _ranged, b, hi, acc) when b > hi, do: Enum.reverse(acc)

  defp items(r, [m | rest] = ranged, b, hi, acc) do
    case r.ranges[m.id] do
      {^b, s_hi} = s ->
        {:ok, child} = build_node(r, m.id, s)
        items(r, rest, s_hi + 1, hi, [{child, b, s_hi} | acc])

      _ ->
        items(r, ranged, b + 1, hi, [block_item(r, b) | acc])
    end
  end

  defp items(r, [], b, hi, acc), do: items(r, [], b + 1, hi, [block_item(r, b) | acc])

  defp block_item(r, b), do: {%Node{block: elem(r.blocks, b)}, b, b}

  defp place_empty(_r, [], _items), do: {%{}, []}

  defp place_empty(r, empty, items) do
    last = length(items) - 1

    # The index of the item holding each block index.
    item_at =
      for {{_, first, l}, i} <- Enum.with_index(items), b <- first..l//1, into: %{}, do: {b, i}

    {before, tail} =
      Enum.reduce(empty, {%{}, []}, fn m, {before, tail} ->
        if m.at == "" do
          {before, [m | tail]}
        else
          idx = Map.get(item_at, r.block_at[m.at], last)
          {Map.update(before, idx, [m], &[m | &1]), tail}
        end
      end)

    {Map.new(before, fn {i, ms} -> {i, Enum.reverse(ms)} end), Enum.reverse(tail)}
  end

  @doc "Turns a tree back into blocks and markup (spec 4.4). Markup parents are taken from the tree."
  @spec flatten(Node.t()) :: {[Block.t()], [Markup.t()]}
  def flatten(%Node{} = root), do: walk(root.children, "")

  defp walk([], _parent), do: {[], []}

  defp walk([%Node{block: %Block{} = b} | rest], parent) do
    {blocks, markup} = walk(rest, parent)
    {[b | blocks], markup}
  end

  defp walk([%Node{markup: m} = c | rest], parent) do
    {inner_blocks, inner_markup} = walk(c.children, m.id)
    {blocks, markup} = walk(rest, parent)

    m =
      case inner_blocks do
        [] ->
          %{m | parent: parent, start: "", end: "", at: first_block(rest)}

        [first | _] ->
          %{m | parent: parent, start: first.id, end: List.last(inner_blocks).id, at: ""}
      end

    {inner_blocks ++ blocks, [m | inner_markup] ++ markup}
  end

  defp first_block([]), do: ""
  defp first_block([%Node{block: %Block{id: id}} | _]), do: id

  defp first_block([n | rest]) do
    case first_block(n.children) do
      "" -> first_block(rest)
      id -> id
    end
  end

  @doc "Returns the node holding `id` and its parent, or nil."
  @spec find(Node.t(), String.t()) :: {Node.t(), Node.t()} | nil
  def find(%Node{children: children} = n, id) do
    Enum.find_value(children, fn c ->
      if node_id(c) == id, do: {c, n}, else: find(c, id)
    end)
  end

  @doc false
  def node_id(%Node{block: %Block{id: id}}), do: id
  def node_id(%Node{markup: %Markup{id: id}}), do: id
  def node_id(_), do: nil
end
