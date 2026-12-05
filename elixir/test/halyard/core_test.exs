defmodule Halyard.CoreTest do
  use ExUnit.Case, async: true

  alias Halyard.{Action, Block, Frame, Optimistic, Outline, Page, Resolver, SSE, Scope, Submit}

  test "decode refuses wrong JSON types, trailing data and unknown structs" do
    assert {:ok, %Page{blocks: [%Block{id: "a"}]}} =
             Halyard.decode(Page, ~s({"blocks": [{"id": "a"}]}))

    assert {:error, %Halyard.DecodeError{path: "/blocks/0/id"}} =
             Halyard.decode(Page, ~s({"blocks": [{"id": 1}]}))

    assert {:error, _} = Halyard.decode(Page, ~s({} {}))
    assert {:error, _} = Halyard.decode(Page, "[]")
    assert {:ok, %Page{title: ""}} = Halyard.decode(Page, ~s({"title": null}))
  end

  test "encode leaves out empty members and writes required ones" do
    json = Halyard.encode!(%Page{halyard: "2.0", path: "/", title: "T", position: "1"})

    assert JSON.decode!(json) == %{
             "halyard" => "2.0",
             "path" => "/",
             "title" => "T",
             "position" => "1",
             "blocks" => []
           }

    s = %Submit{path: "/", position: "1", action: "a", values: %{"n" => 1}}
    assert {:ok, ^s} = s |> Halyard.encode!() |> then(&Halyard.decode(Submit, &1))
  end

  test "an action of kind submit also writes submit, and a reader ignores submit" do
    a = %Action{id: "a", kind: "submit", label: "A", scope: %Scope{level: "page"}}
    assert %{"kind" => "submit", "submit" => true} = JSON.decode!(Halyard.encode!(a))
    assert %{"kind" => "submit", "submit" => true} = Action.to_map(a)
    refute Map.has_key?(Action.to_map(%{a | kind: "open"}), "submit")

    assert {:ok, %Action{kind: ""} = got} = Action.from_map(%{"id" => "a", "submit" => true})
    refute Map.has_key?(got, :submit)
  end

  test "action submit label round trips and empty is omitted" do
    for kind <- ["submit", "open"] do
      action = %Action{id: "a", kind: kind, label: "Open", submit_label: "Apply"}
      assert JSON.decode!(Halyard.encode!(action))["submitLabel"] == "Apply"

      assert {:ok, %Action{submit_label: "Apply"}} =
               Halyard.decode(Action, Halyard.encode!(action))

      refute Map.has_key?(Action.to_map(%{action | submit_label: ""}), "submitLabel")
      assert {:ok, %Action{submit_label: ""}} = Action.from_map(%{"id" => "a"})
    end

    assert {:error, %Halyard.DecodeError{path: "/submitLabel"}} =
             Halyard.decode(Action, ~s({"submitLabel": 1}))
  end

  test "without options the resolver runs no vocabulary kind" do
    scope = %Scope{level: "page"}

    p = %Page{
      halyard: "2.0",
      path: "/p",
      position: "1",
      actions: [
        %Action{id: "s", kind: "submit", label: "S", scope: scope},
        %Action{id: "v", kind: "x.settings@1", label: "V", scope: scope}
      ]
    }

    {:ok, r} = Resolver.new(p)
    assert Enum.map(Resolver.page_actions(r), & &1.id) == ["s"]
  end

  test "selector targets round trip, and a non-string member never matches" do
    {:ok, a} =
      Action.from_map(%{
        "id" => "x",
        "label" => "X",
        "scope" => %{"level" => "block", "target" => %{"type" => 1}}
      })

    assert a.scope.target == %{"type" => 1}
    assert JSON.decode!(Halyard.encode!(a))["scope"]["target"] == %{"type" => 1}

    p = %Page{blocks: [%Block{id: "b", type: "halyard.entry@1"}], actions: [a]}
    {:ok, r} = Resolver.new(p)
    assert Resolver.block_actions(r, "b") == []
  end

  test "escape and fill" do
    assert Resolver.escape("a b/ü~") == "a%20b%2F%C3%BC~"

    p = %Page{
      subject: "s",
      blocks: [%Block{id: "b", type: "halyard.entry@1", props: %{"slug" => ".."}}]
    }

    {:ok, r} = Resolver.new(p)
    assert Resolver.fill(r, %Action{to: "/x/{id}/{subject}"}, "b", "") == {:ok, "/x/b/s"}
    assert Resolver.fill(r, %Action{to: "/x/{props.slug}"}, "b", "") == :error
    assert Resolver.fill(r, %Action{to: "/x/{target}"}, "b", "") == :error
  end

  test "outline and resolver refuse an invalid page" do
    p = %Page{blocks: [%Block{id: "a"}, %Block{id: "a"}]}
    assert {:error, %Halyard.InvalidPage{code: "duplicate_id", id: "a"}} = Outline.render(p)
    assert {:error, %Halyard.InvalidPage{}} = Resolver.new(p)

    assert Exception.message(%Halyard.InvalidPage{code: "overlap", id: "m"}) ==
             "invalid page: overlap (m)"
  end

  test "sse splits lines across chunks and refuses a bad frame" do
    {:ok, [], s} = SSE.feed(SSE.new(), "event: frame\r")
    {:ok, [], s} = SSE.feed(s, "\ndata: {\"position\":\"2\",\"reload\":true}\r")
    {:ok, [%Frame{position: "2", reload: true}], _} = SSE.feed(s, "\n\r\n")
    assert {:error, {:bad_frame, _}} = SSE.feed(SSE.new(), "event: frame\ndata: {\n\n")

    f = %Frame{position: "3", reload: true}
    assert {:ok, [^f], _} = SSE.feed(SSE.new(), IO.iodata_to_binary(SSE.encode(f)))
  end

  test "optimistic set writes integral floats as integers" do
    p = %Page{
      blocks: [
        %Block{
          id: "b",
          type: "halyard.entry@1",
          props: %{"fields" => [%{"field" => "n", "label" => "N", "value" => ""}]}
        }
      ],
      actions: [
        %Action{
          id: "set",
          kind: "submit",
          label: "Set",
          optimistic: "set",
          scope: %Scope{level: "block"}
        }
      ]
    }

    for {v, want} <- [
          {3.0, "3"},
          {2.5, "2.5"},
          {true, "true"},
          {"x", "x"},
          {%{"a" => 1.0}, ~s({"a":1})}
        ] do
      s = %Submit{action: "set", subject: "b", values: %{"n" => v}}
      assert {:ok, out} = Optimistic.optimistic(p, s)
      assert [%{"value" => ^want}] = hd(out.blocks).props["fields"]
    end

    assert Optimistic.set(p, nil, "b", "other", "x") == :error
    assert Optimistic.set(p, fn _ -> :error end, "b", "n", "x") == :error
  end
end
