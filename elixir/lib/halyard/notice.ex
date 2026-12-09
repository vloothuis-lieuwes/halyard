defmodule Halyard.Notice do
  @moduledoc """
  The notice of an outcome: one line of plain text that says what a stored
  write did (spec 7.2). A client cleans it before it shows, announces or
  logs it (spec 7.3 rule 19). `Halyard.Plug` drops it from refused outcomes
  and cleans it on stored ones.
  """

  @max 256

  @doc "The longest notice in characters."
  def max, do: @max

  # C0 and C1 controls, line and paragraph separators, and bidi controls.
  @unsafe ~r/[\x{0}-\x{1f}\x{7f}-\x{9f}\x{2028}\x{2029}\x{200e}\x{200f}\x{202a}-\x{202e}\x{2066}-\x{2069}]/u

  @doc """
  Replaces control and bidi characters with spaces and cuts the text to
  #{@max} characters (Unicode code points).

      iex> Halyard.Notice.clean("Closed\\u202e TKT-1\\a.")
      "Closed  TKT-1 ."
  """
  @spec clean(String.t()) :: String.t()
  def clean(s) when is_binary(s) do
    {clean, _cut} = clean_text(s, @max)
    clean
  end

  @doc false
  # Replaces control and bidi characters with spaces and cuts the text to
  # `max` code points. The flag says whether it cut.
  @spec clean_text(String.t(), non_neg_integer()) :: {String.t(), boolean()}
  def clean_text(s, max) when is_binary(s) do
    s = if String.valid?(s), do: s, else: String.replace_invalid(s, " ")
    cps = @unsafe |> Regex.replace(s, " ") |> String.to_charlist()
    {cps |> Enum.take(max) |> List.to_string(), length(cps) > max}
  end

  @doc """
  The cleaned notice of a stored outcome, or nil for a refused outcome or
  none.
  """
  @spec of(Halyard.Outcome.t() | nil) :: String.t() | nil
  def of(%Halyard.Outcome{outcome: "stored", notice: n}) when is_binary(n) and n != "",
    do: clean(n)

  def of(_), do: nil
end
