defmodule Halyard.Raw do
  @moduledoc """
  Typed field values (spec 17): the `kind`, `raw` and `currency` members of
  `halyard.field`. `parse/3` checks the forms; the other functions build
  fields whose raw value is well formed.
  """

  alias Halyard.Baseline.Field

  @max 64

  @doc "The most characters a raw value may have."
  def max_length, do: @max

  @doc """
  Reads the typed value of a field.

  Answers `{:ok, %{"kind", "raw", "currency"}}`, with `currency` empty
  unless the kind is `money`; `:none` when the field has no raw value (an
  empty or unknown kind, or an empty raw); `:malformed` when `raw` or
  `currency` is not well formed. A client then shows `value` and reports
  it to developers (spec 19).
  """
  def parse(kind, raw, currency \\ "")

  def parse(_kind, "", _currency), do: :none

  def parse(kind, raw, currency) when kind in ~w(date instant number money) do
    good =
      case kind do
        "date" -> date?(raw)
        "instant" -> instant?(raw)
        "number" -> number?(raw)
        "money" -> number?(raw) and currency?(currency)
      end

    if good and String.length(raw) <= @max do
      {:ok,
       %{"kind" => kind, "raw" => raw, "currency" => if(kind == "money", do: currency, else: "")}}
    else
      :malformed
    end
  end

  def parse(_kind, _raw, _currency), do: :none

  @doc "A field whose raw value is the calendar date `date`."
  def date(key, label, display, %Date{} = date) do
    %Field{field: key, label: label, value: display, kind: "date", raw: Date.to_iso8601(date)}
  end

  @doc "A field whose raw value is the point in time `dt`."
  def instant(key, label, display, %DateTime{} = dt) do
    %Field{
      field: key,
      label: label,
      value: display,
      kind: "instant",
      raw: DateTime.to_iso8601(dt)
    }
  end

  @doc "A field whose raw value is a decimal number string, such as `\"-12.50\"`."
  def number(key, label, display, number) when is_binary(number) do
    %Field{field: key, label: label, value: display, kind: "number", raw: number}
  end

  @doc "A field whose raw value is `amount` in `currency`, such as `\"12.50\"` and `\"EUR\"`."
  def money(key, label, display, amount, currency) when is_binary(amount) do
    %Field{
      field: key,
      label: label,
      value: display,
      kind: "money",
      raw: amount,
      currency: currency
    }
  end

  defp date?(<<y::binary-4, ?-, m::binary-2, ?-, d::binary-2>>), do: real_date?(y, m, d)
  defp date?(_), do: false

  defp real_date?(y, m, d) do
    with {y, ""} <- digits(y),
         {m, ""} <- digits(m),
         {d, ""} <- digits(d),
         true <- m in 1..12 and d >= 1 do
      d <= days(y, m)
    else
      _ -> false
    end
  end

  defp days(y, 2) do
    if rem(y, 4) == 0 and (rem(y, 100) != 0 or rem(y, 400) == 0), do: 29, else: 28
  end

  defp days(_y, m) when m in [4, 6, 9, 11], do: 30
  defp days(_y, _m), do: 31

  @instant ~r/\A(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d{1,9})?(?:Z|[+-](\d{2}):(\d{2}))\z/

  defp instant?(s) do
    case Regex.run(@instant, s) do
      [_, date, h, mi, se | offset] ->
        date?(date) and int(h) <= 23 and int(mi) <= 59 and int(se) <= 59 and
          offset_ok?(offset) and not String.ends_with?(s, "-00:00")

      nil ->
        false
    end
  end

  defp offset_ok?([oh, om]), do: int(oh) <= 23 and int(om) <= 59
  defp offset_ok?([]), do: true

  defp number?(s),
    do:
      Regex.match?(~r/\A-?(?:0|[1-9]\d*)(?:\.\d+)?\z/, s) and
        not Regex.match?(~r/\A-0(?:\.0+)?\z/, s)

  defp currency?(s), do: Regex.match?(~r/\A[A-Z]{3}\z/, s)

  # Only ASCII digits: Integer.parse would accept a sign.
  defp digits(s) do
    if s =~ ~r/\A\d+\z/, do: Integer.parse(s), else: :error
  end

  defp int(s), do: String.to_integer(s)
end
