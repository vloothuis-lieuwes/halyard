defmodule Halyard.Upload do
  @moduledoc "Uploads for file inputs and the relation input path (spec 6.5.2, 11.1)."

  @doc "The caps name of a client that uploads files for file inputs."
  @spec cap() :: String.t()
  def cap, do: "upload@1"

  @doc "The header an upload carries, with the value `1`."
  @spec header() :: String.t()
  def header, do: "halyard-upload"

  @doc """
  Returns the path a relation input with `source` fetches for the typed
  text: `source` with the query `q=text` added as a query form adds it.
  Returns nil when `source` is not a path a client may follow, holds `#`,
  or the result is longer than 2048 bytes.
  """
  @spec relation_path(String.t(), String.t()) :: String.t() | nil
  def relation_path(source, text) do
    max = Halyard.Query.max_path()

    cond do
      not Halyard.Nav.valid_path?(source) or String.contains?(source, "#") or
          not String.valid?(text) ->
        nil

      text == "" ->
        if byte_size(source) <= max, do: source

      byte_size(source) + byte_size(text) + 3 > max ->
        nil

      true ->
        sep = if String.contains?(source, "?"), do: "&", else: "?"
        out = source <> sep <> "q=" <> Halyard.Resolver.escape(text)
        if byte_size(out) <= max, do: out
    end
  end

  @doc """
  Returns the create controls of a relation input for the search text
  (spec 6.5.2) as `%{"label" => ..., "path" => ...}` maps: each entry's
  `to` with the text as `q`, built as for `source`. Entries with an empty
  label or a path a client may not follow are left out.
  """
  @spec create_entries([map()], String.t()) :: [map()]
  def create_entries(create, text) do
    for %{"label" => label, "to" => to} <- create,
        is_binary(label) and label != "" and is_binary(to),
        path = relation_path(to, text),
        path != nil,
        do: %{"label" => label, "path" => path}
  end

  @doc """
  Returns the entries of a Markdown input's `suggest` a client uses (spec
  6.5.2): an ASCII punctuation trigger, once, and a usable source.
  """
  @spec suggest_entries([map()]) :: [map()]
  def suggest_entries(suggest) do
    suggest
    |> Enum.reduce([], fn
      %{"trigger" => <<c>> = t, "source" => source}, acc when is_binary(source) ->
        if trigger?(c) and not Enum.any?(acc, &(&1["trigger"] == t)) and
             relation_path(source, "") != nil,
           do: [%{"trigger" => t, "source" => source} | acc],
           else: acc

      _, acc ->
        acc
    end)
    |> Enum.reverse()
  end

  defp trigger?(c), do: c in ?!..?/ or c in ?:..?@ or c in ?[..?` or c in ?{..?~

  @max_query 64
  @max_insert 1024

  @doc """
  Returns the query before the caret, which counts code points, in text
  (spec 6.5.2): `%{"trigger", "query", "start"}`, or nil. `entries` are the
  ones `suggest_entries/1` keeps.
  """
  @spec suggest_query([map()], String.t(), integer()) :: map() | nil
  def suggest_query(entries, text, caret) do
    cps = String.to_charlist(text)

    if caret < 1 or caret > length(cps) do
      nil
    else
      # The word before the caret, scanned back at most one character past
      # the longest query and its trigger.
      word =
        cps
        |> Enum.take(caret)
        |> Enum.reverse()
        |> Enum.take(@max_query + 2)
        |> Enum.take_while(&(&1 not in [?\s, ?\t, ?\n, ?\r]))

      n = length(word)

      with true <- n > 0 and n <= @max_query + 1,
           [t | rest] = Enum.reverse(word),
           %{} = e <- Enum.find(entries, &(&1["trigger"] == <<t::utf8>>)) do
        %{"trigger" => e["trigger"], "query" => List.to_string(rest), "start" => caret - n}
      else
        _ -> nil
      end
    end
  end

  @doc """
  Returns the choices of a suggestion page (spec 6.5.2) as `%{"value",
  "label", "insert"}` maps: blocks whose props hold a string `insert`,
  without control characters, of 1 to 1024 code points.
  """
  @spec suggest_choices(Halyard.Page.t()) :: [map()]
  def suggest_choices(%Halyard.Page{blocks: blocks}) do
    for b <- blocks,
        raw = (b.props || %{})["insert"],
        is_binary(raw),
        cps = raw |> String.to_charlist() |> Enum.reject(&control?/1),
        cps != [] and length(cps) <= @max_insert,
        label = Halyard.Block.name(b),
        label != nil,
        do: %{"value" => b.id, "label" => label, "insert" => List.to_string(cps)}
  end

  defp control?(c), do: c <= 0x1F or c in 0x7F..0x9F
end
