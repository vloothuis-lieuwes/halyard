defmodule Halyard.DecodeError do
  @moduledoc """
  A JSON value does not have the shape of a Halyard struct. `path` is a JSON
  pointer to the member that is wrong. The error never holds the value.
  """
  defexception [:path]

  @type t :: %__MODULE__{path: String.t()}

  @impl true
  def message(%{path: path}), do: "halyard: bad JSON at #{inspect(path)}"
end

defmodule Halyard.Wire do
  @moduledoc false

  # The field codec behind the wire structs. A struct lists its fields as
  # `key: {json_name, type, mode}`. `mode` is `:always`, `:omitempty` or
  # `:omitnil`, as in the Go struct tags. `:omitnil` leaves a member out only
  # when it is nil, as Go's `omitzero` on a slice: an empty list is written. Types:
  #
  #   :string, :bool, :int  a JSON scalar; null reads as the zero value
  #   :number               a JSON number; null and missing read as nil, so 0 is kept
  #   :props                a JSON object of free data
  #   :any                  any JSON value; omitted only when nil
  #   :raw                  any JSON value, null included; :absent when missing
  #   :target               a string, an object or null
  #   {:list, t}            a list; null reads as []
  #   {:nil_list, t}        a list; null and missing read as nil
  #   {:entries, mod}       a list read entry by entry with `mod.read/1`,
  #                         which never fails; any other value reads as []
  #   {:map, t}             an object of t; null reads as %{}
  #   {:struct, mod}        an object or nil
  #   {:value, mod}         an object; null reads as the zero struct
  #
  # `local: [key: default]` adds struct keys that are never encoded or
  # decoded, as a Go field tagged `json:"-"`.
  #
  # Mode `{:derived, fun}` is a member that is written but never read and
  # has no struct key: the encoder writes `fun.(struct)` unless it is
  # empty, and the decoder ignores the member.

  defmacro __using__(opts) do
    quote bind_quoted: [
            fields: Keyword.fetch!(opts, :fields),
            strict: Keyword.get(opts, :strict, false),
            local: Keyword.get(opts, :local, [])
          ] do
      @wire_fields fields
      @wire_strict strict

      defstruct for(
                  {key, {_name, type, mode}} <- fields,
                  not match?({:derived, _}, mode),
                  do: {key, Halyard.Wire.zero(type)}
                ) ++ local

      @doc """
      Reads the struct from a decoded JSON object. Members it does not know
      are ignored#{if strict, do: " unless the format is strict", else: ""}.
      """
      @spec from_map(term()) :: {:ok, t()} | {:error, Halyard.DecodeError.t()}
      def from_map(map), do: Halyard.Wire.decode(__MODULE__, @wire_fields, @wire_strict, map)

      @doc "Returns the struct as JSON values, leaving out empty optional members."
      @spec to_map(t()) :: map()
      def to_map(%__MODULE__{} = v), do: Halyard.Wire.encode(@wire_fields, v)

      @doc false
      def __wire_fields__, do: @wire_fields

      defimpl JSON.Encoder do
        def encode(v, encoder), do: Halyard.Wire.encode_json(@for.__wire_fields__(), v, encoder)
      end
    end
  end

  @doc false
  def zero(:string), do: ""
  def zero(:bool), do: false
  def zero(:int), do: 0
  def zero(:props), do: %{}
  def zero(:raw), do: :absent
  def zero({:list, _}), do: []
  def zero({:entries, _}), do: []
  def zero({:map, _}), do: %{}
  def zero({:value, mod}), do: struct(mod)
  def zero(_), do: nil

  @doc false
  def decode(mod, fields, strict, map) when is_map(map) and not is_struct(map) do
    with :ok <- check_known(strict, fields, map) do
      fields
      |> Enum.reject(fn {_, {_, _, mode}} -> match?({:derived, _}, mode) end)
      |> Enum.reduce_while({:ok, %{}}, fn {key, {name, type, _}}, {:ok, acc} ->
        case read(type, Map.fetch(map, name)) do
          {:ok, v} -> {:cont, {:ok, Map.put(acc, key, v)}}
          {:error, path} -> {:halt, {:error, "/" <> escape(name) <> path}}
        end
      end)
      |> case do
        {:ok, acc} -> {:ok, struct(mod, acc)}
        {:error, path} -> {:error, %Halyard.DecodeError{path: path}}
      end
    end
  end

  def decode(_mod, _fields, _strict, _value), do: {:error, %Halyard.DecodeError{path: ""}}

  defp check_known(false, _fields, _map), do: :ok

  defp check_known(true, fields, map) do
    known = MapSet.new(fields, fn {_, {name, _, _}} -> name end)

    case Enum.find(Map.keys(map) |> Enum.sort(), &(not MapSet.member?(known, &1))) do
      nil -> :ok
      name -> {:error, %Halyard.DecodeError{path: "/" <> escape(name)}}
    end
  end

  defp read(:raw, :error), do: {:ok, :absent}
  defp read(:raw, {:ok, v}), do: {:ok, v}
  defp read(type, :error), do: {:ok, missing(type)}
  defp read(type, {:ok, v}), do: value(type, v)

  defp missing({:value, mod}), do: struct(mod)
  defp missing(type), do: zero(type)

  defp value(type, nil), do: {:ok, missing(type)}
  defp value(:string, v) when is_binary(v), do: {:ok, v}
  defp value(:bool, v) when is_boolean(v), do: {:ok, v}
  defp value(:int, v) when is_integer(v), do: {:ok, v}
  defp value(:number, v) when is_number(v), do: {:ok, v}
  defp value(:props, v) when is_map(v) and not is_struct(v), do: {:ok, v}
  defp value(:any, v), do: {:ok, v}
  defp value(:target, v) when is_binary(v) or (is_map(v) and not is_struct(v)), do: {:ok, v}
  defp value({:list, t}, v) when is_list(v), do: list(t, v)
  defp value({:nil_list, t}, v) when is_list(v), do: list(t, v)
  defp value({:entries, mod}, v) when is_list(v), do: {:ok, Enum.map(v, &mod.read/1)}
  defp value({:entries, _mod}, _v), do: {:ok, []}

  defp value({:map, t}, v) when is_map(v) and not is_struct(v) do
    Enum.reduce_while(v, {:ok, %{}}, fn {k, x}, {:ok, acc} ->
      case value(t, x) do
        {:ok, y} -> {:cont, {:ok, Map.put(acc, k, y)}}
        {:error, path} -> {:halt, {:error, "/" <> escape(k) <> path}}
      end
    end)
  end

  defp value({kind, mod}, v) when kind in [:struct, :value] and is_map(v) and not is_struct(v) do
    case mod.from_map(v) do
      {:ok, s} -> {:ok, s}
      {:error, %Halyard.DecodeError{path: path}} -> {:error, path}
    end
  end

  defp value(_type, _v), do: {:error, ""}

  defp list(t, items) do
    items
    |> Enum.with_index()
    |> Enum.reduce_while({:ok, []}, fn {x, i}, {:ok, acc} ->
      case value(t, x) do
        {:ok, y} -> {:cont, {:ok, [y | acc]}}
        {:error, path} -> {:halt, {:error, "/#{i}" <> path}}
      end
    end)
    |> case do
      {:ok, acc} -> {:ok, Enum.reverse(acc)}
      err -> err
    end
  end

  @doc false
  def encode(fields, v) do
    Enum.reduce(fields, %{}, fn {key, {name, type, mode}}, acc ->
      x = fetch(v, key, mode)

      if omit?(mode, type, x),
        do: acc,
        else: Map.put(acc, name, out(type, x))
    end)
  end

  @doc false
  # Writes the members in field order, as Go writes struct fields. Nested
  # structs go through their own encoder.
  def encode_json(fields, v, encoder) do
    members =
      for {key, {name, type, mode}} <- fields,
          x = fetch(v, key, mode),
          not omit?(mode, type, x) do
        [encoder.(name, encoder), ?:, encoder.(json_value(type, x), encoder)]
      end

    [?{, Enum.intersperse(members, ?,), ?}]
  end

  defp omit?(:always, _type, _x), do: false
  defp omit?(:omitnil, _type, x), do: x == nil
  defp omit?(_mode, type, x), do: empty?(type, x)

  defp fetch(v, _key, {:derived, fun}), do: apply(v.__struct__, fun, [v])
  defp fetch(v, key, _mode), do: Map.fetch!(v, key)

  defp json_value({:value, mod}, nil), do: struct(mod)
  defp json_value({:nil_list, _}, nil), do: []
  defp json_value(_type, x), do: x

  defp empty?(:any, x), do: x == nil
  defp empty?(:raw, x), do: x == :absent
  defp empty?(:target, x), do: x == nil
  defp empty?(:number, x), do: x == nil
  defp empty?(_type, x), do: x in [nil, "", false, 0, [], %{}]

  defp out({kind, t}, xs) when kind in [:list, :nil_list] and is_list(xs),
    do: Enum.map(xs, &out(t, &1))

  defp out({:entries, mod}, xs) when is_list(xs),
    do: Enum.map(xs, &if(is_struct(&1, mod), do: mod.to_map(&1), else: &1))

  defp out({:map, t}, m) when is_map(m), do: Map.new(m, fn {k, x} -> {k, out(t, x)} end)
  defp out({kind, mod}, %{__struct__: mod} = s) when kind in [:struct, :value], do: mod.to_map(s)
  defp out({:value, mod}, nil), do: mod.to_map(struct(mod))
  defp out({:nil_list, _}, nil), do: []

  defp out(:any, %mod{} = s),
    do: if(function_exported?(mod, :to_map, 1), do: mod.to_map(s), else: s)

  defp out(_type, x), do: x

  @doc false
  def escape(s), do: s |> String.replace("~", "~0") |> String.replace("/", "~1")
end
