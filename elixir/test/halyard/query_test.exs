defmodule Halyard.QueryTest do
  use ExUnit.Case, async: true

  alias Halyard.{Action, Input, Page, Query, Resolver, Scope}

  test "invalid UTF-8 has the wrong shape" do
    assert Query.values("text", <<0xFF>>) == :error
    assert Query.values("multichoice", ["ok", <<?a, 0xC3>>]) == :error
    assert Query.values("text", "é") == {:ok, ["é"]}
  end

  test "the largest inputs stay bounded" do
    a = %Action{
      id: "s",
      kind: "open",
      label: "S",
      scope: %Scope{level: "page"},
      to: "/s",
      form: [
        %Input{name: "q", label: "Q", type: "text"},
        %Input{name: "m", label: "M", type: "multichoice"}
      ]
    }

    {:ok, r} = Resolver.new(%Page{halyard: "2.1", path: "/s", position: "1", actions: [a]})

    {us, _} =
      :timer.tc(fn ->
        big = String.duplicate("é", 1_048_576)
        assert Resolver.query(r, a, "", "", %{"q" => big}) == {:error, :too_long}
        many = List.duplicate("é", 100_000)
        assert Resolver.query(r, a, "", "", %{"m" => many}) == {:error, :too_long}
        assert length(Query.parse("/b?" <> String.duplicate("a&", 1022))) == 1022
      end)

    assert us < 1_000_000
  end
end
