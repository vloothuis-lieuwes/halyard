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

    steps =
      Enum.map(early, &{:op, %Op{op: "remove", id: &1}}) ++
        Enum.map(placements(target, ""), &{:place, &1})

    result =
      Enum.reduce_while(steps, {:ok, work, [], MapSet.new()}, fn step, {:ok, work, ops, placed} ->
        case step(step, work, placed) do
          {nil, placed} -> {:cont, {:ok, work, ops, placed}}
          {op, placed} -> emit(work, op, ops, placed)
        end
      end)

    with {:ok, work, ops, _} <- result do
      Enum.reduce_while(removes(work, &(not keep?.(&1))), {:ok, work, ops}, fn id,
                                                                               {:ok, work, ops} ->
        case apply_op(work, %Op{op: "remove", id: id}) do
          {:ok, work} -> {:cont, {:ok, work, [%Op{op: "remove", id: id} | ops]}}
          :error -> {:halt, :error}
        end
      end)
      |> case do
        {:ok, work, ops} -> {:ok, work, Enum.reverse(ops)}
        :error -> :error
      end
    end
  end

  defp emit(work, op, ops, placed) do
    case apply_op(work, op) do
      {:ok, work} -> {:cont, {:ok, work, [op | ops], placed}}
      :error -> {:halt, :error}
    end
  end

  defp step({:op, op}, _work, placed), do: {op, placed}

  defp step({:place, {%Node{} = c, into, after_id}}, work, placed) do
    id = Tree.node_id(c)
    placed2 = MapSet.put(placed, id)

    case Tree.find(work, id) do
      nil ->
        op =
          if c.block,
            do: %Op{op: "insert", block: c.block, into: into, after: after_id},
            else: %Op{op: "insert", markup: strip(c.markup), into: into, after: after_id}

        {op, placed2}

      {w, wp} ->
        if (Tree.node_id(wp) || "") != into or placed_before(wp, w, placed) != after_id,
          do: {%Op{op: "move", id: id, into: into, after: after_id}, placed2},
          else: {nil, placed2}
    end
  end

  defp strip(%Markup{} = m), do: %{m | parent: "", start: "", end: "", at: ""}

  # The new tree in depth-first order, as {node, into, after}.
  defp placements(%Node{children: cs}, into) do
    {list, _} =
      Enum.flat_map_reduce(cs, "", fn c, after_id ->
        id = Tree.node_id(c)
        sub = if c.markup, do: placements(c, id), else: []
        {[{c, into, after_id} | sub], id}
      end)

    list
  end

  defp placed_before(%Node{children: cs}, node, placed) do
    cs
    |> Enum.take_while(&(&1 != node))
    |> Enum.reverse()
    |> Enum.find_value("", fn c ->
      id = Tree.node_id(c)
      if MapSet.member?(placed, id), do: id
    end)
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
