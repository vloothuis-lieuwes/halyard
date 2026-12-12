defmodule Halyard.Search do
  @moduledoc """
  Searching items from the shell (spec 10.5): the path a client fetches
  for the typed text, and the results it shows from the search page.
  """

  alias Halyard.{Block, Nav, Resolver, Shell, Upload}

  @max_results 20
  @ascii_space ~r/\A[\t\n\f\r ]+|[\t\n\f\r ]+\z/

  @doc "The most results a client shows from a search page."
  @spec max_results() :: pos_integer()
  def max_results, do: @max_results

  @doc """
  Returns the path a client fetches for the typed text: the shell's
  `search` with the text, trimmed of ASCII white space, as query `q`.
  Returns nil when the shell has no usable search path, the trimmed text
  is empty, or the path is longer than 2048 bytes.
  """
  @spec path(Shell.t() | nil, String.t()) :: String.t() | nil
  def path(%Shell{search: search}, text) when is_binary(search) and is_binary(text) do
    case String.replace(text, @ascii_space, "") do
      "" -> nil
      t -> Upload.relation_path(search, t)
    end
  end

  def path(_shell, _text), do: nil

  @doc """
  Returns the results of a search page, in block order, at most
  `max_results/0`: maps with `"path"`, `"label"` and, when there is one,
  `"detail"`. A block gives the filled `to` of its first block action of
  kind `open` whose filled `to` is a path a client may follow.
  """
  @spec results(Resolver.t()) :: [%{String.t() => String.t()}]
  def results(%Resolver{} = r) do
    r.page.blocks
    |> Stream.map(&result(r, &1))
    |> Stream.reject(&is_nil/1)
    |> Enum.take(@max_results)
  end

  # A block without a label gives no result: ids are never shown (spec 3).
  defp result(_r, %Block{label: label}) when label in [nil, ""], do: nil

  defp result(r, %Block{} = b) do
    to =
      r
      |> Resolver.block_actions(b.id)
      |> Enum.find_value(fn a ->
        with true <- a.kind == "open" and a.scope.level == "block",
             {:ok, to} <- Resolver.fill(r, a, b.id, ""),
             true <- Nav.valid_path?(to) do
          to
        else
          _ -> nil
        end
      end)

    if to, do: put_detail(%{"path" => to, "label" => Block.name(b)}, b)
  end

  defp put_detail(res, %Block{type: "halyard.entry@1", props: %{"text" => t}})
       when is_binary(t) and t != "",
       do: Map.put(res, "detail", t)

  defp put_detail(res, _b), do: res
end
