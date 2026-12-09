defmodule Halyard.Manifest.MemberType do
  @moduledoc false
  # A parsed member type: {list?, base}. base is a scalar, enum, or a struct
  # name as written.

  @scalars ["string", "integer", "number", "boolean", "enum"]

  def scalars, do: @scalars

  def parse(s) when is_binary(s) do
    {list, inner} =
      case s do
        "list<" <> rest -> {true, rest}
        _ -> {false, s}
      end

    with {:ok, inner} <- close(list, inner),
         false <- String.starts_with?(inner, "list<"),
         true <- valid_base?(inner) do
      {:ok, {list, inner}}
    else
      _ -> :error
    end
  end

  def parse(_), do: :error

  defp close(false, inner), do: {:ok, inner}

  defp close(true, inner) do
    if String.ends_with?(inner, ">"), do: {:ok, String.slice(inner, 0..-2//1)}, else: :error
  end

  def struct?(base), do: base not in @scalars

  defp valid_base?(s) when s in @scalars, do: true

  defp valid_base?(s) do
    case String.split(s, ".", parts: 2) do
      [name] -> Halyard.TypeName.name?(name)
      [v, name] -> Halyard.TypeName.name?(v) and Halyard.TypeName.name?(name)
    end
  end
end

defmodule Halyard.Manifest.Decoder do
  @moduledoc false
  # Tolerant decoding of props (manifest.md 4). Problems are collected in
  # reverse order and turned around at the end.

  alias Halyard.Manifest
  alias Halyard.Manifest.{Member, MemberType, Problem, Result}

  @max_safe 9_007_199_254_740_992
  @cache :halyard_decoded_defaults

  def decode(m, members, props) do
    obj =
      case normalize(props) do
        %{} = o -> o
        _ -> %{}
      end

    # Each default is decoded once per call and then shared, so a default
    # that many objects take costs its size once, not once per object.
    previous = Process.put(@cache, %{})

    try do
      {value, valid, probs} = members(m, members, obj, "", [])
      %Result{value: value, problems: Enum.reverse(probs), ok: valid}
    after
      if previous, do: Process.put(@cache, previous), else: Process.delete(@cache)
    end
  end

  # Decodes v against the members of a struct, as a member of that struct
  # type decodes (manifest.md 4). A value that is not an object is a type
  # problem at "".
  def decode_struct(m, members, v) do
    case normalize(v) do
      %{} = obj ->
        previous = Process.put(@cache, %{})

        try do
          {value, valid, probs} = members(m, members, obj, "", [])
          %Result{value: value, problems: Enum.reverse(probs), ok: valid}
        after
          if previous, do: Process.put(@cache, previous), else: Process.delete(@cache)
        end

      _ ->
        %Result{value: %{}, problems: [%Problem{path: "", code: "type"}], ok: false}
    end
  end

  defp members(m, ms, obj, path, probs) do
    ms
    |> Map.keys()
    |> Enum.sort()
    |> Enum.reduce({%{}, true, probs}, fn name, {out, valid, probs} ->
      mem = ms[name]
      p = path <> "/" <> Halyard.Wire.escape(name)

      {v, good, probs} =
        case Map.fetch(obj, name) do
          {:ok, raw} ->
            value(m, mem, raw, p, probs)

          :error ->
            if Member.core?(mem),
              do: {nil, false, add(probs, p, "missing")},
              else: {nil, false, probs}
        end

      cond do
        good ->
          {Map.put(out, name, v), valid, probs}

        Member.core?(mem) ->
          {out, false, probs}

        true ->
          case default_of(m, mem) do
            {:ok, d} -> {Map.put(out, name, d), valid, probs}
            :none -> {out, valid, probs}
          end
      end
    end)
  end

  defp add(probs, path, code), do: [%Problem{path: path, code: code} | probs]

  @doc false
  def default_of(_m, %Member{default: :absent}), do: :none

  def default_of(m, %Member{default: d} = mem) do
    cache = Process.get(@cache)

    case cache && Map.fetch(cache, {m.vocabulary, mem}) do
      {:ok, result} ->
        result

      _ ->
        result =
          case value(m, mem, normalize(d), "", []) do
            {v, true, _} -> {:ok, v}
            _ -> :none
          end

        if cache,
          do: Process.put(@cache, Map.put(Process.get(@cache), {m.vocabulary, mem}, result))

        result
    end
  end

  @doc false
  def value(m, mem, v, path, probs) do
    case MemberType.parse(mem.type) do
      :error ->
        {nil, false, add(probs, path, "type")}

      {:ok, {false, base}} ->
        single(m, base, mem.values, v, path, probs)

      {:ok, {true, base}} when is_list(v) ->
        {items, probs} =
          v
          |> Enum.with_index()
          |> Enum.reduce({[], probs}, fn {item, i}, {acc, probs} ->
            case single(m, base, mem.values, item, path <> "/" <> Integer.to_string(i), probs) do
              {x, true, probs} -> {[x | acc], probs}
              {_, false, probs} -> {acc, probs}
            end
          end)

        {Enum.reverse(items), true, probs}

      {:ok, {true, _}} ->
        {nil, false, add(probs, path, "type")}
    end
  end

  defp single(_m, "string", _values, v, _path, probs) when is_binary(v), do: {v, true, probs}
  defp single(_m, "boolean", _values, v, _path, probs) when is_boolean(v), do: {v, true, probs}

  defp single(_m, "integer", _values, v, path, probs) do
    case as_integer(v) do
      {:ok, i} -> {i, true, probs}
      :error -> {nil, false, add(probs, path, "type")}
    end
  end

  defp single(_m, "number", _values, v, path, probs) do
    if number?(v), do: {v, true, probs}, else: {nil, false, add(probs, path, "type")}
  end

  defp single(_m, "enum", values, v, path, probs) do
    cond do
      not is_binary(v) -> {nil, false, add(probs, path, "type")}
      v in (values || []) -> {v, true, probs}
      true -> {nil, false, add(probs, path, "value")}
    end
  end

  defp single(_m, base, _values, _v, path, probs) when base in ["string", "boolean"],
    do: {nil, false, add(probs, path, "type")}

  defp single(m, base, _values, v, path, probs) do
    case Manifest.struct_owner(m, base) do
      {:ok, s, _, owner} when is_map(v) -> members(owner, s.members, v, path, probs)
      _ -> {nil, false, add(probs, path, "type")}
    end
  end

  defp as_integer(v) when is_integer(v) and v >= -@max_safe and v <= @max_safe, do: {:ok, v}

  defp as_integer(v) when is_float(v) do
    if trunc(v) == v and abs(v) <= @max_safe, do: {:ok, trunc(v)}, else: :error
  end

  defp as_integer(_), do: :error

  defp number?(v) when is_float(v), do: true

  defp number?(v) when is_integer(v) do
    _ = v * 1.0
    true
  rescue
    ArithmeticError -> false
  end

  defp number?(_), do: false

  @doc false
  # Turns Elixir terms into plain JSON values: string keys, and atoms other
  # than booleans and nil as strings.
  def normalize(v) when is_boolean(v) or is_nil(v) or is_number(v) or is_binary(v), do: v
  def normalize(v) when is_atom(v), do: Atom.to_string(v)
  def normalize(v) when is_list(v), do: Enum.map(v, &normalize/1)

  def normalize(%_{} = s) do
    s |> JSON.encode!() |> JSON.decode!()
  rescue
    _ -> nil
  end

  def normalize(v) when is_map(v), do: Map.new(v, fn {k, x} -> {key(k), normalize(x)} end)
  def normalize(_), do: nil

  defp key(k) when is_binary(k), do: k
  defp key(k) when is_atom(k), do: Atom.to_string(k)
  defp key(k), do: to_string(k)
end
