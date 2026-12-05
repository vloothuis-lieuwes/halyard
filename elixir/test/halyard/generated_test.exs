defmodule Halyard.GeneratedTest do
  use ExUnit.Case, async: true

  alias Halyard.Baseline.{EntryV1, Field}
  alias Halyard.Demo.{CardV1, EdgeV1, Span}

  test "the generated manifest is the demo manifest" do
    path = Path.expand("../support/demo.json", __DIR__)
    assert Halyard.Manifest.parse(File.read!(path)) == {:ok, Halyard.Demo.manifest()}
    assert "demo.card@1" in Halyard.Demo.names()
    assert Halyard.Demo.decorations() == ["demo.edge@1", "demo.glow@1"]
    assert CardV1.type_name() == "demo.card@1" and CardV1.kind() == :block
  end

  test "decode fills defaults and reports problems" do
    {:ok, card, problems} =
      CardV1.decode(%{
        "owner" => "ann",
        "count" => "x",
        "facts" => [%{"label" => "Due", "value" => "today"}],
        "span" => %{"start" => "mon"},
        "tags" => ["a", "c"]
      })

    assert card.owner == "ann"
    assert card.count == -1
    assert card.ratio == 0.5
    assert card.tone == "neutral"
    assert card.facts == [%Field{label: "Due", value: "today"}]
    assert card.span == %Span{start: "mon"}
    assert card.tags == ["a"]
    assert Enum.map(problems, &{&1.path, &1.code}) == [{"/count", "type"}, {"/tags/1", "value"}]
  end

  test "decode fails without a core prop" do
    assert {:error, %CardV1{}, [%{path: "/owner", code: "missing"}]} = CardV1.decode(%{})
    assert {:error, %EdgeV1{}, _} = EdgeV1.decode(nil)
  end

  test "encode writes every member and leaves out an absent optional struct" do
    card = %CardV1{owner: "ann", tone: "neutral", spans: [%Span{start: "a"}]}
    map = CardV1.encode(card)
    refute Map.has_key?(map, "span")
    assert map["spans"] == [%{"start" => "a", "end" => ""}]
    assert {:ok, ^card, []} = card |> CardV1.encode() |> Map.put("ratio", 0.0) |> CardV1.decode()

    assert CardV1.encode(%{card | span: %Span{start: "b"}})["span"] == %{
             "start" => "b",
             "end" => ""
           }
  end

  test "baseline entry round trip" do
    e = %EntryV1{fields: [%Field{field: "f", label: "F", value: "v"}], text: "t"}
    assert EntryV1.decode(EntryV1.encode(e)) == {:ok, e, []}
  end
end
