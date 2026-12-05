defmodule Halyard.Caps do
  @moduledoc """
  The set of type names a client renders (spec 18.2). The baseline types are
  always implied. `%Halyard.Caps{}` is the baseline only.

  A caps value is a list or a token. A value that contains `@` is a list of
  type names and core caps, such as `edit@1,halyard-ui.card@1`; any other
  non-empty value is a token (18.2.2), which a server resolves with
  `Halyard.Caps.Store`.
  """

  alias Halyard.TypeName

  @max_bytes 4096
  @max_names 256
  @max_post_bytes 65_536
  @max_post_names 1024
  @core ~w(edit@1 nav@1 many@1 upload@1)
  @token ~r/\A[A-Za-z0-9_:-]{1,64}\z/

  defstruct names: MapSet.new()

  @type t :: %__MODULE__{names: MapSet.t(String.t())}

  @doc "The most bytes a caps list may have."
  def max_bytes, do: @max_bytes

  @doc "The most names a caps list may have."
  def max_names, do: @max_names

  @doc "The most bytes of a `POST {base}/caps` body."
  def max_post_bytes, do: @max_post_bytes

  @doc "The most names of a `POST {base}/caps` body."
  def max_post_names, do: @max_post_names

  @doc "The core caps this library knows (spec 18.2.1)."
  def core, do: @core

  @doc """
  Parses a caps value from a query (spec 18.2): `{:list, caps}` for a list
  or the empty value, `{:token, token}` for a token. The error never holds
  the value.
  """
  @spec parse_value(term()) :: {:ok, {:list, t()} | {:token, String.t()}} | {:error, :bad_caps}
  def parse_value(s) when is_binary(s) do
    cond do
      s == "" or String.contains?(s, "@") ->
        with {:ok, caps} <- parse(s), do: {:ok, {:list, caps}}

      Regex.match?(@token, s) ->
        {:ok, {:token, s}}

      true ->
        {:error, :bad_caps}
    end
  end

  def parse_value(_), do: {:error, :bad_caps}

  @doc """
  Parses a comma-separated caps list (spec 18.2.1). The empty string is the
  baseline only. Unknown core caps are left out. The error never holds the
  value.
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

  @doc """
  Returns caps for `names`. Every name must be a type name or a bare core
  cap `name@major`; unknown core caps are left out.
  """
  @spec new([String.t()]) :: {:ok, t()} | {:error, :bad_caps}
  def new(names) when is_list(names) do
    Enum.reduce_while(names, {:ok, MapSet.new()}, fn n, {:ok, acc} ->
      cond do
        TypeName.valid?(n) -> {:cont, {:ok, MapSet.put(acc, n)}}
        n in @core -> {:cont, {:ok, MapSet.put(acc, n)}}
        TypeName.short?(n) -> {:cont, {:ok, acc}}
        true -> {:halt, {:error, :bad_caps}}
      end
    end)
    |> case do
      {:ok, set} -> {:ok, %__MODULE__{names: set}}
      err -> err
    end
  end

  def new(_), do: {:error, :bad_caps}

  @doc "Reports whether every name is a type name or a bare `name@major`."
  @spec valid_names?(term()) :: boolean()
  def valid_names?(names) when is_list(names),
    do: Enum.all?(names, &(TypeName.valid?(&1) or TypeName.short?(&1)))

  def valid_names?(_), do: false

  @doc "Reports whether the client renders the type `name`. Baseline types are always rendered."
  @spec has?(t(), String.t()) :: boolean()
  def has?(%__MODULE__{names: names}, name) do
    MapSet.member?(names, name) or
      match?({:ok, _, _}, Halyard.Catalog.lookup(Halyard.Catalog.baseline(), name))
  end

  @doc "Returns the names given, sorted, without the implied baseline."
  @spec names(t()) :: [String.t()]
  def names(%__MODULE__{names: names}), do: Enum.sort(names)

  @doc "Formats the caps as a list on the wire."
  @spec to_string(t()) :: String.t()
  def to_string(caps), do: Enum.join(names(caps), ",")

  @doc "Returns the caps list for `names`: sorted by code point, without duplicates."
  @spec format([String.t()]) :: String.t()
  def format(names), do: names |> Enum.uniq() |> Enum.sort() |> Enum.join(",")

  @doc """
  Returns the caps hash of `names` (spec 18.2.2): `h:` and the base64url
  form, without padding, of the first 16 bytes of the SHA-256 of the
  formatted list.
  """
  @spec hash([String.t()] | t()) :: String.t()
  def hash(%__MODULE__{} = caps), do: hash(names(caps))

  def hash(names) when is_list(names) do
    <<head::binary-16, _::binary>> = :crypto.hash(:sha256, format(names))
    "h:" <> Base.url_encode64(head, padding: false)
  end

  @doc """
  Returns the token for `posted` given the pinned `profiles`, a map of hash
  to name set (spec 18.2.3): the hash of `posted` when it is pinned, else the
  hash of the largest profile that is a subset of it, ties to the hash first
  in code-point order. The empty profile is always pinned.
  """
  @spec snap(%{optional(String.t()) => MapSet.t(String.t())}, [String.t()] | MapSet.t()) ::
          String.t()
  def snap(profiles, posted) do
    posted = MapSet.new(posted)
    own = hash(MapSet.to_list(posted))

    if Map.has_key?(profiles, own) do
      own
    else
      profiles
      |> Map.put(hash([]), MapSet.new())
      |> Enum.filter(fn {_h, set} -> MapSet.subset?(set, posted) end)
      |> Enum.min_by(fn {h, set} -> {-MapSet.size(set), h} end)
      |> elem(0)
    end
  end

  @doc "Returns the pinned profiles for `lists` of names, keyed by hash. The empty profile is always in it."
  @spec profiles([[String.t()]]) :: %{optional(String.t()) => MapSet.t(String.t())}
  def profiles(lists) do
    lists
    |> Map.new(&{hash(&1), MapSet.new(&1)})
    |> Map.put(hash([]), MapSet.new())
  end

  @doc "Returns the names of the baseline types, sorted."
  @spec baseline_names() :: [String.t()]
  def baseline_names,
    do:
      Halyard.Baseline.manifest()
      |> Halyard.Manifest.names()
      |> Enum.map(&elem(&1, 1))
      |> Enum.sort()
end
