defmodule Halyard.Optimistic do
  @moduledoc """
  Optimistic changes (spec 6.7) and the page a client shows while submits
  are pending (spec 7.3).

  Functions that need the props of a block type take `types`: nil for the
  baseline only, a `Halyard.Catalog`, or a function that takes a block type
  and returns `{:ok, %{prop => member type}}` or `:error`.
  """

  alias Halyard.{Action, Block, Catalog, Page, Submit, Tree}
  alias Halyard.Tree.Node

  @field_list "list<halyard.field>"

  @type types :: nil | Catalog.t() | (String.t() -> {:ok, map()} | :error)

  @doc "Moves block `id` to the end of markup `target`."
  @spec move(Page.t(), String.t(), String.t()) :: {:ok, Page.t()} | :error
  def move(%Page{} = p, id, target) do
    with {:ok, root} <- Tree.build(p),
         {%Node{block: %Block{}} = node, _parent} <- Tree.find(root, id),
         {%Node{markup: %Halyard.Markup{}}, _} <- Tree.find(root, target) do
      root = root |> remove(id) |> append(target, node)
      {blocks, markup} = Tree.flatten(root)
      {:ok, %{p | blocks: blocks, markup: markup}}
    else
      _ -> :error
    end
  end

  defp remove(%Node{children: cs} = n, id) do
    %{n | children: for(c <- cs, Tree.node_id(c) != id, do: remove(c, id))}
  end

  defp append(%Node{children: cs} = n, target, node) do
    cs = Enum.map(cs, &append(&1, target, node))
    if Tree.node_id(n) == target, do: %{n | children: cs ++ [node]}, else: %{n | children: cs}
  end

  @doc "Sets the value of `field` in every field list of block `id`."
  @spec set(Page.t(), types(), String.t(), String.t(), String.t()) :: {:ok, Page.t()} | :error
  def set(%Page{} = p, types, id, field, value) do
    case set_values(p, prop_types(types), id, %{field => value}) do
      {:ok, out, n} when n > 0 -> {:ok, out}
      _ -> :error
    end
  end

  @doc """
  Returns the page with the optimistic change of submit `s`. Returns
  `:error` when the action has no known optimistic kind, the subject
  block's type is unknown, or the change does not apply to the page. A
  bulk drop with optimistic move moves each subject in order; any other
  bulk submit has no optimistic change (spec 6.8).
  """
  @spec optimistic(Page.t(), Submit.t(), types()) :: {:ok, Page.t()} | :error
  def optimistic(p, s, types \\ nil)

  def optimistic(%Page{} = p, %Submit{subjects: [_ | _] = ids} = s, _types) do
    a = Enum.find(p.actions, &(&1.id == s.action and &1.kind == "submit"))

    if a && a.optimistic == "move" && Halyard.Bulk.bulk_drop?(a) do
      Enum.reduce_while(ids, {:ok, p}, fn id, {:ok, cur} ->
        case move(cur, id, s.target) do
          {:ok, next} -> {:cont, {:ok, next}}
          :error -> {:halt, :error}
        end
      end)
    else
      :error
    end
  end

  def optimistic(%Page{} = p, %Submit{} = s, types) do
    case Enum.find(p.actions, &(&1.id == s.action)) do
      # A quote action and a mark action have no optimistic change (spec 6.7).
      %Action{scope: %{level: "mark"}} -> :error
      %Action{scope: %{level: "gesture", gesture: "quote"}} -> :error
      %Action{kind: "submit", optimistic: "move"} -> move(p, s.subject, s.target)
      %Action{kind: "submit", optimistic: "set"} = a -> optimistic_set(p, a, s, prop_types(types))
      _ -> :error
    end
  end

  defp optimistic_set(p, %Action{scope: %{level: "field"}} = a, s, types) do
    field = if s.field == "", do: a.scope.field, else: s.field

    case Map.fetch(s.values, "value") do
      {:ok, v} -> p |> set_values(types, s.subject, %{field => v}) |> drop_count()
      :error -> :error
    end
  end

  defp optimistic_set(p, _a, s, types),
    do: p |> set_values(types, s.subject, s.values) |> drop_count()

  defp drop_count({:ok, p, _n}), do: {:ok, p}
  defp drop_count(:error), do: :error

  @doc """
  Returns the page shown to the user: the confirmed page with each pending
  submit's optimistic change applied in order. Changes that do not apply
  are skipped.
  """
  @spec display(Page.t(), [Submit.t()], types()) :: Page.t()
  def display(%Page{} = confirmed, pending, types \\ nil) do
    Enum.reduce(pending, confirmed, fn s, cur ->
      case optimistic(cur, s, types) do
        {:ok, p} -> p
        :error -> cur
      end
    end)
  end

  defp prop_types(nil), do: &Catalog.prop_types(Catalog.baseline(), &1)
  defp prop_types(%Catalog{} = c), do: &Catalog.prop_types(c, &1)
  defp prop_types(f) when is_function(f, 1), do: f

  # Sets values in the field lists of block id. Returns the page and the
  # number of fields set.
  defp set_values(p, types, id, values) do
    with i when i != nil <- Enum.find_index(p.blocks, &(&1.id == id)),
         b = Enum.at(p.blocks, i),
         {:ok, props} <- types.(b.type) do
      lists = props |> Map.keys() |> Enum.sort() |> Enum.filter(&(props[&1] == @field_list))

      {new_props, n} =
        Enum.reduce(lists, {b.props, 0}, fn name, {acc, n} ->
          case Map.get(acc, name) do
            list when is_list(list) ->
              {list, k} = Enum.map_reduce(list, 0, &set_field(&1, &2, values))
              {Map.put(acc, name, list), n + k}

            _ ->
              {acc, n}
          end
        end)

      {:ok, %{p | blocks: List.replace_at(p.blocks, i, %{b | props: new_props})}, n}
    else
      _ -> :error
    end
  end

  defp set_field(%{"field" => key} = f, n, values) when is_binary(key) and key != "" do
    case Map.fetch(values, key) do
      {:ok, v} ->
        f = f |> Map.drop(["kind", "raw", "currency"]) |> Map.put("value", value_text(v))
        {f, n + 1}

      :error ->
        {f, n}
    end
  end

  defp set_field(f, n, _values), do: {f, n}

  @doc false
  # A string as it is, any other value as JSON. Integral floats are written
  # as integers, as Go writes them.
  def value_text(v) when is_binary(v), do: v
  def value_text(v), do: v |> integral() |> JSON.encode!()

  defp integral(f) when is_float(f) and f == trunc(f) and abs(f) < 1.0e21, do: trunc(f)

  defp integral(m) when is_map(m) and not is_struct(m),
    do: Map.new(m, fn {k, x} -> {k, integral(x)} end)

  defp integral(l) when is_list(l), do: Enum.map(l, &integral/1)
  defp integral(x), do: x
end
