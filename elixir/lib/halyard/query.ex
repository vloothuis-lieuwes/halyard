defmodule Halyard.Query do
  @moduledoc """
  Query forms (spec 6.5.1): which actions are query forms, the values an
  input gives, and reading the query of a path. `Halyard.Resolver.query/5`
  builds the path.
  """

  alias Halyard.Action

  @max_path 2048

  @doc "The longest path in bytes a client opens or a server accepts (spec 6.5.1, 11)."
  @spec max_path() :: pos_integer()
  def max_path, do: @max_path

  @doc "Reports whether the action is a query form: kind `open` with a `to` and a form."
  @spec query_form?(Action.t()) :: boolean()
  def query_form?(%Action{kind: kind, to: to, form: form}),
    do: kind == "open" and to != "" and form != []

  @doc """
  Checks the parts of a query form that do not depend on the user's
  values: no gesture, no `#` in the filled `to`, unique non-empty names
  and initial values of the right shape.
  """
  @spec ok?(Action.t(), String.t()) :: boolean()
  def ok?(%Action{} = a, filled) do
    names = Enum.map(a.form, & &1.name)

    a.scope.level != "gesture" and not String.contains?(filled, "#") and
      "" not in names and length(Enum.uniq(names)) == length(names) and
      Enum.all?(a.form, &(values(&1.type, &1.value) != :error))
  end

  @doc "Returns the values an input gives, or `:error` when the value has the wrong shape."
  @spec values(String.t(), term()) :: {:ok, [String.t()]} | :error
  def values(_type, nil), do: {:ok, []}
  def values("boolean", true), do: {:ok, ["true"]}
  def values("boolean", false), do: {:ok, []}
  def values("boolean", _), do: :error

  def values("multichoice", l) when is_list(l) do
    if Enum.all?(l, &(is_binary(&1) and String.valid?(&1))),
      do: {:ok, Enum.reject(l, &(&1 == ""))},
      else: :error
  end

  def values("multichoice", _), do: :error
  def values(_type, ""), do: {:ok, []}

  def values(_type, s) when is_binary(s),
    do: if(String.valid?(s), do: {:ok, [s]}, else: :error)

  def values(_type, _), do: :error

  @doc """
  Returns the query of `path` as ordered `{name, value}` pairs, keeping
  repeated names. The query starts after the first `?`. A pair with a bad
  escape or invalid UTF-8 is left out.

  Use it instead of `Plug.Conn.Query.decode/1`, which keeps only the last
  value of a repeated name.
  """
  @spec parse(String.t()) :: [{String.t(), String.t()}]
  def parse(path) do
    case String.split(path, "?", parts: 2) do
      [_, q] ->
        for part <- String.split(q, "&"),
            part != "",
            [k, v] = split_pair(part),
            {:ok, name} <- [unescape(k)],
            {:ok, value} <- [unescape(v)],
            do: {name, value}

      _ ->
        []
    end
  end

  defp split_pair(part) do
    case String.split(part, "=", parts: 2) do
      [k, v] -> [k, v]
      [k] -> [k, ""]
    end
  end

  defp unescape(s), do: unescape(s, [])

  defp unescape(<<>>, acc) do
    out = acc |> Enum.reverse() |> IO.iodata_to_binary()
    if String.valid?(out), do: {:ok, out}, else: :error
  end

  defp unescape(<<?+, rest::binary>>, acc), do: unescape(rest, [?\s | acc])

  defp unescape(<<?%, h, l, rest::binary>>, acc) do
    with {:ok, h} <- unhex(h), {:ok, l} <- unhex(l) do
      unescape(rest, [h * 16 + l | acc])
    end
  end

  defp unescape(<<?%, _::binary>>, _acc), do: :error
  defp unescape(<<c, rest::binary>>, acc), do: unescape(rest, [c | acc])

  defp unhex(c) when c in ?0..?9, do: {:ok, c - ?0}
  defp unhex(c) when c in ?a..?f, do: {:ok, c - ?a + 10}
  defp unhex(c) when c in ?A..?F, do: {:ok, c - ?A + 10}
  defp unhex(_), do: :error
end
