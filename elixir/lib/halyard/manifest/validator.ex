defmodule Halyard.Manifest.Validator do
  @moduledoc false
  # The rules of manifest.md section 2, in the order Go checks them.

  alias Halyard.Manifest
  alias Halyard.Manifest.{Decoder, Expr, Member, MemberType}
  alias Halyard.TypeName

  @max_default_values 10_000
  @max_total_default_values 100_000
  @name_hint "Use lowercase letters, digits and hyphens, starting with a letter."
  @struct_name_hint @name_hint <> " Scalar type names and \"list\" are taken."
  @member_hint "Use letters and digits, starting with a lowercase letter, such as \"dueDate\"."

  def max_default_values, do: @max_default_values

  # Returns the problems as maps with :where, :message and :hint. The hint
  # is for people and is not part of the error text that Go also writes.
  def problems(%Manifest{} = m) do
    Process.put(:halyard_cyclic, cycle(m) != nil)
    Process.put(:halyard_sizes, %{})
    Process.put(:halyard_total, 0)

    try do
      check(m)
    after
      Process.delete(:halyard_cyclic)
      Process.delete(:halyard_sizes)
      Process.delete(:halyard_total)
    end
  end

  def errors(%Manifest{} = m) do
    for p <- problems(m), do: "manifest #{m.vocabulary}: #{p.where}: #{p.message}"
  end

  defp check(m) do
    errs = top(m, [])

    errs =
      m.structs
      |> sorted()
      |> Enum.reduce(errs, fn {name, s}, errs -> struct_def(m, name, s, errs) end)

    {errs, _seen} =
      for k <- Manifest.kinds(),
          {name, t} <- sorted(Manifest.types_of(m, k)),
          reduce: {errs, %{}} do
        {errs, seen} -> type_def(m, k, name, t, errs, seen)
      end

    m |> cycles(errs) |> Enum.reverse()
  end

  defp sorted(map), do: map |> Enum.sort_by(&elem(&1, 0))

  defp fail(errs, _m, where, msg, hint \\ nil),
    do: [%{where: where, message: msg, hint: hint} | errs]

  defp top(m, errs) do
    errs =
      if m.halyard_manifest != Manifest.format_version(),
        do:
          fail(
            errs,
            m,
            "halyardManifest",
            "want 1, got #{m.halyard_manifest}",
            ~s(Set "halyardManifest": 1.)
          ),
        else: errs

    errs =
      if TypeName.name?(m.vocabulary),
        do: errs,
        else: fail(errs, m, "vocabulary", "bad name #{inspect(m.vocabulary)}", @name_hint)

    {errs, _} =
      Enum.reduce(m.requires, {errs, MapSet.new()}, fn r, {errs, seen} ->
        errs =
          cond do
            not TypeName.name?(r) -> fail(errs, m, "requires", "bad name #{inspect(r)}")
            r == "halyard" -> fail(errs, m, "requires", "halyard is implied; leave it out")
            r == m.vocabulary -> fail(errs, m, "requires", "lists the manifest's own vocabulary")
            MapSet.member?(seen, r) -> fail(errs, m, "requires", "#{inspect(r)} twice")
            true -> errs
          end

        {errs, MapSet.put(seen, r)}
      end)

    errs
  end

  # A full type name whose vocabulary is the manifest's own, halyard, or in
  # requires (manifest.md 2.1, 2.7).
  defp ref(m, where, what, name, errs) do
    case TypeName.parse(name) do
      :error ->
        fail(
          errs,
          m,
          where,
          "#{what} #{inspect(name)} is not a full type name vocab.name@major",
          "Write it as #{inspect(full_hint(m, name))}."
        )

      {:ok, {v, _, _}} ->
        if v in [m.vocabulary, "halyard" | m.requires],
          do: errs,
          else:
            fail(errs, m, where, "#{what} #{inspect(name)}: vocabulary #{v} is not in requires")
    end
  end

  defp full_hint(m, name) do
    if TypeName.short?(name), do: m.vocabulary <> "." <> name, else: "vocab.name@1"
  end

  defp struct_def(m, name, nil, errs), do: fail(errs, m, "struct " <> name, "null")

  defp struct_def(m, name, s, errs) do
    where = "struct " <> name

    errs =
      if not TypeName.name?(name) or name in MemberType.scalars() or name == "list",
        do: fail(errs, m, where, "bad struct name", @struct_name_hint),
        else: errs

    members(m, where, s.members, s.reserved, errs)
  end

  defp type_def(m, k, name, nil, errs, seen), do: {fail(errs, m, "#{k} #{name}", "null"), seen}

  defp type_def(m, k, name, t, errs, seen) do
    where = "#{k} #{name}"

    errs =
      if TypeName.short?(name),
        do: errs,
        else:
          fail(
            errs,
            m,
            where,
            "type name must be name@major",
            "Write it as #{inspect(major_hint(name))}."
          )

    errs =
      case Map.fetch(seen, name) do
        {:ok, other} ->
          fail(errs, m, where, "name also used by a #{other}", "Give one of them another name.")

        :error ->
          errs
      end

    errs = members(m, where, t.props, t.reserved, errs)
    errs = lens_lists(m, k, where, t, errs)
    errs = applies_to(m, k, where, t, errs)
    {fallbacks(m, k, name, where, t, errs), Map.put(seen, name, k)}
  end

  # A type's fallback list on its own (manifest.md 6.1). The catalog checks
  # targets, members and cycles across manifests.
  defp fallbacks(_m, _k, _name, _where, %{fallback: nil}, errs), do: errs

  defp fallbacks(m, k, _name, where, _t, errs) when k not in [:block, :markup, :link, :region],
    do:
      fail(
        errs,
        m,
        where,
        "only a block type, markup kind, link kind or region type has a fallback",
        ~s(Remove "fallback".)
      )

  defp fallbacks(m, _k, name, where, %{fallback: entries}, errs) do
    errs =
      if entries == [], do: fail(errs, m, where, "fallback is empty; leave it out"), else: errs

    errs =
      if length(entries) > 8,
        do: fail(errs, m, where, "fallback has more than 8 entries"),
        else: errs

    {errs, _} =
      entries
      |> Enum.with_index()
      |> Enum.reduce({errs, MapSet.new()}, fn
        {nil, i}, {errs, seen} ->
          {fail(errs, m, "#{where}: fallback #{i}", "null"), seen}

        {f, i}, {errs, seen} ->
          at = "#{where}: fallback #{i}"

          errs =
            cond do
              not TypeName.valid?(f.to) ->
                ref(m, at, "to", f.to, errs)

              f.to == m.vocabulary <> "." <> name ->
                fail(errs, m, at, "to names the type itself")

              MapSet.member?(seen, f.to) ->
                fail(errs, m, at, "to #{inspect(f.to)} is listed twice")

              true ->
                ref(m, at, "to", f.to, errs)
            end

          errs = if f.label, do: expr(m, at <> ": label", f.label, false, errs), else: errs

          errs =
            f.props
            |> sorted()
            |> Enum.reduce(errs, fn {p, e}, errs ->
              errs =
                if TypeName.member?(p),
                  do: errs,
                  else: fail(errs, m, at, "bad member name #{inspect(p)}", @member_hint)

              expr(m, at <> ": " <> p, e, false, errs)
            end)

          {errs, MapSet.put(seen, f.to)}
      end)

    errs
  end

  defp expr(m, where, nil, _in_each, errs), do: fail(errs, m, where, "null expression")

  defp expr(m, where, e, in_each, errs) do
    set =
      Enum.count(
        [
          e.value != :absent,
          e.from != nil,
          e.template != nil,
          e.each != nil,
          e.object != nil
        ],
        & &1
      )

    if set != 1 do
      fail(
        errs,
        m,
        where,
        "an expression has exactly one of value, from, template, each and object"
      )
    else
      errs =
        if (e.map != nil or e.else != :absent) and e.from == nil,
          do: fail(errs, m, where, "map and else belong to from"),
          else: errs

      errs =
        if e.else != :absent and e.map == nil,
          do: fail(errs, m, where, "else needs map"),
          else: errs

      errs =
        if e.to != nil and e.each == nil,
          do: fail(errs, m, where, "to belongs to each"),
          else: errs

      expr_body(m, where, e, in_each, errs)
    end
  end

  defp expr_body(m, where, %{from: p}, _in_each, errs) when is_binary(p),
    do: pointer(m, where, p, errs)

  defp expr_body(m, where, %{template: t}, _in_each, errs) when is_binary(t) do
    Enum.reduce(Expr.check_template(t), errs, fn
      {:pointer, p}, errs -> pointer(m, where, p, errs)
      :unclosed, errs -> fail(errs, m, where, "template has an unclosed {", "Write {{ for {.")
      :lone, errs -> fail(errs, m, where, "template has a lone }; write }}")
    end)
  end

  defp expr_body(m, where, %{each: p} = e, in_each, errs) when is_binary(p) do
    errs = pointer(m, where, p, errs)
    errs = if in_each, do: fail(errs, m, where, "each inside each"), else: errs

    if e.to == nil,
      do: fail(errs, m, where, "each needs to"),
      else: expr(m, where <> ": to", e.to, true, errs)
  end

  defp expr_body(m, where, %{object: o}, in_each, errs) when is_map(o) do
    o
    |> sorted()
    |> Enum.reduce(errs, fn {k, x}, errs -> expr(m, where <> ": " <> k, x, in_each, errs) end)
  end

  defp expr_body(_m, _where, _e, _in_each, errs), do: errs

  defp pointer(m, where, p, errs) do
    if Expr.pointer?(p),
      do: errs,
      else:
        fail(
          errs,
          m,
          where,
          "bad JSON pointer #{inspect(p)}",
          ~s(Start with "/", such as "/props/title". Write ~0 for ~ and ~1 for /.)
        )
  end

  defp applies_to(_m, _k, _where, %{applies_to: nil}, errs), do: errs

  defp applies_to(m, k, where, _t, errs) when k != :decoration,
    do: fail(errs, m, where, "only a decoration has appliesTo", ~s(Remove "appliesTo".))

  defp applies_to(m, _k, where, %{applies_to: targets}, errs) do
    errs =
      if targets == [],
        do: fail(errs, m, where, "appliesTo is empty; leave it out to apply to everything"),
        else: errs

    {errs, _} =
      Enum.reduce(targets, {errs, MapSet.new()}, fn a, {errs, seen} ->
        errs =
          cond do
            MapSet.member?(seen, a) ->
              fail(errs, m, where, "appliesTo lists #{inspect(a)} twice")

            a in ["block", "markup", "page"] ->
              errs

            not TypeName.valid?(a) ->
              fail(
                errs,
                m,
                where,
                "appliesTo entry #{inspect(a)} is neither block, markup, page nor a full type name vocab.name@major"
              )

            true ->
              errs
          end

        {errs, MapSet.put(seen, a)}
      end)

    errs
  end

  defp lens_lists(m, k, where, t, errs) do
    lists = t.blocks ++ t.markup ++ t.links

    errs =
      if k != :lens and lists != [],
        do:
          fail(
            errs,
            m,
            where,
            "only a lens lists types",
            ~s(Remove "blocks", "markup" and "links".)
          ),
        else: errs

    Enum.reduce(lists, errs, fn n, errs -> ref(m, where, "listed type", n, errs) end)
  end

  defp members(m, where, ms, reserved, errs) do
    errs =
      ms
      |> sorted()
      |> Enum.reduce(errs, fn {name, mem}, errs ->
        member(m, where <> ": " <> name, name, mem, errs)
      end)

    {errs, _} =
      Enum.reduce(reserved, {errs, MapSet.new()}, fn r, {errs, seen} ->
        errs =
          cond do
            not TypeName.member?(r) ->
              fail(errs, m, where, "bad reserved name #{inspect(r)}")

            MapSet.member?(seen, r) ->
              fail(errs, m, where, "reserved name #{inspect(r)} twice")

            Map.get(ms, r) != nil ->
              fail(
                errs,
                m,
                where,
                "reserved name #{inspect(r)} is a member",
                "A reserved name was used before. Give the member another name."
              )

            true ->
              errs
          end

        {errs, MapSet.put(seen, r)}
      end)

    errs
  end

  defp member(m, where, _name, nil, errs), do: fail(errs, m, where, "null")

  defp member(m, where, name, mem, errs) do
    errs =
      if TypeName.member?(name),
        do: errs,
        else: fail(errs, m, where, "bad member name", @member_hint)

    case MemberType.parse(mem.type) do
      :error ->
        if String.starts_with?(mem.type, "list<list<") and String.ends_with?(mem.type, ">"),
          do:
            fail(
              errs,
              m,
              where,
              "type #{inspect(mem.type)}: a list of lists is not allowed",
              "Put the inner list in a struct member."
            ),
          else: fail(errs, m, where, "bad type #{inspect(mem.type)}", type_hint(m, mem.type))

      {:ok, {list, base} = t} ->
        errs =
          if mem.role not in ["", "core"],
            do:
              fail(
                errs,
                m,
                where,
                "bad role #{inspect(mem.role)}",
                ~s(Use "role": "core", or leave "role" out.)
              ),
            else: errs

        errs = values(m, where, base, mem.values, errs)

        foreign = foreign_vocabulary(m, base)

        cond do
          foreign != nil and foreign not in m.requires ->
            fail(
              errs,
              m,
              where,
              "struct #{inspect(base)}: vocabulary #{foreign} is not in requires"
            )

          # A struct of a required vocabulary is checked by the catalog.
          foreign != nil and not Map.has_key?(m.required, foreign) ->
            errs

          MemberType.struct?(base) and Manifest.struct_def(m, base) == :error ->
            fail(errs, m, where, "unknown struct #{inspect(base)}", struct_hint(m, base))

          true ->
            defaults(m, where, {list, base}, t, mem, errs)
        end
    end
  end

  # The vocabulary of a qualified struct name when it is neither the
  # manifest's own nor halyard; nil otherwise.
  defp foreign_vocabulary(m, base) do
    case String.split(base, ".", parts: 2) do
      [v, _] when v not in ["halyard"] and v != m.vocabulary -> v
      _ -> nil
    end
  end

  defp values(m, where, base, values, errs) when base != "enum" do
    if values != nil,
      do: fail(errs, m, where, "values on a type that is not an enum", ~s(Remove "values".)),
      else: errs
  end

  defp values(m, where, _base, values, errs) do
    errs =
      if values in [nil, []],
        do: fail(errs, m, where, "an enum needs values", ~s(Add "values": ["a", "b"].)),
        else: errs

    {errs, _} =
      Enum.reduce(values || [], {errs, MapSet.new()}, fn s, {errs, seen} ->
        errs =
          if MapSet.member?(seen, s),
            do: fail(errs, m, where, "value #{inspect(s)} twice"),
            else: errs

        {errs, MapSet.put(seen, s)}
      end)

    errs
  end

  defp defaults(m, where, {list, base}, _t, mem, errs) do
    has = mem.default != :absent
    struct = MemberType.struct?(base)

    cond do
      Member.core?(mem) and has ->
        fail(errs, m, where, "a core member has no default", ~s(Remove "default" or "role".))

      Member.core?(mem) ->
        errs

      struct and not list and has ->
        fail(errs, m, where, "a struct member's default is absent", ~s(Remove "default".))

      struct and not list ->
        errs

      not has ->
        fail(
          errs,
          m,
          where,
          "an optional member needs a default",
          ~s(Add "default": #{zero(list, base, mem.values)}, or "role": "core" to make it required.)
        )

      # Decoding a default of a struct that contains itself never ends. The
      # cycle is reported instead.
      Process.get(:halyard_cyclic) ->
        errs

      true ->
        check_default(m, where, mem, errs)
    end
  end

  defp check_default(m, where, mem, errs) do
    d = Decoder.normalize(mem.default)

    n = size(m, mem, d)
    total = Process.get(:halyard_total) + n
    if n <= @max_default_values, do: Process.put(:halyard_total, total)

    cond do
      n > @max_default_values ->
        fail(
          errs,
          m,
          where,
          "default expands to more than #{@max_default_values} values",
          "Nested defaults count too. Use smaller defaults."
        )

      total > @max_total_default_values ->
        if total - n <= @max_total_default_values,
          do:
            fail(
              errs,
              m,
              where,
              "the defaults expand to more than #{@max_total_default_values} values in total",
              "Nested defaults count too. Use smaller defaults."
            ),
          else: errs

      true ->
        decode_default(m, where, mem, d, errs)
    end
  end

  defp decode_default(m, where, mem, d, errs) do
    case Decoder.value(m, mem, d, "", []) do
      {_, true, []} ->
        errs

      _ ->
        fail(
          errs,
          m,
          where,
          "default does not match the type",
          "Use a default of type #{inspect(mem.type)}."
        )
    end
  end

  # The number of JSON values that x expands to when decoded as mem, nested
  # defaults included, capped at the limit + 1. The manifest has no cycle.
  # The work is proportional to x: the defaults of a struct's members are
  # summed once per struct, and counting stops at the cap.
  defp size(m, mem, x) do
    case MemberType.parse(mem.type) do
      {:ok, {true, base}} when is_list(x) ->
        Enum.reduce_while(x, 1, fn item, n ->
          n = capped(n + single(m, base, item))
          if n > @max_default_values, do: {:halt, n}, else: {:cont, n}
        end)

      {:ok, {_, base}} ->
        single(m, base, x)

      :error ->
        1
    end
  end

  defp single(m, base, x) when is_map(x) do
    with true <- MemberType.struct?(base),
         {:ok, s, qualified} <- Manifest.struct_def(m, base) do
      start = capped(1 + defaults_size(m, qualified, s))

      # A given value replaces the member's default, but a bad value falls
      # back to it, so count the larger of the two.
      Enum.reduce_while(x, start, fn {name, given}, n ->
        case Map.get(s.members, name) do
          nil ->
            {:cont, n}

          mem ->
            d = member_default_size(m, qualified, name, mem)
            n = capped(n + max(size(m, mem, given), d) - d)
            if n > @max_default_values, do: {:halt, n}, else: {:cont, n}
        end
      end)
    else
      _ -> 1
    end
  end

  defp single(_m, _base, _x), do: 1

  # The sum of the defaults of a struct's members: what an empty object adds.
  defp defaults_size(m, qualified, s) do
    memo({:struct, qualified}, fn ->
      Enum.reduce(s.members, 0, fn
        {_, nil}, n -> n
        {name, mem}, n -> capped(n + member_default_size(m, qualified, name, mem))
      end)
    end)
  end

  defp member_default_size(m, qualified, name, mem) do
    if not Member.core?(mem) and mem.default != :absent,
      do:
        memo({:member, qualified, name}, fn -> size(m, mem, Decoder.normalize(mem.default)) end),
      else: 0
  end

  defp memo(key, fun) do
    case Map.fetch(Process.get(:halyard_sizes), key) do
      {:ok, n} ->
        n

      :error ->
        n = fun.()
        Process.put(:halyard_sizes, Map.put(Process.get(:halyard_sizes), key, n))
        n
    end
  end

  defp capped(n), do: min(n, @max_default_values + 1)

  defp major_hint(name) do
    case TypeName.parse(name) do
      {:ok, {_v, n, major}} -> "#{n}@#{major}"
      :error -> "name@1"
    end
  end

  defp zero(true, _base, _values), do: "[]"
  defp zero(_, "string", _), do: ~s("")
  defp zero(_, "integer", _), do: "0"
  defp zero(_, "number", _), do: "0"
  defp zero(_, "boolean", _), do: "false"
  defp zero(_, "enum", [v | _]) when is_binary(v), do: inspect(v)
  defp zero(_, _, _), do: ~s("")

  defp type_hint(m, type) do
    base = type |> String.replace_prefix("list<", "") |> String.replace_suffix(">", "")
    known = MemberType.scalars() ++ Enum.sort(Map.keys(m.structs))

    case did_you_mean(base, known) do
      nil ->
        "Use a scalar (#{Enum.join(MemberType.scalars(), ", ")}), a struct name, or list<...> of one."

      s ->
        "Did you mean #{inspect(String.replace(type, base, s, global: false))}?"
    end
  end

  defp struct_hint(m, base) do
    known = Enum.sort(Map.keys(m.structs))

    case did_you_mean(base, MemberType.scalars() ++ known) do
      nil when known == [] -> ~s(Use a scalar type, or add the struct under "structs".)
      nil -> "Known structs: #{Enum.join(known, ", ")}."
      s -> "Did you mean #{inspect(s)}?"
    end
  end

  @doc false
  def did_you_mean(given, candidates) when is_binary(given) do
    candidates
    |> Enum.map(&{String.jaro_distance(given, &1), &1})
    |> Enum.filter(fn {d, _} -> d >= 0.8 end)
    |> Enum.max(fn -> nil end)
    |> case do
      {_, s} -> s
      nil -> nil
    end
  end

  defp cycles(m, errs) do
    case cycle(m) do
      nil ->
        errs

      name ->
        fail(
          errs,
          m,
          "struct " <> name,
          "contains itself",
          "A struct may not contain itself, also not through a list or other structs."
        )
    end
  end

  # Returns the first struct, in name order, that contains itself, or nil.
  defp cycle(m) do
    names = m.structs |> Map.keys() |> Enum.sort()

    Enum.reduce_while(names, %{}, fn name, state ->
      case visit(m, name, state) do
        {true, _} -> {:halt, {:cycle, name}}
        {false, state} -> {:cont, state}
      end
    end)
    |> case do
      {:cycle, name} -> name
      _ -> nil
    end
  end

  # <vocab>.x names a local struct when vocab is the manifest's own.
  defp local(base, m) do
    case String.split(base, ".", parts: 2) do
      [v, rest] when v == m.vocabulary -> rest
      _ -> base
    end
  end

  defp visit(m, name, state) do
    case Map.get(state, name) do
      1 ->
        {true, state}

      2 ->
        {false, state}

      nil ->
        state = Map.put(state, name, 1)

        members =
          case m.structs[name] do
            nil -> []
            s -> Map.values(s.members)
          end

        Enum.reduce_while(members, {false, state}, fn mem, {false, state} ->
          with %Member{} <- mem,
               {:ok, {_, base}} <- MemberType.parse(mem.type),
               base = local(base, m),
               true <- MemberType.struct?(base) and m.structs[base] != nil do
            case visit(m, base, state) do
              {true, state} -> {:halt, {true, state}}
              {false, state} -> {:cont, {false, state}}
            end
          else
            _ -> {:cont, {false, state}}
          end
        end)
        |> case do
          {true, state} -> {true, state}
          {false, state} -> {false, Map.put(state, name, 2)}
        end
    end
  end
end
