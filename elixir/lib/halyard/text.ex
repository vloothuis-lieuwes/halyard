defmodule Halyard.Text do
  @moduledoc false

  # C0 and C1 controls, line and paragraph separators, and bidi controls.
  @unsafe ~r/[\x{0}-\x{1f}\x{7f}-\x{9f}\x{2028}\x{2029}\x{200e}\x{200f}\x{202a}-\x{202e}\x{2066}-\x{2069}]/u

  # Replaces control and bidi characters with spaces and cuts the text to
  # `max` code points. The flag says whether it cut.
  @spec clean(String.t(), non_neg_integer()) :: {String.t(), boolean()}
  def clean(s, max) when is_binary(s) do
    s = if String.valid?(s), do: s, else: String.replace_invalid(s, " ")
    cps = @unsafe |> Regex.replace(s, " ") |> String.to_charlist()
    {cps |> Enum.take(max) |> List.to_string(), length(cps) > max}
  end
end
