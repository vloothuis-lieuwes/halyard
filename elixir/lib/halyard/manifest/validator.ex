defmodule Halyard.Manifest.Validator do
  @moduledoc false
  # The rules of manifest.md section 2, in the order Go checks them.

  alias Halyard.Manifest
  alias Halyard.Manifest.{Decoder, Member, MemberType}
  alias Halyard.TypeName

  def errors(%Manifest{} = m) do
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

  defp fail(errs, m, where, msg), do: ["manifest #{m.vocabulary}: #{where}: #{msg}" | errs]

  defp top(m, errs) do
    errs =
      if m.halyard_manifest != Manifest.format_version(),
        do: fail(errs, m, "halyardManifest", "want 1, got #{m.halyard_manifest}"),
        else: errs

    if TypeName.name?(m.vocabulary),
      do: errs,
      else: fail(errs, m, "vocabulary", "bad name #{inspect(m.vocabulary)}")
  end

  defp struct_def(m, name, nil, errs), do: fail(errs, m, "struct " <> name, "null")

  defp struct_def(m, name, s, errs) do
    where = "struct " <> name

    errs =
      if not TypeName.name?(name) or name in MemberType.scalars() or name == "list",
        do: fail(errs, m, where, "bad struct name"),
        else: errs

    members(m, where, s.members, s.reserved, errs)
  end

  defp type_def(m, k, name, nil, errs, seen), do: {fail(errs, m, "#{k} #{name}", "null"), seen}

  defp type_def(m, k, name, t, errs, seen) do
    where = "#{k} #{name}"

    errs =
      if TypeName.canonical?(name),
        do: errs,
        else: fail(errs, m, where, "type name must be name@major")

    errs =
      case Map.fetch(seen, name) do
        {:ok, other} -> fail(errs, m, where, "name also used by a #{other}")
        :error -> errs
      end

    errs = members(m, where, t.props, t.reserved, errs)
    errs = lens_lists(m, k, where, t, errs)
    {applies_to(m, k, where, t, errs), Map.put(seen, name, k)}
  end

  defp applies_to(_m, _k, _where, %{applies_to: nil}, errs), do: errs

  defp applies_to(m, k, where, _t, errs) when k != :decoration,
    do: fail(errs, m, where, "only a decoration has appliesTo")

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

            a in ["block", "markup"] ->
              errs

            not TypeName.canonical?(a) ->
              fail(
                errs,
                m,
                where,
                "appliesTo entry #{inspect(a)} is neither block, markup nor a type name name@major"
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
        do: fail(errs, m, where, "only a lens lists types"),
        else: errs

    Enum.reduce(lists, errs, fn n, errs ->
      if TypeName.parse(n) == :error,
        do: fail(errs, m, where, "bad listed type #{inspect(n)}"),
        else: errs
    end)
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
              fail(errs, m, where, "reserved name #{inspect(r)} is a member")

            true ->
              errs
          end

        {errs, MapSet.put(seen, r)}
      end)

    errs
  end

  defp member(m, where, _name, nil, errs), do: fail(errs, m, where, "null")

  defp member(m, where, name, mem, errs) do
    errs = if TypeName.member?(name), do: errs, else: fail(errs, m, where, "bad member name")

    case MemberType.parse(mem.type) do
      :error ->
        if String.starts_with?(mem.type, "list<list<") and String.ends_with?(mem.type, ">"),
          do: fail(errs, m, where, "type #{inspect(mem.type)}: a list of lists is not allowed"),
          else: fail(errs, m, where, "bad type #{inspect(mem.type)}")

      {:ok, {list, base} = t} ->
        errs =
          if mem.role not in ["", "core"],
            do: fail(errs, m, where, "bad role #{inspect(mem.role)}"),
            else: errs

        errs = values(m, where, base, mem.values, errs)

        if MemberType.struct?(base) and Manifest.struct_def(m, base) == :error do
          fail(errs, m, where, "unknown struct #{inspect(base)}")
        else
          defaults(m, where, {list, base}, t, mem, errs)
        end
    end
  end

  defp values(m, where, base, values, errs) when base != "enum" do
    if values != nil, do: fail(errs, m, where, "values on a type that is not an enum"), else: errs
  end

  defp values(m, where, _base, values, errs) do
    errs = if values in [nil, []], do: fail(errs, m, where, "an enum needs values"), else: errs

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
      Member.core?(mem) and has -> fail(errs, m, where, "a core member has no default")
      Member.core?(mem) -> errs
      struct and not list and has -> fail(errs, m, where, "a struct member's default is absent")
      struct and not list -> errs
      not has -> fail(errs, m, where, "an optional member needs a default")
      true -> check_default(m, where, mem, errs)
    end
  end

  defp check_default(m, where, mem, errs) do
    case Decoder.value(m, mem, Decoder.normalize(mem.default), "", []) do
      {_, true, []} -> errs
      _ -> fail(errs, m, where, "default does not match the type")
    end
  end

  defp cycles(m, errs) do
    names = m.structs |> Map.keys() |> Enum.sort()

    Enum.reduce_while(names, %{}, fn name, state ->
      case visit(m, name, state) do
        {true, _} -> {:halt, {:cycle, name}}
        {false, state} -> {:cont, state}
      end
    end)
    |> case do
      {:cycle, name} -> fail(errs, m, "struct " <> name, "contains itself")
      _ -> errs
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
