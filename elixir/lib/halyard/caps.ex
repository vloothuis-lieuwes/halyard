defmodule Halyard.Caps do
  @moduledoc """
  The set of type names a client renders (spec 18). The baseline types are
  always implied. `%Halyard.Caps{}` is the baseline only.
  """

  alias Halyard.TypeName

  @max_bytes 4096
  @max_names 256

  defstruct names: MapSet.new()

  @type t :: %__MODULE__{names: MapSet.t(String.t())}

  @doc "The most bytes a caps value may have."
  def max_bytes, do: @max_bytes

  @doc "The most names a caps value may have."
  def max_names, do: @max_names

  @doc """
  Parses a comma-separated caps value (spec 18.2). The empty string is the
  baseline only. The error never holds the value.
  """
  @spec parse(String.t()) :: {:ok, t()} | {:error, :bad_caps}
  def parse(""), do: {:ok, %__MODULE__{}}

  def parse(s) when is_binary(s) do
    if byte_size(s) > @max_bytes or commas(s) >= @max_names,
      do: {:error, :bad_caps},
      else: new(String.split(s, ","))
  end

  def parse(_), do: {:error, :bad_caps}

  defp commas(s), do: length(:binary.matches(s, ","))

  @doc "Returns caps for `names`. Every name must be a type name."
  @spec new([String.t()]) :: {:ok, t()} | {:error, :bad_caps}
  def new(names) do
    Enum.reduce_while(names, {:ok, MapSet.new()}, fn n, {:ok, acc} ->
      case TypeName.parse(n) do
        {:ok, _} -> {:cont, {:ok, MapSet.put(acc, TypeName.canonical(n))}}
        :error -> {:halt, {:error, :bad_caps}}
      end
    end)
    |> case do
      {:ok, set} -> {:ok, %__MODULE__{names: set}}
      err -> err
    end
  end

  @doc "Reports whether the client renders the type `name`. Baseline types are always rendered."
  @spec has?(t(), String.t()) :: boolean()
  def has?(%__MODULE__{names: names}, name) do
    n = TypeName.canonical(name)

    MapSet.member?(names, n) or
      match?({:ok, _, _}, Halyard.Catalog.lookup(Halyard.Catalog.baseline(), n))
  end

  @doc "Returns the names given, canonical and sorted, without the implied baseline."
  @spec names(t()) :: [String.t()]
  def names(%__MODULE__{names: names}), do: Enum.sort(names)

  @doc "Formats the caps as sent on the wire."
  @spec to_string(t()) :: String.t()
  def to_string(caps), do: Enum.join(names(caps), ",")

  @doc """
  Returns the caps value for `names`: canonical, sorted, without duplicates.
  Invalid names are kept as given, so a server refuses them.
  """
  @spec format([String.t()]) :: String.t()
  def format(names),
    do: names |> Enum.map(&TypeName.canonical/1) |> Enum.uniq() |> Enum.sort() |> Enum.join(",")

  @doc "Returns the names of the baseline types, sorted."
  @spec baseline_names() :: [String.t()]
  def baseline_names,
    do:
      Halyard.Baseline.manifest()
      |> Halyard.Manifest.names()
      |> Enum.map(&elem(&1, 1))
      |> Enum.sort()
end
