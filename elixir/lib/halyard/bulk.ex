defmodule Halyard.Bulk do
  @moduledoc "Bulk actions (spec 6.8): one submit for several blocks."

  alias Halyard.{Action, Resolver}

  @doc "The caps name of a client that offers bulk actions."
  @spec cap() :: String.t()
  def cap, do: "many@1"

  @doc "The most block ids a bulk submit holds."
  @spec max_subjects() :: pos_integer()
  def max_subjects, do: 500

  @doc """
  Reports whether the action is a bulk action: of kind submit with many,
  and block level or a drop gesture. many on any other action has no effect.
  """
  @spec bulk?(Action.t()) :: boolean()
  def bulk?(%Action{many: true, kind: "submit", scope: %{level: "block"}}), do: true
  def bulk?(%Action{many: true, kind: "submit"} = a), do: drop?(a)
  def bulk?(%Action{}), do: false

  @doc "Reports whether the action is a bulk drop (spec 6.4, 6.8)."
  @spec bulk_drop?(Action.t()) :: boolean()
  def bulk_drop?(%Action{} = a), do: bulk?(a) and drop?(a)

  defp drop?(%Action{scope: %{level: "gesture", gesture: "drop"}}), do: true
  defp drop?(%Action{}), do: false

  @doc "Reports whether `s` is a valid group key (spec 6.3): 1 to 64 of a-z, 0-9, `.`, `_` and `-`."
  @spec valid_select_key?(term()) :: boolean()
  def valid_select_key?(s) when is_binary(s) and byte_size(s) in 1..64,
    do: s |> :binary.bin_to_list() |> Enum.all?(&key_char?/1)

  def valid_select_key?(_), do: false

  defp key_char?(c), do: c in ?a..?z or c in ?0..?9 or c in [?., ?_, ?-]

  @doc """
  Returns the group key of block `id`, or `:error` when the block is not
  selectable: no bulk action applies to it (spec 6.8). A malformed or
  absent key reads as `""`.
  """
  @spec select_key(Resolver.t(), String.t()) :: {:ok, String.t()} | :error
  def select_key(%Resolver{} = r, id) do
    if Enum.any?(Resolver.block_actions(r, id), &bulk?/1) do
      key =
        with %{class: c} when c != "" <- Map.get(r.blocks, id),
             %{select: k} <- Map.get(r.page.classes, c),
             true <- valid_select_key?(k) do
          k
        else
          _ -> ""
        end

      {:ok, key}
    else
      :error
    end
  end

  @doc """
  Returns each bulk action that applies to at least one block in `ids`, in
  page order, with the blocks it applies to in the order of `ids` (spec
  6.8). A bulk drop applies to a block with at least one drop target.
  """
  @spec bulk_actions(Resolver.t(), [String.t()]) :: [{Action.t(), [String.t()]}]
  def bulk_actions(%Resolver{} = r, ids) do
    for a <- r.page.actions,
        bulk?(a),
        subjects = applicable_subjects(r, a, ids, ""),
        subjects != [],
        do: {a, subjects}
  end

  @doc """
  Returns the blocks in `ids` that bulk action `a` applies to, in the order
  of `ids`. For a bulk drop with a `target`, only the blocks that may drop
  on it.
  """
  @spec applicable_subjects(Resolver.t(), Action.t(), [String.t()], String.t()) :: [String.t()]
  def applicable_subjects(%Resolver{} = r, %Action{} = a, ids, target \\ ""),
    do: Enum.filter(ids, &applies?(r, a, &1, target))

  defp applies?(r, a, id, target) do
    if drop?(a) do
      ts = Resolver.drop_targets(r, a.id, id)
      if target == "", do: ts != [], else: target in ts
    else
      Enum.any?(Resolver.block_actions(r, id), &(&1 == a))
    end
  end

  @doc """
  Returns the drop targets of drop action `action_id` that at least one
  block in `ids` may drop on, in markup order, with those blocks in the
  order of `ids` (spec 6.8).
  """
  @spec drop_zones(Resolver.t(), String.t(), [String.t()]) :: [{String.t(), [String.t()]}]
  def drop_zones(%Resolver{} = r, action_id, ids) do
    per =
      for id <- ids, t <- Resolver.drop_targets(r, action_id, id), reduce: %{} do
        acc -> Map.update(acc, t, [id], &[id | &1])
      end

    for m <- r.page.markup, subs = Map.get(per, m.id), subs != nil, do: {m.id, Enum.reverse(subs)}
  end
end
