defmodule Halyard.TypeName do
  @moduledoc """
  Type names such as `card@2` (spec 2.1). `name` alone means `name@1`. The
  canonical form always has `@major`.
  """

  @type_name ~r/\A([a-z][a-z0-9-]*)(?:@([1-9][0-9]{0,8}))?\z/
  @name ~r/\A[a-z][a-z0-9-]*\z/
  @member ~r/\A[a-z][A-Za-z0-9]*\z/

  @doc "Parses `name` or `name@major` into `{name, major}`."
  @spec parse(term()) :: {:ok, {String.t(), pos_integer()}} | :error
  def parse(s) when is_binary(s) do
    case Regex.run(@type_name, s, capture: :all_but_first) do
      [name] -> {:ok, {name, 1}}
      [name, major] -> {:ok, {name, String.to_integer(major)}}
      nil -> :error
    end
  end

  def parse(_), do: :error

  @doc "Returns the canonical form, or `s` unchanged when it is not a type name."
  @spec canonical(String.t()) :: String.t()
  def canonical(s) do
    case parse(s) do
      {:ok, {name, major}} -> name <> "@" <> Integer.to_string(major)
      :error -> s
    end
  end

  @doc "Reports whether `a` and `b` name the same type. Invalid names are compared as given."
  @spec same?(String.t(), String.t()) :: boolean()
  def same?(a, b), do: canonical(a) == canonical(b)

  @doc "Reports whether `s` is a type name written as `name@major`."
  @spec canonical?(String.t()) :: boolean()
  def canonical?(s), do: is_binary(s) and String.contains?(s, "@") and canonical(s) == s

  @doc false
  def name?(s), do: is_binary(s) and Regex.match?(@name, s)

  @doc false
  def member?(s), do: is_binary(s) and Regex.match?(@member, s)
end
