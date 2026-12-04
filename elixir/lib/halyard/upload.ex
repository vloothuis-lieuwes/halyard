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
end
