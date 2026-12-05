defmodule Halyard.FallbackTest do
  use ExUnit.Case, async: true

  import ExUnit.CaptureLog

  alias Halyard.{Action, Block, Caps, Catalog, Fallback, Frame, Manifest, Page, Scope}
  alias Halyard.Manifest.Expr

  @fb_base ~s({"halyardManifest": 1, "vocabulary": "fb", "blocks": {
    "old@1": {"props": {"x": {"type": "string", "role": "core"}, "y": {"type": "string", "default": ""}}},
    "new@1": {"props": {"x": {"type": "string", "default": ""}}, "fallback": [%s]}
  }, "markup": {"lane@1": {"props": {}}}})

  defp fb_manifest(entries), do: String.replace(@fb_base, "%s", entries)

  defp expect(result, nil), do: assert({:ok, _} = result)

  defp expect(result, want) do
    assert {:error, msg} = result
    assert msg =~ want
  end

  describe "manifest validation" do
    for {name, entries, want} <- [
          {"ok", ~s({"to": "fb.old@1", "props": {"x": {"from": "/props/x"}}}), nil},
          {"empty", "", "fallback is empty"},
          {"self", ~s({"to": "fb.new@1"}), "names the type itself"},
          {"twice", ~s({"to": "halyard.entry@1"}, {"to": "halyard.entry@1"}), "listed twice"},
          {"bad name", ~s({"to": "Old"}), "not a full type name"},
          {"two members",
           ~s({"to": "halyard.entry@1", "props": {"text": {"value": "a", "from": "/x"}}}),
           "exactly one"},
          {"no member", ~s({"to": "halyard.entry@1", "props": {"text": {}}}), "exactly one"},
          {"else without map",
           ~s({"to": "halyard.entry@1", "props": {"text": {"from": "/x", "else": "a"}}}),
           "else needs map"},
          {"map without from",
           ~s({"to": "halyard.entry@1", "props": {"text": {"value": "a", "map": {}}}}),
           "belong to from"},
          {"each without to", ~s({"to": "halyard.entry@1", "props": {"fields": {"each": "/x"}}}),
           "each needs to"},
          {"to without each",
           ~s({"to": "halyard.entry@1", "props": {"text": {"value": "a", "to": {"value": 1}}}}),
           "to belongs to each"},
          {"nested each",
           ~s({"to": "halyard.entry@1", "props": {"fields": {"each": "/a", "to": {"object": {"x": {"each": "/b", "to": {"value": 1}}}}}}}),
           "each inside each"},
          {"bad pointer", ~s({"to": "halyard.entry@1", "props": {"text": {"from": "props/x"}}}),
           "bad JSON pointer"},
          {"bad escape", ~s({"to": "halyard.entry@1", "props": {"text": {"from": "/a~2"}}}),
           "bad JSON pointer"},
          {"open template",
           ~s({"to": "halyard.entry@1", "props": {"text": {"template": "a {/x"}}}), "unclosed"},
          {"lone brace", ~s({"to": "halyard.entry@1", "props": {"text": {"template": "{/x}}"}}}),
           "lone }"},
          {"template pointer",
           ~s({"to": "halyard.entry@1", "props": {"text": {"template": "{x}"}}}),
           "bad JSON pointer"},
          {"escapes",
           ~s({"to": "halyard.entry@1", "props": {"text": {"template": "{{a}} {/x}"}}}), nil},
          {"null expression", ~s({"to": "halyard.entry@1", "props": {"text": null}}),
           "null expression"},
          {"null entry", "null", "fallback 0: null"},
          {"unknown member", ~s({"to": "halyard.entry@1", "when": 1}), "bad JSON"},
          {"unknown expression member",
           ~s({"to": "halyard.entry@1", "props": {"text": {"value": "a", "if": 1}}}), "bad JSON"}
        ] do
      @entries entries
      @want want
      test name do
        expect(Manifest.parse(fb_manifest(@entries)), @want)
      end
    end

    test "only block types, markup kinds and link kinds have a fallback" do
      {:error, msg} =
        Manifest.parse(
          ~s({"halyardManifest": 1, "vocabulary": "fb", "lenses": {"l@1": {"fallback": [{"to": "fb.m@1"}]}}})
        )

      assert msg =~ "only a block type"
    end

    test "to_map round-trips fallback" do
      src =
        fb_manifest(
          ~s({"to": "fb.old@1", "label": {"template": "{/label}!"}, "doc": "d", "props": {"x": {"from": "/props/x", "map": {"a": null}, "else": "z"}}}, {"to": "halyard.entry@1", "props": {"text": {"object": {"n": {"value": null}, "e": {"each": "/props/x", "to": {"from": ""}}}}}})
        )

      {:ok, m} = Manifest.parse(src)
      map = Manifest.to_map(m)
      assert map["blocks"]["fb.new@1"] == JSON.decode!(src)["blocks"]["fb.new@1"]
      assert {:ok, ^m} = Manifest.parse(map)
      assert {:ok, ^m} = Manifest.parse(JSON.encode!(m))
    end
  end

  describe "catalog checks" do
    for {name, entries, want} <- [
          {"ok", ~s({"to": "fb.old@1", "props": {"x": {"from": "/props/x"}}}), nil},
          {"not in set", ~s({"to": "fb.gone@1"}), "not in the set"},
          {"other kind", ~s({"to": "fb.lane@1"}), "target is a markup"},
          {"unknown member",
           ~s({"to": "fb.old@1", "props": {"x": {"value": "a"}, "z": {"value": 1}}}),
           "z is not a member"},
          {"core not given", ~s({"to": "fb.old@1", "props": {"y": {"value": "a"}}}),
           "core member x"}
        ] do
      @entries entries
      @want want
      test name do
        m = Manifest.parse!(fb_manifest(@entries))

        expect(Catalog.new([m]), @want)
      end
    end

    test "a fallback cycle" do
      m =
        Manifest.parse!(~s({"halyardManifest": 1, "vocabulary": "fb", "blocks": {
          "a@1": {"fallback": [{"to": "fb.b@1"}]}, "b@1": {"fallback": [{"to": "fb.a@1"}]}}}))

      assert {:error, msg} = Catalog.new([m])
      assert msg =~ "cycle"
    end

    test "candidates have at most 4 steps" do
      m =
        Manifest.parse!(~s({"halyardManifest": 1, "vocabulary": "fb", "blocks": {
          "c@6": {"fallback": [{"to": "fb.c@5"}]}, "c@5": {"fallback": [{"to": "fb.c@4"}]},
          "c@4": {"fallback": [{"to": "fb.c@3"}]}, "c@3": {"fallback": [{"to": "fb.c@2"}]},
          "c@2": {"fallback": [{"to": "halyard.entry@1"}]}}}))

      cat = Catalog.new!([m])
      assert [route] = Catalog.candidates(cat, "fb.c@5", %Caps{})
      assert length(route) == 4
      assert Catalog.candidates(cat, "fb.c@6", %Caps{}) == []
      assert Catalog.declares?(cat, :block, "fb.c@6", "fb.c@5")
      refute Catalog.declares?(cat, :block, "fb.c@6", "fb.c@4")
      refute Catalog.declares?(cat, :markup, "fb.c@6", "fb.c@5")
    end

    test "a type has at most 8 entries" do
      entries = Enum.map_join(1..9, ",", &~s({"to": "t@#{&1}"}))
      types = Enum.map_join(1..9, ",", &~s("t@#{&1}": {}))

      assert {:error, msg} =
               Manifest.parse(
                 ~s({"halyardManifest": 1, "vocabulary": "fb", "blocks": {"w@1": {"fallback": [#{entries}]}, #{types}}})
               )

      assert inspect(msg) =~ "more than 8 entries"
    end

    test "the widest set gives at most 8 candidates" do
      key = fn level, i -> "l#{level}-#{i}@1" end
      name = fn level, i -> "fb." <> key.(level, i) end
      entries = fn level -> Enum.map(0..7, &%{"to" => name.(level, &1)}) end

      blocks =
        for(
          level <- 1..3,
          i <- 0..7,
          into: %{"root@1" => %{"fallback" => entries.(1)}},
          do: {key.(level, i), %{"fallback" => entries.(level + 1)}}
        )
        |> Map.merge(Map.new(0..7, &{key.(4, &1), %{}}))

      m = Manifest.parse!(%{"halyardManifest" => 1, "vocabulary" => "fb", "blocks" => blocks})
      cat = Catalog.new!([m])
      {:ok, caps} = Caps.new([name.(4, 7)])
      got = Catalog.candidates(cat, "fb.root@1", caps)
      assert length(got) in 1..8
      assert length(hd(got)) == 4
      assert Catalog.candidates(cat, "fb.root@1", %Caps{}) == []
    end
  end

  describe "expressions" do
    test "template text" do
      for {v, want} <- [
            {1.0e21, "1e+21"},
            {1.5e-7, "1.5e-7"},
            {1.0e-6, "0.000001"},
            {2.0, "2"},
            {0.1, "0.1"},
            {-3.25, "-3.25"},
            {-0.0, "0"},
            {123_456.789, "123456.789"},
            {1.0e20, "100000000000000000000"},
            {1.2345e-5, "0.000012345"},
            {-7, "-7"},
            {1_000_000_000_000_000_000_000, "1e+21"},
            {true, "true"},
            {nil, ""},
            {[1], ""}
          ] do
        assert Expr.text(v) == want, "#{inspect(v)}"
      end
    end

    test "resolve" do
      v = %{"a" => ["x", "y"], "b/c" => 1, "d~e" => 2, "" => 3}

      for {ptr, want} <- [
            {"/a/1", {:ok, "y"}},
            {"/a/01", :none},
            {"/a/-", :none},
            {"/a/2", :none},
            {"/b~1c", {:ok, 1}},
            {"/d~0e", {:ok, 2}},
            {"/", {:ok, 3}},
            {"/a/0/x", :none},
            {"", {:ok, v}}
          ] do
        assert Expr.resolve(v, ptr) == want, ptr
      end
    end
  end

  @code_manifest ~s({"halyardManifest": 1, "vocabulary": "fb", "blocks": {
    "card@1": {"props": {"who": {"type": "string", "role": "core"}}},
    "card@2": {"props": {"owner": {"type": "string", "default": "nobody"}},
      "fallback": [{"to": "fb.card@1", "props": {"who": {"from": "/props/owner"}}}, {"to": "halyard.entry@1"}]}
  }})

  defp code_catalog, do: Catalog.new!([Manifest.parse!(@code_manifest)])

  defp one_page(typ) do
    %Page{
      halyard: "2.1",
      path: "/p",
      position: "1",
      blocks: [%Block{id: "A", type: typ, label: "Alpha"}]
    }
  end

  defp caps(names) do
    {:ok, c} = Caps.new(names)
    c
  end

  describe "code fallbacks" do
    test "replace a step" do
      me = self()

      fun = fn ctx, item ->
        send(me, {:item, ctx, item})
        {:ok, item.label <> "!", %{"who" => "code"}}
      end

      code = [{"fb.card@2", "fb.card@1", fun}]
      assert Fallback.check(code_catalog(), code) == :ok

      {:ok, p} =
        Fallback.page(code_catalog(), caps(["fb.card@1"]), one_page("fb.card@2"),
          code: code,
          context: :ctx
        )

      assert [%Block{type: "fb.card@1", label: "Alpha!", props: %{"who" => "code"}}] = p.blocks
      assert_received {:item, :ctx, item}
      assert %Fallback.Item{id: "A", type: "fb.card@2", label: "Alpha"} = item
      assert item.props["owner"] == "nobody"
    end

    for {name, fun} <- [
          {"error", quote(do: fn _, _ -> {:error, "secret value"} end)},
          {"raise", quote(do: fn _, _ -> raise "boom" end)},
          {"throw", quote(do: fn _, _ -> throw(:boom) end)},
          {"exit", quote(do: fn _, _ -> exit(:boom) end)},
          {"bad return", quote(do: fn _, _ -> :ok end)},
          {"bad props", quote(do: fn _, _ -> {:ok, "x", %{"who" => 3}} end)}
        ] do
      test "a failure falls through: #{name}" do
        me = self()

        {:ok, p} =
          Fallback.page(code_catalog(), caps(["fb.card@1"]), one_page("fb.card@2"),
            code: [{"fb.card@2", "fb.card@1", unquote(fun)}],
            report: &send(me, {:problem, &1})
          )

        assert [%Block{type: "halyard.entry@1"}] = p.blocks
        refute_received {:problem, _}
      end
    end

    test "check refuses undeclared steps" do
      ok = fn _, _ -> {:ok, "", %{}} end

      for c <- [
            {"fb.card@1", "halyard.entry@1", ok},
            {"fb.card@2", "halyard.related@1", ok},
            {"card", "fb.card@1", ok},
            {"fb.card@2", "fb.card@1", nil},
            {"fb.card@2", "fb.card@1", fn _ -> :ok end},
            :nope
          ] do
        assert {:error, _} = Fallback.check(code_catalog(), [c]), inspect(c)
      end
    end
  end

  test "the budget of entry applications" do
    src = ~s({"halyardManifest": 1, "vocabulary": "fb", "blocks": {
      "need@1": {"props": {"x": {"type": "string", "role": "core"}}},
      "w@1": {"fallback": [{"to": "fb.w@2"}, {"to": "fb.w@3"}, {"to": "fb.w@4"}, {"to": "fb.w@5"}, {"to": "fb.w@6"}]},
      "w@2": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
      "w@3": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
      "w@4": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
      "w@5": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]},
      "w@6": {"fallback": [{"to": "fb.need@1", "props": {"x": {"from": "/no"}}}]}}})

    me = self()
    cat = Catalog.new!([Manifest.parse!(src)])

    {:ok, p} =
      Fallback.page(cat, caps(["fb.need@1"]), one_page("fb.w@1"),
        report: &send(me, {:problem, &1})
      )

    assert [%Block{type: "halyard.entry@1"}] = p.blocks
    assert_received {:problem, %Fallback.Problem{id: "A", reason: :budget}}
    refute_received {:problem, _}
  end

  test "selectors follow the rewritten type" do
    sel = %{"type" => "fb.card@2"}
    page = %{one_page("fb.card@2") | actions: [%Action{id: "a", scope: %Scope{target: sel}}]}
    {:ok, out} = Fallback.page(code_catalog(), caps(["fb.card@1"]), page)
    assert [%Action{scope: %Scope{target: %{"type" => "fb.card@1"}}}] = out.actions
    assert {:ok, ^page} = Fallback.page(code_catalog(), caps(["fb.card@2"]), page)
  end

  test "strict checking fails the last resort" do
    assert {:error, :fallback} =
             Fallback.page(code_catalog(), %Caps{}, one_page("fb.nope@1"), strict: true)
  end

  test "frames" do
    cat = code_catalog()
    c = caps(["fb.card@1"])

    patch = %Frame{
      position: "2",
      base: "1",
      patch: %Halyard.Patch{blocks: [%Block{id: "A", type: "fb.card@2"}]}
    }

    assert Fallback.frame(cat, c, patch) == {:ok, nil}

    edit = %Frame{
      position: "2",
      base: "1",
      edit: %Halyard.Edit{
        ops: [%Halyard.Op{op: "insert", block: %Block{id: "B", type: "fb.card@2"}}]
      }
    }

    assert Fallback.frame(cat, c, edit) == {:ok, nil}

    raw = %Frame{
      position: "2",
      base: "1",
      edit: %{"ops" => [%{"op" => "insert", "block" => %{"id" => "B", "type" => "fb.card@2"}}]}
    }

    assert Fallback.frame(cat, c, raw) == {:ok, nil}

    ok = %Frame{
      position: "2",
      base: "1",
      patch: %Halyard.Patch{blocks: [%Block{id: "A", type: "fb.card@1"}]}
    }

    assert Fallback.frame(cat, c, ok) == {:ok, ok}

    {:ok, page} = Fallback.frame(cat, c, %Frame{position: "2", page: one_page("fb.card@2")})
    assert [%Block{type: "fb.card@1"}] = page.page.blocks
  end

  describe "Halyard.Plug" do
    defmodule Provider do
      @behaviour Halyard.Provider

      @impl true
      def shell(_conn), do: {:ok, %Halyard.Shell{halyard: "2.1", title: "T"}}

      @impl true
      def page(_conn, path, _caps) do
        {:ok,
         %Page{
           halyard: "2.1",
           path: path,
           title: "P",
           position: "1",
           blocks: [
             %Block{id: "A", type: "fb.card@2", label: "Alpha", props: %{"owner" => "Ann"}}
           ]
         }}
      end

      @impl true
      def submit(_conn, _s, _caps) do
        {:ok,
         %Halyard.Outcome{
           outcome: "stored",
           frame: %Frame{
             position: "2",
             base: "1",
             patch: %Halyard.Patch{
               blocks: [%Block{id: "A", type: "fb.card@2", props: %{"owner" => "Bo"}}]
             }
           }
         }}
      end
    end

    @vocab ~s({"halyardManifest": 1, "vocabulary": "fb", "blocks": {
      "card@1": {"props": {"who": {"type": "string", "role": "core"}}},
      "card@2": {"props": {"owner": {"type": "string", "default": "nobody"}},
        "fallback": [{"to": "fb.card@1", "props": {"who": {"from": "/props/owner"}}}]}
    }})

    defp plug_opts(extra \\ []) do
      Halyard.Plug.init(
        extra ++
          [provider: Provider, catalog: Catalog.new!([Manifest.parse!(@vocab)]), validate: true]
      )
    end

    defp call(method, path, body \\ nil) do
      conn = Plug.Test.conn(method, path, body)

      conn =
        if method == :post,
          do: Plug.Conn.put_req_header(conn, "content-type", "application/json"),
          else: conn

      conn = Halyard.Plug.call(conn, plug_opts())
      assert conn.status == 200, conn.resp_body
      conn.resp_body
    end

    test "applies the fallback to pages" do
      body = call(:get, "/page?path=/p&caps=fb.card@1")
      assert body =~ ~s("type":"fb.card@1")
      assert body =~ ~s("who":"Ann")
      assert call(:get, "/page?path=/p&caps=fb.card@2") =~ ~s("type":"fb.card@2")
    end

    test "drops an unrenderable patch frame" do
      body = call(:post, "/submit?caps=fb.card@1", ~s({"path": "/p", "action": "x"}))
      refute body =~ ~s("patch")
      assert body =~ ~s("type":"fb.card@1")
    end

    test "refuses an undeclared code fallback" do
      assert_raise ArgumentError, ~r/not a declared step/, fn ->
        plug_opts(fallbacks: [{"fb.card@2", "halyard.entry@1", fn _, _ -> {:ok, "", %{}} end}])
      end
    end

    test "passes the conn to code fallbacks and logs no values" do
      fun = fn %Plug.Conn{}, _item -> {:error, "fb-secret-7c1"} end
      o = plug_opts(fallbacks: [{"fb.card@2", "fb.card@1", fun}], validate: false)

      log =
        capture_log(fn ->
          conn = Halyard.Plug.call(Plug.Test.conn(:get, "/page?path=/p&caps=fb.card@1"), o)
          assert conn.resp_body =~ ~s("type":"halyard.entry@1")
        end)

      assert log =~ ~s(fallback id="A" from="fb.card@2" to="fb.card@1" reason=code_failed)
      refute log =~ "fb-secret-7c1"
      refute log =~ ~s("Ann")
    end
  end
end
