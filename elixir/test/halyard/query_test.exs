defmodule Halyard.QueryTest do
  use ExUnit.Case, async: true

  alias Halyard.{Action, Block, Markup, Page, Query, Resolver, Scope}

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
      form: "f",
      scope: %Scope{level: "markup", target: "f"},
      to: "/s"
    }

    {:ok, r} =
      Resolver.new(%Page{
        halyard: "2.1",
        path: "/s",
        position: "1",
        blocks: [
          %Block{id: "q", type: "halyard.input@1", props: %{"name" => "q"}},
          %Block{
            id: "m",
            type: "halyard.input@1",
            props: %{"name" => "m", "input" => "multichoice"}
          }
        ],
        markup: [%Markup{id: "f", kind: "halyard.form@1", label: "F", start: "q", end: "m"}],
        actions: [a]
      })

    {us, _} =
      :timer.tc(fn ->
        big = String.duplicate("é", 1_048_576)
        assert Resolver.query(r, a, %{"q" => big}) == {:error, :too_long}
        many = List.duplicate("é", 100_000)
        assert Resolver.query(r, a, %{"m" => many}) == {:error, :too_long}
        assert length(Query.parse("/b?" <> String.duplicate("a&", 1022))) == 1022
      end)

    assert us < 1_000_000
  end

  test "a form action takes preconditions from the form's v" do
    a = %Action{
      id: "save",
      kind: "submit",
      label: "Save",
      form: "f",
      scope: %Scope{level: "markup", target: "f"},
      touches: ["title"]
    }

    p = %Page{
      halyard: "2.1",
      path: "/t",
      position: "1",
      blocks: [%Block{id: "t", type: "halyard.input@1", props: %{"name" => "title"}}],
      markup: [
        %Markup{
          id: "f",
          kind: "halyard.form@1",
          label: "F",
          start: "t",
          end: "t",
          v: %{"title" => "7"}
        }
      ],
      actions: [a]
    }

    {:ok, r} = Resolver.new(p)
    assert Resolver.preconditions(r, a, "f") == %{"title" => "7"}

    assert Halyard.Server.check_preconditions(p, %Halyard.Submit{
             subject: "f",
             preconditions: %{"title" => "7"}
           }) == :ok

    assert {:error, [%{code: "stale"}]} =
             Halyard.Server.check_preconditions(p, %Halyard.Submit{
               subject: "f",
               preconditions: %{"title" => "6"}
             })
  end

  test "needs_input refuses with one problem and a task path" do
    o = Halyard.Outcome.needs_input("/t/1/move")

    assert %{
             outcome: "refused",
             to: "/t/1/move",
             intent: "task",
             refused: [%{code: "needs_input"}]
           } = o
  end

  test "created dismisses and names the new item" do
    o = Halyard.Outcome.created("P-9", "Jan")

    assert Halyard.Outcome.to_map(o) == %{
             "outcome" => "stored",
             "dismiss" => true,
             "choice" => %{"value" => "P-9", "label" => "Jan"}
           }

    assert {:ok, %Halyard.Outcome{choice: %Halyard.Choice{value: "P-9"}}} =
             Halyard.Outcome.from_map(%{"outcome" => "stored", "choice" => %{"value" => "P-9"}})
  end
end
