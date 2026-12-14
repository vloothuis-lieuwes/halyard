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

  @doc """
  Replaces control and bidi characters with spaces and cuts the text to
  #{@max} characters (Unicode code points).

      iex> Halyard.Notice.clean("Closed\\u202e TKT-1\\a.")
      "Closed  TKT-1 ."
  """
  @spec clean(String.t()) :: String.t()
  def clean(s) when is_binary(s) do
    {clean, _cut} = Halyard.Text.clean(s, @max)
    clean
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
