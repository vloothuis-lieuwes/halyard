defmodule Halyard.Marks do
  @moduledoc """
  Marks (spec 3.1) and the values of the quote gesture (spec 6.4).

  A block keeps its `marks` member as sent (`Halyard.Block.marks`), so a
  malformed entry is written back unchanged. `marks/1` reads the marks a
  client keeps.
  """

  alias Halyard.{Action, Block}

  @max_marks 256
  @max_label 256
  @max_quote 1000
  @max_context 32

  @typedoc "A kept mark. `start` and `end` are code point offsets into the block's `text` prop."
  @type mark :: %{
          id: String.t(),
          start: non_neg_integer(),
          end: pos_integer(),
          label: String.t(),
          class: String.t()
        }

  @doc """
  Returns the marks a client keeps for the block, in order (spec 3.1). It
  returns `[]` when the block's `text` prop is absent or not a string, or
  when `marks` is not a list.
  """
  @spec marks(Block.t()) :: [mark()]
  def marks(%Block{props: props, marks: list}) when is_list(list) do
    case props do
      %{"text" => text} when is_binary(text) ->
        n = code_points(text)

        list
        |> Enum.take(@max_marks)
        |> Enum.flat_map(fn e ->
          case read(e) do
            {:ok, m} when m.start >= 0 and m.end > m.start and m.end <= n ->
              l = code_points(m.label)
              if l >= 1 and l <= @max_label, do: [m], else: []

            _ ->
              []
          end
        end)

      _ ->
        []
    end
  end

  def marks(%Block{}), do: []

  @doc """
  Returns the ids that count for `duplicate_id`: every entry's `id` that
  is a non-empty string, kept or not (spec 3.1, 12).
  """
  @spec ids(Block.t()) :: [String.t()]
  def ids(%Block{marks: list}) when is_list(list),
    do: for(%{"id" => id} <- list, is_binary(id) and id != "", do: id)

  def ids(%Block{}), do: []

  defp read(%{"id" => id, "start" => s, "end" => e, "label" => label} = m)
       when is_binary(id) and id != "" and is_binary(label) do
    class = Map.get(m, "class", "")

    with {:ok, s} <- integer(s), {:ok, e} <- integer(e), true <- is_binary(class) do
      {:ok, %{id: id, start: s, end: e, label: label, class: class}}
    else
      _ -> :error
    end
  end

  defp read(_), do: :error

  defp integer(v) when is_integer(v), do: {:ok, v}

  defp integer(v) when is_float(v) and abs(v) <= 9_007_199_254_740_992 do
    if v == Float.round(v), do: {:ok, trunc(v)}, else: :error
  end

  defp integer(_), do: :error

  defp code_points(s), do: s |> String.to_charlist() |> length()

  @doc "Reports whether the action is a quote gesture action (spec 6.4)."
  @spec quote?(Action.t()) :: boolean()
  def quote?(%Action{scope: %{level: "gesture", gesture: "quote"}}), do: true
  def quote?(%Action{}), do: false

  @doc """
  Checks the values of a quote submit (spec 6.4): none at all, or a string
  `quote` of 1 to 1000 code points with string `prefix` and `suffix` of at
  most 32. Other names are the type's to define. It returns the JSON
  pointer of the first bad value, or `nil`.
  """
  @spec quote_problem(map() | nil) :: String.t() | nil
  def quote_problem(values) when values == nil or map_size(values) == 0, do: nil

  def quote_problem(values) do
    q = Map.get(values, "quote")

    cond do
      not is_binary(q) or code_points(q) not in 1..@max_quote ->
        "/values/quote"

      bad = Enum.find(["prefix", "suffix"], &bad_context?(values, &1)) ->
        "/values/" <> bad

      true ->
        nil
    end
  end

  defp bad_context?(values, name) do
    case Map.fetch(values, name) do
      :error -> false
      {:ok, s} when is_binary(s) -> code_points(s) > @max_context
      {:ok, _} -> true
    end
  end
end
