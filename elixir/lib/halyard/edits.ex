defmodule Halyard.Edits do
  @moduledoc """
  Edit frames (spec 9.1): applying an edit to a page, and finding the edit
  that turns one page into another (the library algorithm in
  `spec/notes/structural-patches.md`).
  """

  alias Halyard.{Block, Edit, Frames, Markup, Op, Page, Tree}
  alias Halyard.Tree.Node

  @doc "The caps name of a client that applies edit frames."
  @spec cap() :: String.t()
  def cap, do: "edit@1"

  @doc """
  Returns the page after `edit`, or `:reload`. `edit` is a `Halyard.Edit` or
  its JSON value; one that does not decode reloads.
  """
  @spec apply_edit(Page.t(), Edit.t() | term(), String.t(), String.t()) ::
          {:ok, Page.t()} | :reload
  def apply_edit(%Page{} = p, edit, base, position) do
    with true <- base != "" and base == p.position,
         {:ok, %Edit{} = e} <- decode(edit),
         true <- length(e.ops) <= max_ops(p),
         {:ok, root} <- Tree.build(p),
         {:ok, root} <- apply_ops(root, e.ops) do
      {blocks, markup} = Tree.flatten(root)

      Frames.replace(%{p | blocks: blocks, markup: markup}, e.blocks, e.markup, e.classes)
      |> case do
        {:ok, out} -> {:ok, %{out | position: position}}
        :reload -> :reload
      end
    else
      _ -> :reload
    end
  end

  @doc """
  The most ops an edit on `page` may have (spec 9.1). Each op costs up to
  one walk of the tree, so this bounds the work of one edit.
  """
  @spec max_ops(Page.t()) :: non_neg_integer()
  def max_ops(%Page{} = p), do: length(p.blocks) + length(p.markup) + 64

  defp decode(%Edit{} = e), do: {:ok, e}
  defp decode(m) when is_map(m) and not is_struct(m), do: Edit.from_map(m)
  defp decode(_), do: :error

  defp apply_ops(root, ops) do
    Enum.reduce_while(ops, {:ok, root}, fn op, {:ok, root} ->
      case apply_op(root, op) do
        {:ok, root} -> {:cont, {:ok, root}}
        :error -> {:halt, :error}
      end
    end)
  end

  @doc false
  @spec apply_op(Node.t(), Op.t()) :: {:ok, Node.t()} | :error
  def apply_op(root, %Op{op: "insert"} = op) do
    with {:ok, node} <- new_node(op),
         nil <- Tree.find(root, Tree.node_id(node)) do
      place(root, op.into, op.after, node)
    else
      _ -> :error
    end
  end

  def apply_op(root, %Op{op: kind, id: id} = op) when kind in ["remove", "move"] do
    case Tree.find(root, id) do
      nil ->
        :error

      {node, _parent} ->
        root = delete(root, id)
        if kind == "remove", do: {:ok, root}, else: place(root, op.into, op.after, node)
    end
  end

  def apply_op(_root, _op), do: :error

  defp new_node(%Op{block: %Block{} = b, markup: nil}), do: {:ok, %Node{block: b}}

  defp new_node(%Op{block: nil, markup: %Markup{} = m}),
    do: {:ok, %Node{markup: %{m | parent: "", start: "", end: "", at: ""}}}

  defp new_node(_), do: :error

  defp delete(%Node{children: cs} = n, id),
    do: %{n | children: for(c <- cs, Tree.node_id(c) != id, do: delete(c, id))}

  defp place(root, "", after_id, node), do: insert_child(root, after_id, node)

  defp place(root, into, after_id, node) do
    case Tree.find(root, into) do
      {%Node{markup: %Markup{}} = target, _} ->
        with {:ok, target} <- insert_child(target, after_id, node),
             do: {:ok, swap(root, into, target)}

      _ ->
        :error
    end
  end

  defp insert_child(%Node{children: cs} = n, "", node), do: {:ok, %{n | children: [node | cs]}}

  defp insert_child(%Node{children: cs} = n, after_id, node) do
    case Enum.find_index(cs, &(Tree.node_id(&1) == after_id)) do
      nil -> :error
      i -> {:ok, %{n | children: List.insert_at(cs, i + 1, node)}}
    end
  end

  defp swap(%Node{children: cs} = n, id, new) do
    %{n | children: Enum.map(cs, &if(Tree.node_id(&1) == id, do: new, else: swap(&1, id, new)))}
  end

  @doc """
  Returns the edit that turns `old` into `new`, or nil when they need a page
  frame. The caller has checked that everything outside blocks, markup and
  classes is equal and that no class was removed.
  """
  @spec find_edit(Page.t(), Page.t()) :: Edit.t() | nil
  def find_edit(%Page{} = old, %Page{} = new) do
    with {:ok, work} <- Tree.build(old),
         {:ok, target} <- Tree.build(new),
         {:ok, kinds} <- kinds(old, new),
         {:ok, work, ops} <- find_ops(work, target, kinds),
         e = replacements(work, ops, old, new),
         {:ok, got} <- apply_edit(old, e, old.position, new.position),
         true <-
           Frames.json_equal?(got.blocks, new.blocks) and
             Frames.json_equal?(got.markup, new.markup) and
             Frames.json_equal?(got.classes, new.classes) do
      e
    else
      _ -> nil
    end
  end

  # Maps each id of the new page to true for a block; :error when an id
  # changes between block and markup.
  defp kinds(old, new) do
    kinds = Map.new(new.blocks, &{&1.id, true}) |> Map.merge(Map.new(new.markup, &{&1.id, false}))

    changed =
      Enum.any?(old.blocks, &(Map.get(kinds, &1.id) == false)) or
        Enum.any?(old.markup, &(Map.get(kinds, &1.id) == true))

    if changed, do: :error, else: {:ok, kinds}
  end

  defp find_ops(work, target, kinds) do
    keep? = &Map.has_key?(kinds, Tree.node_id(&1))
    early = removes(work, &(not keep?.(&1) and not holds_any?(&1, keep?)))

    with {:ok, work, ops} <- emit_all(work, [], Enum.map(early, &%Op{op: "remove", id: &1})),
         {:ok, work, ops, _} <- place(target, "", work, ops, index(work)),
         late = removes(work, &(not keep?.(&1))),
         {:ok, work, ops} <- emit_all(work, ops, Enum.map(late, &%Op{op: "remove", id: &1})) do
      {:ok, work, Enum.reverse(ops)}
    end
  end

  defp emit_all(work, ops, new_ops) do
    Enum.reduce_while(new_ops, {:ok, work, ops}, fn op, {:ok, work, ops} ->
      case apply_op(work, op) do
        {:ok, work} -> {:cont, {:ok, work, [op | ops]}}
        :error -> {:halt, :error}
      end
    end)
  end

  # Places the children of target node n under into, in order. The children
  # already under into in the right relative order (a longest increasing
  # subsequence of their current indices) stay; the rest are moved or
  # inserted after their new predecessor, so one moved block gives one op.
  # ops is in reverse order. ix is index(work), rebuilt only after an op.
  defp place(%Node{children: cs}, into, work, ops, {_, siblings} = ix) do
    start =
      siblings |> Map.get(into, {}) |> Tuple.to_list() |> Enum.with_index() |> Map.new()

    stay =
      cs
      |> Enum.flat_map(&List.wrap(start[Tree.node_id(&1)]))
      |> longest_increasing()
      |> MapSet.new()

    Enum.reduce_while(cs, {:ok, work, ops, ix, ""}, fn c,
                                                       {:ok, work, ops, {at, _} = ix, after_id} ->
      id = Tree.node_id(c)

      op =
        case Map.fetch(at, id) do
          :error ->
            if c.block,
              do: %Op{op: "insert", block: c.block, into: into, after: after_id},
              else: %Op{op: "insert", markup: strip(c.markup), into: into, after: after_id}

          {:ok, {p, _}} ->
            if p != into or not MapSet.member?(stay, Map.get(start, id, 0)),
              do: %Op{op: "move", id: id, into: into, after: after_id}
        end

      with {:ok, work, ops, ix} <- emit(work, ops, ix, op),
           {:ok, work, ops, ix} <- place_inside(c, id, work, ops, ix) do
        {:cont, {:ok, work, ops, ix, id}}
      else
        :error -> {:halt, :error}
      end
    end)
    |> case do
      {:ok, work, ops, ix, _} -> {:ok, work, ops, ix}
      :error -> :error
    end
  end

  defp place_inside(%Node{markup: nil}, _id, work, ops, ix), do: {:ok, work, ops, ix}
  defp place_inside(c, id, work, ops, ix), do: place(c, id, work, ops, ix)

  defp emit(work, ops, ix, nil), do: {:ok, work, ops, ix}

  defp emit(work, ops, _ix, op) do
    case apply_op(work, op) do
      {:ok, work} -> {:ok, work, [op | ops], index(work)}
      :error -> :error
    end
  end

  defp strip(%Markup{} = m), do: %{m | parent: "", start: "", end: "", at: ""}

  # The values of a longest strictly increasing subsequence of seq, in
  # O(n log n).
  defp longest_increasing([]), do: []

  defp longest_increasing(seq) do
    s = List.to_tuple(seq)

    {tails, len, prev} =
      Enum.reduce(0..(tuple_size(s) - 1), {%{}, 0, %{}}, fn i, {tails, len, prev} ->
        k = lower_bound(tails, s, elem(s, i), 0, len)
        prev = Map.put(prev, i, if(k > 0, do: tails[k - 1], else: -1))
        {Map.put(tails, k, i), max(len, k + 1), prev}
      end)

    Stream.iterate(tails[len - 1], &prev[&1])
    |> Enum.take(len)
    |> Enum.reverse()
    |> Enum.map(&elem(s, &1))
  end

  # The first k in lo..hi-1 whose tail is at least v, or hi.
  defp lower_bound(_tails, _s, _v, lo, hi) when lo >= hi, do: lo

  defp lower_bound(tails, s, v, lo, hi) do
    mid = div(lo + hi, 2)

    if elem(s, tails[mid]) < v,
      do: lower_bound(tails, s, v, mid + 1, hi),
      else: lower_bound(tails, s, v, lo, mid)
  end

  # Where each node of the work tree is: {%{id => {parent id, index}},
  # %{parent id => tuple of child ids}}. The root's id is "".
  defp index(work), do: index(work, "", {%{}, %{}})

  defp index(%Node{children: cs}, parent, {at, siblings}) do
    ids = Enum.map(cs, &Tree.node_id/1)

    at =
      ids
      |> Enum.with_index()
      |> Enum.reduce(at, fn {id, i}, at -> Map.put(at, id, {parent, i}) end)

    acc = {at, Map.put(siblings, parent, List.to_tuple(ids))}

    cs
    |> Enum.filter(& &1.markup)
    |> Enum.reduce(acc, fn c, acc -> index(c, Tree.node_id(c), acc) end)
  end

  # Ids of the topmost nodes, depth first, for which skip? holds.
  defp removes(%Node{children: cs}, skip?) do
    Enum.flat_map(cs, fn c -> if skip?.(c), do: [Tree.node_id(c)], else: removes(c, skip?) end)
  end

  defp holds_any?(%Node{children: cs}, keep?),
    do: Enum.any?(cs, &(keep?.(&1) or holds_any?(&1, keep?)))

  defp replacements(work, ops, old, new) do
    {blocks, markup} = Tree.flatten(work)
    by_block = Map.new(blocks, &{&1.id, &1})
    by_markup = Map.new(markup, &{&1.id, &1})

    classes =
      for {k, c} <- new.classes,
          not Map.has_key?(old.classes, k) or not Frames.json_equal?(old.classes[k], c),
          into: %{},
          do: {k, c}

    %Edit{
      ops: ops,
      blocks: Enum.reject(new.blocks, &Frames.json_equal?(by_block[&1.id], &1)),
      markup: Enum.reject(new.markup, &Frames.json_equal?(by_markup[&1.id], &1)),
      classes: classes
    }
  end
end
