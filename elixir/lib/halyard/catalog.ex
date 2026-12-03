defmodule Halyard.Catalog do
  @moduledoc """
  The set of manifests a server or client uses, the baseline first
  (manifest.md 3).
  """

  alias Halyard.{Manifest, TypeName}
  alias Halyard.Manifest.MemberType

  defstruct manifests: [], owner: %{}

  @type t :: %__MODULE__{manifests: [Manifest.t()], owner: map()}

  @doc """
  Builds a catalog of the baseline and `manifests`. It fails on an invalid
  manifest, a second manifest of a vocabulary, and a type name used twice.
  """
  @spec new([Manifest.t()]) :: {:ok, t()} | {:error, String.t()}
  def new(manifests \\ []) do
    [Halyard.Baseline.manifest() | manifests]
    |> Enum.reduce_while({:ok, %__MODULE__{}, MapSet.new()}, fn m, {:ok, c, vocabularies} ->
      with :ok <- check_manifest(m),
           :ok <- unique(vocabularies, m.vocabulary),
           {:ok, c} <- add(c, m) do
        {:cont, {:ok, c, MapSet.put(vocabularies, m.vocabulary)}}
      else
        err -> {:halt, err}
      end
    end)
    |> case do
      {:ok, c, _} ->
        c = %{c | manifests: Enum.reverse(c.manifests)}
        with :ok <- check_targets(c), do: {:ok, c}

      err ->
        err
    end
  end

  @doc "Like `new/1`, but raises `ArgumentError`."
  @spec new!([Manifest.t()]) :: t()
  def new!(manifests \\ []) do
    case new(manifests) do
      {:ok, c} -> c
      {:error, msg} -> raise ArgumentError, msg
    end
  end

  @doc "Returns the catalog of the baseline only."
  @spec baseline() :: t()
  def baseline do
    case :persistent_term.get({__MODULE__, :baseline}, nil) do
      nil ->
        c = new!([])
        :persistent_term.put({__MODULE__, :baseline}, c)
        c

      c ->
        c
    end
  end

  defp check_manifest(%Manifest{} = m), do: Manifest.validate(m)
  defp check_manifest(_), do: {:error, "manifest: not a manifest"}

  defp unique(vocabularies, v) do
    if MapSet.member?(vocabularies, v),
      do: {:error, "manifest: vocabulary #{v} given twice"},
      else: :ok
  end

  defp add(c, m) do
    m
    |> Manifest.names()
    |> Enum.reduce_while({:ok, c}, fn {kind, name}, {:ok, c} ->
      case Map.fetch(c.owner, name) do
        {:ok, {_, prev, _}} ->
          {:halt, {:error, "manifest: type #{name} is in #{prev.vocabulary} and #{m.vocabulary}"}}

        :error ->
          {:ok, t} = Manifest.type(m, kind, name)
          {:cont, {:ok, %{c | owner: Map.put(c.owner, name, {kind, m, t})}}}
      end
    end)
    |> case do
      {:ok, c} -> {:ok, %{c | manifests: [m | c.manifests]}}
      err -> err
    end
  end

  # A decoration's appliesTo may not name a type of the catalog that is
  # neither a block type nor a markup kind. Names outside the catalog are
  # allowed: another server may define them.
  defp check_targets(c) do
    errs =
      for m <- c.manifests,
          {name, t} <- Enum.sort_by(m.decorations, &elem(&1, 0)),
          a <- t.applies_to || [],
          {kind, _, _} <- [Map.get(c.owner, a)],
          kind not in [:block, :markup] do
        "manifest: decoration #{name} applies to #{kind} #{a}"
      end

    case errs do
      [] -> :ok
      [e | _] -> {:error, e}
    end
  end

  @doc "Returns the manifests, the baseline first."
  @spec manifests(t()) :: [Manifest.t()]
  def manifests(%__MODULE__{manifests: ms}), do: ms

  @doc "Returns every type in catalog order (spec 18.1), as `{kind, name}`."
  @spec types(t()) :: [{Manifest.kind(), String.t()}]
  def types(%__MODULE__{manifests: ms}), do: Enum.flat_map(ms, &Manifest.names/1)

  @doc "Returns the kind and the type named `name`."
  @spec lookup(t(), String.t()) :: {:ok, Manifest.kind(), Manifest.Type.t()} | :error
  def lookup(%__MODULE__{owner: owner}, name) do
    case Map.fetch(owner, TypeName.canonical(name)) do
      {:ok, {kind, _m, t}} -> {:ok, kind, t}
      :error -> :error
    end
  end

  @doc "Reports whether `name` is a decoration of the catalog that applies to an item of `kind` and type `typ`."
  @spec decoration_applies?(t(), String.t(), Manifest.kind(), String.t()) :: boolean()
  def decoration_applies?(c, name, kind, typ) do
    case lookup(c, name) do
      {:ok, :decoration, t} -> Manifest.Type.applies?(t, kind, typ)
      _ -> false
    end
  end

  @doc "Decodes props against the type of kind `kind` named `name`. `:error` when there is no such type of that kind."
  @spec decode(t(), Manifest.kind(), String.t(), term()) :: {:ok, Manifest.Result.t()} | :error
  def decode(%__MODULE__{owner: owner}, kind, name, props) do
    case Map.fetch(owner, TypeName.canonical(name)) do
      {:ok, {^kind, m, _}} -> Manifest.decode(m, kind, name, props)
      _ -> :error
    end
  end

  @doc """
  Returns the member types of a block type's props, with struct names
  qualified by vocabulary, such as `list<halyard.field>`. `:error` when the
  catalog has no such block type.
  """
  @spec prop_types(t(), String.t()) :: {:ok, %{optional(String.t()) => String.t()}} | :error
  def prop_types(%__MODULE__{owner: owner}, block_type) do
    case Map.fetch(owner, TypeName.canonical(block_type)) do
      {:ok, {:block, m, t}} ->
        {:ok, Map.new(t.props, fn {name, mem} -> {name, qualify(m, mem.type)} end)}

      _ ->
        :error
    end
  end

  defp qualify(m, typ) do
    with {:ok, {list, base}} <- MemberType.parse(typ),
         true <- MemberType.struct?(base),
         {:ok, _, q} <- Manifest.struct_def(m, base) do
      if list, do: "list<" <> q <> ">", else: q
    else
      _ -> typ
    end
  end

  @doc "Returns the catalog document (spec 18.1) as JSON values."
  @spec catalog_map(t()) :: map()
  def catalog_map(c) do
    %{"types" => Enum.map(types(c), fn {k, n} -> %{"kind" => Atom.to_string(k), "name" => n} end)}
  end

  @doc "Returns `{\"manifests\": [...]}` with every manifest, the baseline first, as JSON values."
  @spec manifests_map(t()) :: map()
  def manifests_map(c), do: %{"manifests" => Enum.map(c.manifests, &Manifest.to_map/1)}

  @doc "Returns the catalog document (spec 18.1) as JSON text."
  @spec catalog_json(t()) :: String.t()
  def catalog_json(c), do: JSON.encode!(catalog_map(c))

  @doc "Returns the manifests document as JSON text."
  @spec manifests_json(t()) :: String.t()
  def manifests_json(c), do: JSON.encode!(manifests_map(c))
end
