defmodule Halyard.RawTest do
  use ExUnit.Case, async: true

  alias Halyard.Raw

  test "the builders write raw values that parse" do
    {:ok, dt, _} = DateTime.from_iso8601("2026-12-03T14:00:00.5+01:00")

    for f <- [
          Raw.date("due", "Due", "3 Dec", ~D[2026-12-03]),
          Raw.instant("at", "At", "13:00", dt),
          Raw.number("n", "N", "-12.5", "-12.5"),
          Raw.money("cost", "Cost", "€ 12.50", "12.50", "EUR")
        ] do
      assert {:ok, _} = Raw.parse(f.kind, f.raw, f.currency)
    end
  end
end
