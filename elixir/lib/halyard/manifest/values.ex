defmodule Halyard.Manifest.Values do
  @moduledoc """
  Helpers for the code that `Halyard.Vocabulary` defines. They read values from
  `Halyard.Manifest.Result.value`, where each member already has the right
  type, and write values for encoding.
  """

  @doc """
  Decodes `props` against a type of `manifest` and converts the value with
  `from_value`. Returns `{:ok, value, problems}`, or `{:error, value,
  problems}` when a core member is missing or bad.
  """
  @spec decode(Halyard.Manifest.t(), Halyard.Manifest.kind(), String.t(), term(), (term() -> v)) ::
          {:ok | :error, v, [Halyard.Manifest.Problem.t()]}
        when v: term()
  def decode(manifest, kind, name, props, from_value) do
    {:ok, r} = Halyard.Manifest.decode(manifest, kind, name, props)
    {if(r.ok, do: :ok, else: :error), from_value.(r.value), r.problems}
  end

  @doc "Returns `v` as a string, or `\"\"`."
  def string(v) when is_binary(v), do: v
  def string(_), do: ""

  @doc "Returns `v` as an integer, or 0."
  def int(v) when is_integer(v), do: v
  def int(_), do: 0

  @doc "Returns `v` as a number, or 0.0."
  def number(v) when is_number(v), do: v
  def number(_), do: 0.0

  @doc "Returns `v` as a boolean, or false."
  def bool(v) when is_boolean(v), do: v
  def bool(_), do: false

  @doc "Returns `v` as a map, or an empty map."
  def object(v) when is_map(v), do: v
  def object(_), do: %{}

  @doc "Converts a decoded list with `f`. It never returns nil."
  def list(v, f) when is_list(v), do: Enum.map(v, f)
  def list(_, _f), do: []

  @doc "Converts a decoded struct with `f`, or returns nil when it is absent."
  def optional(nil, _f), do: nil
  def optional(v, f), do: f.(v)

  @doc "Encodes a list with `f`."
  def list_value(xs, f) when is_list(xs), do: Enum.map(xs, f)

  @doc "Encodes an optional struct with `f`, or returns nil when it is absent."
  def optional_value(nil, _f), do: nil
  def optional_value(v, f), do: f.(v)

  @doc "Drops the members `keys` from `map` when they are nil."
  def compact(map, keys),
    do: Enum.reduce(keys, map, fn k, m -> if m[k] == nil, do: Map.delete(m, k), else: m end)
end
