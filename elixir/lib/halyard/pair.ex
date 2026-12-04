defmodule Halyard.Pair do
  @moduledoc """
  Pairs items of an old and a new page (spec 4.5): by usable match key and,
  for two states of one page, by id.
  """

  alias Halyard.{Page, Tree}

  @max 128

  @doc "Reports whether v is a match key: a string of 1 to 128 printable ASCII characters."
  @spec well_formed?(term()) :: boolean()
  def well_formed?(v) when is_binary(v) and byte_size(v) in 1..@max,
    do: v |> :binary.bin_to_list() |> Enum.all?(&(&1 in 0x20..0x7E))

  def well_formed?(_), do: false

  @doc """
  Returns `[old_id, new_id]` pairs in the order of the new items: blocks,
  then markup. `same` says the pages are two states of one page. An
  invalid page gives no pairs.
  """
  @spec pair(Page.t(), Page.t(), boolean()) :: [[String.t()]]
  def pair(%Page{} = old, %Page{} = new, same) do
    if Tree.validate(old) != :ok or Tree.validate(new) != :ok do
      []
    else
      do_pair(old, new, same)
    end
  end

  defp items(p),
    do: Enum.map(p.blocks, &{&1.id, &1.match}) ++ Enum.map(p.markup, &{&1.id, &1.match})

  defp usable(items) do
    items
    |> Enum.filter(fn {_, m} -> well_formed?(m) end)
    |> Enum.group_by(fn {_, m} -> m end, fn {id, _} -> id end)
    |> Enum.flat_map(fn
      {k, [id]} -> [{k, id}]
      _ -> []
    end)
    |> Map.new()
  end

  defp id_pairable?(a, b) do
    (not is_binary(a) and not is_binary(b)) or (well_formed?(a) and well_formed?(b) and a == b)
  end

  defp do_pair(old, new, same) do
    old_keys = usable(items(old))

    new_items =
      Enum.map(new.blocks, &{:block, &1.id, &1.match}) ++
        Enum.map(new.markup, &{:markup, &1.id, &1.match})

    new_keys = usable(Enum.map(new_items, fn {_, id, m} -> {id, m} end))

    {by_key, used} =
      new_items
      |> Enum.with_index()
      |> Enum.reduce({%{}, MapSet.new()}, fn {{_, id, m}, i}, {acc, used} ->
        with true <- well_formed?(m),
             ^id <- Map.get(new_keys, m),
             {:ok, o} <- Map.fetch(old_keys, m),
             false <- MapSet.member?(used, o) do
          {Map.put(acc, i, o), MapSet.put(used, o)}
        else
          _ -> {acc, used}
        end
      end)

    {pairs, _} =
      if same do
        old_by = %{
          block: Map.new(old.blocks, &{&1.id, &1.match}),
          markup: Map.new(old.markup, &{&1.id, &1.match})
        }

        new_items
        |> Enum.with_index()
        |> Enum.reduce({by_key, used}, fn {{kind, id, m}, i}, {acc, used} ->
          with false <- Map.has_key?(acc, i),
               {:ok, om} <- Map.fetch(old_by[kind], id),
               false <- MapSet.member?(used, id),
               true <- id_pairable?(om, m) do
            {Map.put(acc, i, id), MapSet.put(used, id)}
          else
            _ -> {acc, used}
          end
        end)
      else
        {by_key, used}
      end

    new_items
    |> Enum.with_index()
    |> Enum.flat_map(fn {{_, id, _}, i} ->
      case Map.fetch(pairs, i) do
        {:ok, o} -> [[o, id]]
        :error -> []
      end
    end)
  end
end
