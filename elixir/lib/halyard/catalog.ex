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
  Builds a catalog of the baseline and `manifests` (manifest.md 3). The
  manifests are put in code-point order of their vocabulary. It fails on an
  invalid manifest, a second manifest of a vocabulary, a manifest other
  than the baseline named `halyard`, a missing or cyclic `requires`, and a
  reference to another vocabulary that does not resolve.
  """
  @spec new([Manifest.t()]) :: {:ok, t()} | {:error, String.t()}
  def new(manifests \\ []) do
    with :ok <- check_all(manifests),
         :ok <- check_vocabularies(manifests),
         sorted = Enum.sort_by(manifests, & &1.vocabulary),
         :ok <- check_requires(sorted) do
      by_vocab = Map.new(sorted, &{&1.vocabulary, &1})
      linked = Enum.map(sorted, &link(&1, by_vocab))

      [Halyard.Baseline.manifest() | linked]
      |> Enum.reduce_while({:ok, %__MODULE__{}}, fn m, {:ok, c} ->
        with :ok <- recheck(m), {:ok, c} <- add(c, m) do
          {:cont, {:ok, c}}
        else
          err -> {:halt, err}
        end
      end)
      |> case do
        {:ok, c} ->
          c = %{c | manifests: Enum.reverse(c.manifests)}

          with :ok <- check_refs(c),
               :ok <- check_targets(c),
               :ok <- check_fallbacks(c),
               do: {:ok, c}

        err ->
          err
      end
    end
  end

  defp check_all(ms) do
    Enum.find_value(ms, :ok, fn m ->
      case check_manifest(m) do
        :ok -> nil
        err -> err
      end
    end)
  end

  defp check_vocabularies(ms) do
    Enum.reduce_while(ms, MapSet.new(["halyard"]), fn m, seen ->
      cond do
        m.vocabulary == "halyard" ->
          {:halt, {:error, "manifest: only the baseline is named halyard"}}

        MapSet.member?(seen, m.vocabulary) ->
          {:halt, {:error, "manifest: vocabulary #{m.vocabulary} given twice"}}

        true ->
          {:cont, MapSet.put(seen, m.vocabulary)}
      end
    end)
    |> case do
      {:error, _} = err -> err
      _ -> :ok
    end
  end

  # Every required vocabulary is in the set, and requires has no cycle.
  defp check_requires(ms) do
    by_vocab = Map.new(ms, &{&1.vocabulary, &1})

    missing =
      for m <- ms, r <- m.requires, not Map.has_key?(by_vocab, r), do: {m.vocabulary, r}

    case missing do
      [{v, r} | _] ->
        {:error, "manifest #{v}: requires #{r}, which is not in the set"}

      [] ->
        case Enum.find(ms, &requires_cycle?(by_vocab, &1.vocabulary, MapSet.new())) do
          nil -> :ok
          m -> {:error, "manifest #{m.vocabulary}: requires forms a cycle"}
        end
    end
  end

  defp requires_cycle?(by_vocab, v, path) do
    MapSet.member?(path, v) or
      Enum.any?(by_vocab[v].requires, &requires_cycle?(by_vocab, &1, MapSet.put(path, v)))
  end

  # Gives each manifest the manifests of its requires, themselves linked.
  # requires is acyclic, so this ends.
  defp link(m, by_vocab) do
    %{m | required: Map.new(m.requires, &{&1, link(by_vocab[&1], by_vocab)})}
  end

  # A manifest that refers to other vocabularies is checked again with
  # them, for structs and defaults across manifests.
  defp recheck(%Manifest{requires: []}), do: :ok
  defp recheck(m), do: Manifest.validate(m)

  # Every reference to another vocabulary, other than in appliesTo, names a
  # type of the set of the right kind (manifest.md 3).
  defp check_refs(c) do
    errs =
      for m <- c.manifests,
          {kind, name} <- Manifest.names(m),
          {:ok, t} = Manifest.type(m, kind, name),
          {want, ref} <-
            Enum.map(t.blocks, &{:block, &1}) ++
              Enum.map(t.markup, &{:markup, &1}) ++ Enum.map(t.links, &{:link, &1}),
          TypeName.vocabulary(ref) != m.vocabulary,
          not match?({:ok, {^want, _, _}}, Map.fetch(c.owner, ref)) do
        "manifest: #{kind} #{name}: #{ref} is not a #{want} type of the set"
      end

    case errs do
      [] -> :ok
      [e | _] -> {:error, e}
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

  # Fallback targets across the set (manifest.md 6.1): a target in the set
  # is of the source's kind, the props name its members and cover its core
  # members, and no fallback cycle exists.
  defp check_fallbacks(c) do
    errs =
      for m <- c.manifests,
          k <- [:block, :markup, :link, :region],
          {name, t} <- m |> Manifest.types_of(k) |> Enum.sort_by(&elem(&1, 0)),
          t != nil,
          f <- t.fallback || [],
          f != nil,
          err = check_fallback(c, k, name, f),
          err != nil,
          do: err

    cycle =
      Enum.find(types(c), fn {_k, name} -> cyclic?(c, name, MapSet.new()) end)

    case {errs, cycle} do
      {[e | _], _} -> {:error, e}
      {[], {k, name}} -> {:error, "manifest: #{k} #{name}: fallback cycle"}
      {[], nil} -> :ok
    end
  end

  defp check_fallback(c, k, name, f) do
    where = "manifest: #{k} #{name}: fallback to #{f.to}"

    case Map.fetch(c.owner, f.to) do
      :error ->
        "#{where}: target is not in the set"

      {:ok, {kind, _, _}} when kind != k ->
        "#{where}: target is a #{kind}"

      {:ok, {_, _, t}} ->
        unknown =
          f.props |> Map.keys() |> Enum.sort() |> Enum.find(&(Map.get(t.props, &1) == nil))

        missing =
          t.props
          |> Enum.sort_by(&elem(&1, 0))
          |> Enum.find(fn {p, mem} ->
            mem != nil and Manifest.Member.core?(mem) and Map.get(f.props, p) == nil
          end)

        cond do
          unknown -> "#{where}: #{unknown} is not a member of the target"
          missing -> "#{where}: core member #{elem(missing, 0)} is not given"
          true -> nil
        end
    end
  end

  defp cyclic?(c, name, path) do
    if MapSet.member?(path, name) do
      true
    else
      case Map.fetch(c.owner, name) do
        {:ok, {_, _, t}} ->
          path = MapSet.put(path, name)
          Enum.any?(t.fallback || [], &(&1 != nil and cyclic?(c, &1.to, path)))

        :error ->
          false
      end
    end
  end

  @max_route 4
  @max_applications 8

  @doc "The most steps of a fallback route (manifest.md 6.4)."
  def max_route, do: @max_route

  @doc "The most entry applications per item (manifest.md 6.4)."
  def max_applications, do: @max_applications

  @typedoc "One step of a fallback route: the source type, the target type and the manifest entry."
  @type step :: %{from: String.t(), to: String.t(), entry: Manifest.Fallback.t()}

  @doc """
  Returns the candidate routes of the type named `name` for `caps`, in the
  order a server tries them (manifest.md 6.4). It is `[]` when the caps
  render the type or it has no fallback.
  """
  @spec candidates(t(), String.t(), Halyard.Caps.t()) :: [[step()]]
  def candidates(%__MODULE__{} = c, name, caps) do
    if Halyard.Caps.has?(caps, name),
      do: [],
      else: candidates(c, name, caps, @max_route, @max_applications)
  end

  # Returns at most `limit` candidate routes of `name` within `budget`
  # steps. A server never tries more than max_applications routes, since
  # each has at least one step.
  defp candidates(_c, _name, _caps, 0, _limit), do: []
  defp candidates(_c, _name, _caps, _budget, 0), do: []

  defp candidates(c, name, caps, budget, limit) do
    case Map.fetch(c.owner, name) do
      {:ok, {_, _, t}} ->
        entries = for f <- t.fallback || [], f != nil, do: f
        step = fn f -> %{from: name, to: f.to, entry: f} end

        direct =
          for(f <- entries, Halyard.Caps.has?(caps, f.to), do: [step.(f)])
          |> Enum.take(limit)

        entries
        |> Enum.reject(&Halyard.Caps.has?(caps, &1.to))
        |> Enum.reduce(direct, fn f, out ->
          left = limit - length(out)

          if left <= 0,
            do: out,
            else: out ++ Enum.map(candidates(c, f.to, caps, budget - 1, left), &[step.(f) | &1])
        end)

      :error ->
        []
    end
  end

  @doc "Reports whether the catalog declares the fallback step `from -> to` and `from` is of kind `kind`."
  @spec declares?(t(), Manifest.kind(), String.t(), String.t()) :: boolean()
  def declares?(%__MODULE__{owner: owner}, kind, from, to) do
    case Map.fetch(owner, from) do
      {:ok, {^kind, _, t}} -> Enum.any?(t.fallback || [], &(&1 != nil and &1.to == to))
      _ -> false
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
    case Map.fetch(owner, name) do
      {:ok, {kind, _m, t}} -> {:ok, kind, t}
      :error -> :error
    end
  end

  @doc "Reports whether `name` is a decoration of the catalog that applies to an item of `kind` and type `typ`."
  @spec decoration_applies?(t(), String.t(), Manifest.kind() | :page, String.t()) :: boolean()
  def decoration_applies?(c, name, kind, typ) do
    case lookup(c, name) do
      {:ok, :decoration, t} -> Manifest.Type.applies?(t, kind, typ)
      _ -> false
    end
  end

  @doc "Decodes props against the type of kind `kind` named `name`. `:error` when there is no such type of that kind."
  @spec decode(t(), Manifest.kind(), String.t(), term()) :: {:ok, Manifest.Result.t()} | :error
  def decode(%__MODULE__{owner: owner}, kind, name, props) do
    case Map.fetch(owner, name) do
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
    case Map.fetch(owner, block_type) do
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
