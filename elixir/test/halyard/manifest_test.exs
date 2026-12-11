defmodule Halyard.ManifestTest do
  use ExUnit.Case, async: true

  alias Halyard.{Caps, Catalog, Manifest}

  defp block_manifest(props) do
    ~s({"halyardManifest": 1, "vocabulary": "demo", "structs": {
      "span": {"members": {"start": {"type": "string", "role": "core"}}},
      "pair": {"members": {"a": {"type": "span"}}}
    }, "blocks": {"card@1": {"props": #{props}}}})
  end

  defp parse!(s) do
    {:ok, m} = Manifest.parse(s)
    m
  end

  defp check(result, ""), do: assert({:ok, _} = result)

  defp check(result, want) do
    assert {:error, msg} = result
    assert msg =~ want
  end

  @members [
    {"core", ~s({"x": {"type": "string", "role": "core"}}), ""},
    {"optional", ~s({"x": {"type": "integer", "default": 3}}), ""},
    {"struct optional", ~s({"x": {"type": "span"}}), ""},
    {"baseline struct", ~s({"x": {"type": "list<halyard.field>", "default": []}}), ""},
    {"list enum", ~s({"x": {"type": "list<enum>", "values": ["a"], "default": ["a"]}}), ""},
    {"core with default", ~s({"x": {"type": "string", "role": "core", "default": ""}}),
     "core member has no default"},
    {"optional no default", ~s({"x": {"type": "string"}}), "needs a default"},
    {"struct default", ~s({"x": {"type": "span", "default": {}}}), "default is absent"},
    {"bad default", ~s({"x": {"type": "integer", "default": 1.5}}), "does not match"},
    {"enum default", ~s({"x": {"type": "enum", "values": ["a"], "default": "b"}}),
     "does not match"},
    {"enum no values", ~s({"x": {"type": "enum", "default": "a"}}), "needs values"},
    {"values on string", ~s({"x": {"type": "string", "values": ["a"], "default": "a"}}),
     "not an enum"},
    {"list of list", ~s({"x": {"type": "list<list<string>>", "default": []}}), "list of lists"},
    {"unknown struct", ~s({"x": {"type": "nope"}}), "unknown struct"},
    {"bad member name", ~s({"X": {"type": "string", "role": "core"}}), "bad member name"},
    {"bad role", ~s({"x": {"type": "string", "role": "main"}}), "bad role"}
  ]

  for {name, props, want} <- @members do
    test "validate member: #{name}" do
      check(Manifest.parse(block_manifest(unquote(props))), unquote(want))
    end
  end

  @cycles [
    {"self through list",
     ~s("loop": {"members": {"next": {"type": "list<loop>", "default": []}}})},
    {"two structs",
     ~s("a": {"members": {"b": {"type": "b"}}}, "b": {"members": {"a": {"type": "a"}}})}
  ]

  for {name, structs} <- @cycles do
    test "validate cycle: #{name}" do
      doc = ~s({"halyardManifest": 1, "vocabulary": "d", "structs": {#{unquote(structs)}}})
      check(Manifest.parse(doc), "contains itself")
    end
  end

  @types [
    {"not canonical", ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"card": {}}}),
     "name@major"},
    {"same name twice",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}}, "links": {"x@1": {}}}),
     "also used"},
    {"lists on a block",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"blocks": ["y@1"]}}}),
     "only a lens"},
    {"reserved member",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"props": {"a": {"type": "string", "role": "core"}}, "reserved": ["a"]}}}),
     "is a member"},
    {"reserved twice",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"reserved": ["a", "a"]}}}),
     "twice"},
    {"bad vocabulary", ~s({"halyardManifest": 1, "vocabulary": "D"}), "vocabulary"},
    {"format", ~s({"halyardManifest": 2, "vocabulary": "d"}), "halyardManifest"},
    {"decoration",
     ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["block", "d.lane@1", "other.card@1"]}}}),
     ""},
    {"short appliesTo",
     ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["lane@1"]}}}),
     "neither"},
    {"qualified key", ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"d.x@1": {}}}),
     "name@major"},
    {"short lens list",
     ~s({"halyardManifest": 1, "vocabulary": "d", "lenses": {"x@1": {"blocks": ["y@1"]}}}),
     "not a full type name"},
    {"lens list outside requires",
     ~s({"halyardManifest": 1, "vocabulary": "d", "lenses": {"x@1": {"blocks": ["ui.card@1"]}}}),
     "vocabulary ui is not in requires"},
    {"lens list in requires",
     ~s({"halyardManifest": 1, "vocabulary": "d", "requires": ["ui"], "lenses": {"x@1": {"blocks": ["ui.card@1", "halyard.entry@1", "d.y@1"]}}}),
     ""},
    {"requires halyard", ~s({"halyardManifest": 1, "vocabulary": "d", "requires": ["halyard"]}),
     "implied"},
    {"requires itself", ~s({"halyardManifest": 1, "vocabulary": "d", "requires": ["d"]}),
     "own vocabulary"},
    {"requires twice", ~s({"halyardManifest": 1, "vocabulary": "d", "requires": ["a", "a"]}),
     "twice"},
    {"requires a bad name", ~s({"halyardManifest": 1, "vocabulary": "d", "requires": ["A"]}),
     "bad name"},
    {"struct outside requires",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"props": {"s": {"type": "ui.span"}}}}}),
     "vocabulary ui is not in requires"},
    {"fallback to a short name",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"fallback": [{"to": "entry@1"}]}}}),
     "not a full type name"},
    {"appliesTo on a block",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {"appliesTo": ["block"]}}}),
     "only a decoration"},
    {"empty appliesTo",
     ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": []}}}),
     "is empty"},
    {"bad appliesTo",
     ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["link"]}}}),
     "neither"},
    {"appliesTo twice",
     ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["block", "block"]}}}),
     "twice"},
    {"decoration name clash",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}}, "decorations": {"x@1": {}}}),
     "also used"},
    {"action kind",
     ~s({"halyardManifest": 1, "vocabulary": "d", "actions": {"x@1": {"props": {"a": {"type": "string", "role": "core"}}}}}),
     ""},
    {"action kind name clash",
     ~s({"halyardManifest": 1, "vocabulary": "d", "blocks": {"x@1": {}}, "actions": {"x@1": {}}}),
     "also used"},
    {"core words are names like any other",
     ~s({"halyardManifest": 1, "vocabulary": "d", "actions": {"open@1": {}}, "blocks": {"dismiss@2": {}}, "markup": {"nav@1": {}}, "links": {"edit@1": {}}, "lenses": {"submit@1": {}}}),
     ""},
    {"appliesTo on an action kind",
     ~s({"halyardManifest": 1, "vocabulary": "d", "actions": {"x@1": {"appliesTo": ["block"]}}}),
     "only a decoration"}
  ]

  for {name, doc, want} <- @types do
    test "validate type: #{name}" do
      check(Manifest.parse(unquote(doc)), unquote(want))
    end
  end

  test "parse refuses unknown members, bad JSON and a JSON value that is not an object" do
    assert {:error, _} = Manifest.parse(~s({"halyardManifest": 1, "vocabulary": "d", "extra": 1}))
    assert {:error, _} = Manifest.parse("{")
    assert {:error, _} = Manifest.parse("[]")
    assert_raise ArgumentError, fn -> Manifest.parse!("{}") end
  end

  test "the baseline matches spec/manifests/halyard.json" do
    spec = Path.expand("../../../spec/manifests/halyard.json", __DIR__) |> File.read!()
    assert Manifest.parse(spec) == {:ok, Halyard.Baseline.manifest()}
    assert Manifest.validate(Halyard.Baseline.manifest()) == :ok
  end

  @demo ~s({"halyardManifest": 1, "vocabulary": "demo",
    "structs": {"span": {"members": {"start": {"type": "string", "role": "core"}}}},
    "blocks": {"card@1": {"props": {
      "fields": {"type": "list<halyard.field>", "default": []},
      "span": {"type": "span"},
      "n": {"type": "integer", "default": 0}}}},
    "links": {"depends@1": {}},
    "decorations": {"glow@1": {}},
    "actions": {"permission@1": {"props": {"permission": {"type": "string", "role": "core"}}}}})

  test "catalog" do
    c = Catalog.new!([parse!(@demo)])
    types = Catalog.types(c)
    assert hd(types) == {:block, "halyard.entry@1"}

    assert Enum.take(types, -3) == [
             {:link, "demo.depends@1"},
             {:decoration, "demo.glow@1"},
             {:action, "demo.permission@1"}
           ]

    assert {:ok, :action, _} = Catalog.lookup(c, "demo.permission@1")

    assert {:ok, %{ok: true}} =
             Catalog.decode(c, :action, "demo.permission@1", %{"permission" => "camera"})

    assert Catalog.catalog_json(c) =~ ~s({"kind":"action","name":"demo.permission@1"})

    for short <- ["card", "card@1", "demo.card"],
        do: assert(Catalog.lookup(c, short) == :error, short)

    assert Catalog.prop_types(c, "demo.card@1") ==
             {:ok, %{"fields" => "list<halyard.field>", "span" => "demo.span", "n" => "integer"}}

    assert Catalog.prop_types(c, "demo.depends@1") == :error
    assert Catalog.decode(c, :link, "demo.card@1", %{}) == :error

    assert String.starts_with?(
             Catalog.catalog_json(c),
             ~s({"types":[{"kind":"block","name":"halyard.entry@1"})
           )

    assert %{"manifests" => [%{"vocabulary" => "halyard"}, %{"vocabulary" => "demo"}]} =
             Catalog.manifests_map(c)
  end

  defp m(vocab, rest \\ ""),
    do: parse!(~s({"halyardManifest": 1, "vocabulary": "#{vocab}"#{rest}}))

  test "catalog refuses clashes and invalid manifests" do
    # The same short name in two vocabularies is two types.
    other = m("other", ~s(, "markup": {"card@1": {}}))
    assert {:ok, c} = Catalog.new([parse!(@demo), other])
    assert {:ok, :markup, _} = Catalog.lookup(c, "other.card@1")
    assert {:ok, _} = Catalog.new([m("x", ~s(, "blocks": {"entry@1": {}}))])

    for {ms, want} <- [
          {[parse!(@demo), m("demo")], "given twice"},
          {[m("halyard")], "only the baseline"},
          {[m("a", ~s(, "requires": ["b"]))], "requires b, which is not in the set"},
          {[m("a", ~s(, "requires": ["b"])), m("b", ~s(, "requires": ["a"]))], "cycle"},
          {[m("a", ~s(, "requires": ["b"], "lenses": {"l@1": {"blocks": ["b.nope@1"]}})), m("b")],
           "b.nope@1 is not a block type"},
          {[
             m(
               "a",
               ~s(, "requires": ["b"], "blocks": {"x@1": {"props": {"s": {"type": "b.nope"}}}})
             ),
             m("b")
           ], "unknown struct"},
          {[
             m("a", ~s(, "requires": ["b"], "blocks": {"x@1": {"fallback": [{"to": "b.y@1"}]}})),
             m("b", ~s(, "markup": {"y@1": {}}))
           ], "target is a markup"},
          {[nil], "not a manifest"},
          {[%Manifest{halyard_manifest: 2, vocabulary: "x"}], "halyardManifest"}
        ] do
      assert {:error, msg} = Catalog.new(ms)
      assert msg =~ want
    end
  end

  test "catalog order and references across vocabularies" do
    b =
      m(
        "b",
        ~s(, "structs": {"span": {"members": {"start": {"type": "string", "default": "s"}}}}, "blocks": {"card@1": {"props": {"n": {"type": "integer", "role": "core"}}}})
      )

    a =
      m(
        "a",
        ~s(, "requires": ["b"], "blocks": {"x@1": {"props": {"s": {"type": "list<b.span>", "default": [{}]}}, "fallback": [{"to": "b.card@1", "props": {"n": {"value": 1}}}]}}, "lenses": {"l@1": {"blocks": ["b.card@1", "a.x@1"]}}, "decorations": {"d@1": {"appliesTo": ["zz.unknown@1"]}})
      )

    c = Catalog.new!([b, a])
    assert Enum.map(Catalog.manifests(c), & &1.vocabulary) == ["halyard", "a", "b"]

    assert {:ok, %{ok: true, value: %{"s" => [%{"start" => "s"}]}}} =
             Catalog.decode(c, :block, "a.x@1", %{})

    assert {:ok, %{value: %{"s" => [%{"start" => "t"}]}}} =
             Catalog.decode(c, :block, "a.x@1", %{"s" => [%{"start" => "t"}]})

    assert Catalog.prop_types(c, "a.x@1") == {:ok, %{"s" => "list<b.span>"}}
    assert Catalog.decoration_applies?(c, "a.d@1", :block, "zz.unknown@1")
    refute Catalog.decoration_applies?(c, "a.d@1", :block, "halyard.entry@1")
  end

  test "caps" do
    {:ok, c} = Caps.parse("d.card@1,d.depends@2,nav@1,later@1")

    for {name, want} <- [
          {"d.card@1", true},
          {"card@1", false},
          {"d.depends@1", false},
          {"d.depends@2", true},
          {"halyard.entry@1", true},
          {"entry@1", false},
          {"halyard.related@1", true},
          {"nav@1", true},
          {"later@1", false},
          {"x.x@1", false}
        ] do
      assert Caps.has?(c, name) == want, name
    end

    assert Caps.to_string(c) == "d.card@1,d.depends@2,nav@1"

    for bad <- [
          "d.Card@1",
          "d.a@1,,d.b@1",
          ",",
          "d.a@0",
          "d.a@1\n",
          "d.card",
          String.duplicate("d.a@1,", 256) <> "d.a@1",
          "d." <> String.duplicate("a", 4093) <> "@1"
        ] do
      assert Caps.parse(bad) == {:error, :bad_caps}, bad
    end

    assert {:ok, _} = Caps.parse(String.duplicate("d.a@1,", 255) <> "d.a@1")
    assert {:ok, _} = Caps.parse("d." <> String.duplicate("a", 4092) <> "@1")
    assert Caps.format(["d.b@1", "d.a@1", "d.b@1"]) == "d.a@1,d.b@1"
    assert Caps.parse_value("h:abc") == {:ok, {:token, "h:abc"}}
    assert Caps.parse_value("h/abc") == {:error, :bad_caps}
    assert Caps.parse_value(String.duplicate("a", 65)) == {:error, :bad_caps}

    assert Caps.baseline_names() == [
             "halyard.entry@1",
             "halyard.form@1",
             "halyard.input@1",
             "halyard.related@1",
             "halyard.section@1"
           ]
  end

  test "decode takes Elixir values and atom keys" do
    m = parse!(@demo)

    {:ok, r} =
      Manifest.decode(m, :block, "demo.card@1", %{
        n: 4,
        fields: [%{field: "f", label: "F", value: "v"}],
        span: %{start: "x"}
      })

    assert r.ok and r.problems == []
    assert r.value["n"] == 4
    assert r.value["span"] == %{"start" => "x"}
    assert [%{"field" => "f"}] = r.value["fields"]
  end

  test "decode refuses integers outside the safe range" do
    m = parse!(@demo)

    for v <- [18_014_398_509_481_984.0, 1.5, 9_007_199_254_740_993] do
      {:ok, r} = Manifest.decode(m, :block, "demo.card@1", %{"n" => v})
      assert [%{code: "type"}] = r.problems
      assert r.value["n"] == 0
    end

    {:ok, r} = Manifest.decode(m, :block, "demo.card@1", %{"n" => 3.0})
    assert r.value["n"] === 3
  end

  test "decoration applies" do
    m =
      parse!(
        ~s({"halyardManifest": 1, "vocabulary": "d", "markup": {"lane@1": {}},
        "decorations": {"all@1": {}, "lanes@1": {"appliesTo": ["d.lane@1", "block"]}, "logo@1": {"appliesTo": ["page"]}}})
      )

    cat = Catalog.new!([m])

    for {decor, kind, typ, want} <- [
          {"d.all@1", :block, "halyard.entry@1", true},
          {"d.all@1", :markup, "d.lane@1", true},
          {"all@1", :markup, "d.lane@1", false},
          {"d.all@1", :link, "halyard.related@1", false},
          {"d.lanes@1", :markup, "d.lane@1", true},
          {"d.lanes@1", :markup, "lane@1", false},
          {"d.lanes@1", :markup, "halyard.section@1", false},
          {"d.lanes@1", :block, "x.anything@3", true},
          {"d.lane@1", :markup, "d.lane@1", false},
          {"d.nope@1", :block, "halyard.entry@1", false},
          {"d.logo@1", :page, "", true},
          {"d.logo@1", :block, "halyard.entry@1", false},
          {"d.all@1", :page, "", false}
        ] do
      assert Catalog.decoration_applies?(cat, decor, kind, typ) == want, decor
    end

    bad =
      parse!(
        ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["halyard.related@1"]}}})
      )

    assert {:error, msg} = Catalog.new([bad])
    assert msg =~ "applies to link"
  end

  test "kind names never become new atoms" do
    assert Manifest.kind("block") == {:ok, :block}
    assert Manifest.kind("no_such_kind_atom") == :error
  end

  test "parse does not decode a JSON string a second time" do
    json = ~s({"halyardManifest": 1, "vocabulary": "d"})
    assert {:ok, _} = Manifest.parse(json)
    assert {:error, _} = Manifest.parse(JSON.encode!(json))
  end

  test "a struct that contains itself" do
    cases = [
      # Decoding this default used to loop forever.
      ~s({"halyardManifest": 1, "vocabulary": "d", "structs": {"a": {"members": {"x": {"type": "list<a>", "default": [{}]}}}}}),
      # halyard.a is the struct itself in the baseline vocabulary.
      ~s({"halyardManifest": 1, "vocabulary": "halyard", "structs": {"a": {"members": {"x": {"type": "halyard.a", "role": "core"}}}}})
    ]

    for json <- cases do
      assert {:error, msg} = Manifest.parse(json)
      assert msg =~ "struct a: contains itself"
    end
  end

  test "a default that expands too far" do
    structs =
      Enum.map_join(0..39, ", ", fn
        39 ->
          ~s("s39": {})

        i ->
          ~s("s#{i}": {"members": {"next": {"type": "list<s#{i + 1}>", "default": [{"next": 0}, {}]}}})
      end)

    {time, result} =
      :timer.tc(fn ->
        Manifest.parse(~s({"halyardManifest": 1, "vocabulary": "d", "structs": {#{structs}}}))
      end)

    assert {:error, msg} = result
    assert msg =~ "default expands to more than 10000 values"
    assert time < 2_000_000
  end

  test "the defaults of a manifest expand to more than 100000 values in total" do
    members = Enum.map_join(0..11, ", ", &~s("m#{&1}": {"type": "list<t>", "default": [{}]}))
    zeros = Enum.map_join(0..9000, ",", fn _ -> "0" end)

    json =
      ~s({"halyardManifest": 1, "vocabulary": "d", "structs": {"t": {"members": {"x": {"type": "list<integer>", "default": [#{zeros}]}}}, "s": {"members": {#{members}}}}})

    assert {:error, msg} = Manifest.parse(json)
    assert msg =~ "the defaults expand to more than 100000 values in total"
  end

  test "decode reuses defaults" do
    zeros = Enum.map_join(1..9000, ",", fn _ -> "0" end)

    {:ok, m} =
      Manifest.parse(
        ~s({"halyardManifest": 1, "vocabulary": "d", "structs": {"t": {"members": {"x": {"type": "list<integer>", "default": [#{zeros}]}}}}, "blocks": {"b@1": {"props": {"items": {"type": "list<t>", "default": []}}}}})
      )

    items = List.duplicate(%{}, 1000)

    {time, {:ok, r}} =
      :timer.tc(fn -> Manifest.decode(m, :block, "d.b@1", %{"items" => items}) end)

    assert time < 200_000
    assert length(r.value["items"]) == 1000
    assert length(List.last(r.value["items"])["x"]) == 9000
  end

  test "counting a wide default takes time per object, not per member" do
    members = Enum.map_join(0..1999, ", ", &~s("m#{&1}": {"type": "integer", "default": 0}))
    objects = Enum.map_join(1..20_000, ",", fn _ -> "{}" end)

    json =
      ~s({"halyardManifest": 1, "vocabulary": "d", "structs": {"w": {"members": {#{members}}}, "s": {"members": {"x": {"type": "list<w>", "default": [#{objects}]}}}}})

    {time, result} = :timer.tc(fn -> Manifest.parse(json) end)
    assert {:error, msg} = result
    assert msg =~ "default expands to more than 10000 values"
    assert time < 1_000_000
  end
end
