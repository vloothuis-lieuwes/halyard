defmodule Halyard.TypeName do
  @moduledoc """
  Type names such as `halyard.entry@1` (spec 2.1): `vocab.name@major`, with
  exactly one `.` and one `@`. There is no shorthand. Two names are equal
  when they are equal byte for byte.

  Manifest keys are short names (`entry@1`); the full name puts the
  manifest's vocabulary in front (manifest.md 2.1).
  """

  @type_name ~r/\A([a-z][a-z0-9-]*)\.([a-z][a-z0-9-]*)@([1-9][0-9]{0,8})\z/
  @short ~r/\A([a-z][a-z0-9-]*)@([1-9][0-9]{0,8})\z/
  @name ~r/\A[a-z][a-z0-9-]*\z/
  @member ~r/\A[a-z][A-Za-z0-9]*\z/

  @doc "Parses `vocab.name@major` into `{vocab, name, major}`."
  @spec parse(term()) :: {:ok, {String.t(), String.t(), pos_integer()}} | :error
  def parse(s) when is_binary(s) do
    case Regex.run(@type_name, s, capture: :all_but_first) do
      [v, name, major] -> {:ok, {v, name, String.to_integer(major)}}
      nil -> :error
    end
  end

  def parse(_), do: :error

  @doc "Reports whether `s` is a type name."
  @spec valid?(term()) :: boolean()
  def valid?(s), do: parse(s) != :error

  @doc "Reports whether `s` is a short name `name@major`, as a manifest key or a core cap."
  @spec short?(term()) :: boolean()
  def short?(s), do: is_binary(s) and Regex.match?(@short, s)

  @doc "Returns the vocabulary of a type name, or nil."
  @spec vocabulary(String.t()) :: String.t() | nil
  def vocabulary(s) do
    case parse(s) do
      {:ok, {v, _, _}} -> v
      :error -> nil
    end
  end

  @doc "Returns the name part (between `.` and `@`), or `s` when it is not a type name."
  @spec name_part(String.t()) :: String.t()
  def name_part(s) do
    case parse(s) do
      {:ok, {_, n, _}} -> n
      :error -> s
    end
  end

  @doc "Returns the full name of manifest key `key` in vocabulary `vocab`."
  @spec full(String.t(), String.t()) :: String.t()
  def full(vocab, key), do: vocab <> "." <> key

  @doc "Reports whether `a` and `b` name the same type: byte equality."
  @spec same?(String.t(), String.t()) :: boolean()
  def same?(a, b), do: a == b

  @doc "Reports whether `s` is a core word, such as a core action kind (spec 6.1.1)."
  @spec core_word?(term()) :: boolean()
  def core_word?(s), do: name?(s)

  @doc false
  def name?(s), do: is_binary(s) and Regex.match?(@name, s)

  @doc false
  def member?(s), do: is_binary(s) and Regex.match?(@member, s)
end
