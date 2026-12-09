defmodule Halyard.FactsTest do
  use ExUnit.Case, async: true

  alias Halyard.{Fact, Facts, FactsBudgetError, Page}

  test "a page keeps malformed entries as sent and drops a non-list" do
    json =
      ~s({"halyard":"2.1","path":"/p","title":"P","position":"1","blocks":[],) <>
        ~s("facts":[{"label":"S","value":"x","tone":"waiting","extra":1},{"label":5,"value":"x"},"junk"]})

    {:ok, p} = Halyard.decode(Page, json)
    assert [%Fact{label: "S", value: "x", tone: "waiting"}, %{"label" => 5}, "junk"] = p.facts

    assert JSON.decode!(JSON.encode!(p))["facts"] ==
             [
               %{"label" => "S", "value" => "x", "tone" => "waiting"},
               %{"label" => 5, "value" => "x"},
               "junk"
             ]

    {:ok, p} = Page.from_map(%{"facts" => %{"label" => "S"}})
    assert p.facts == []
  end

  test "the budget counts facts and code points" do
    assert Facts.check_budget(for _ <- 1..4, do: %Fact{label: "L", value: "v"}) == :ok

    assert {:error, %FactsBudgetError{} = e} =
             Facts.check_budget(for _ <- 1..5, do: %Fact{label: "L", value: "v"})

    assert Exception.message(e) =~ "5 facts, at most 4"

    assert Facts.check_budget([%Fact{label: "", value: String.duplicate("😀", 120)}]) == :ok

    assert {:error, e} =
             Facts.check_budget([%Fact{label: "M", value: String.duplicate("😀", 120)}])

    assert Exception.message(e) =~ "121 code points, at most 120"
  end
end
