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
     ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["block", "lane@1"]}}}),
     ""},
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
     "also used"}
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
    "links": {"depends@1": {}}})

  test "catalog" do
    c = Catalog.new!([parse!(@demo)])
    types = Catalog.types(c)
    assert hd(types) == {:block, "entry@1"}
    assert List.last(types) == {:link, "depends@1"}
    assert {:ok, :block, _} = Catalog.lookup(c, "card")

    assert Catalog.prop_types(c, "card@1") ==
             {:ok, %{"fields" => "list<halyard.field>", "span" => "demo.span", "n" => "integer"}}

    assert Catalog.prop_types(c, "depends@1") == :error
    assert Catalog.decode(c, :link, "card@1", %{}) == :error

    assert String.starts_with?(
             Catalog.catalog_json(c),
             ~s({"types":[{"kind":"block","name":"entry@1"})
           )

    assert %{"manifests" => [%{"vocabulary" => "halyard"}, %{"vocabulary" => "demo"}]} =
             Catalog.manifests_map(c)
  end

  test "catalog refuses clashes and invalid manifests" do
    dup_type = parse!(~s({"halyardManifest": 1, "vocabulary": "other", "markup": {"card@1": {}}}))
    dup_vocab = parse!(~s({"halyardManifest": 1, "vocabulary": "demo"}))
    base_clash = parse!(~s({"halyardManifest": 1, "vocabulary": "x", "blocks": {"entry@1": {}}}))

    for ms <- [
          [parse!(@demo), dup_type],
          [parse!(@demo), dup_vocab],
          [base_clash],
          [nil],
          [%Manifest{halyard_manifest: 2, vocabulary: "x"}]
        ] do
      assert {:error, _} = Catalog.new(ms)
    end

    assert {:error, msg} = Catalog.new([parse!(@demo), dup_type])
    assert msg =~ "type card@1 is in demo and other"
  end

  test "caps" do
    {:ok, c} = Caps.parse("card,depends@2")

    for {name, want} <- [
          {"card@1", true},
          {"card", true},
          {"depends@1", false},
          {"depends@2", true},
          {"entry", true},
          {"related@1", true},
          {"x@1", false}
        ] do
      assert Caps.has?(c, name) == want, name
    end

    assert Caps.to_string(c) == "card@1,depends@2"

    for bad <- [
          "Card",
          "a,,b",
          ",",
          "a@0",
          "a\n",
          String.duplicate("a,", 256) <> "a",
          String.duplicate("a", 4097)
        ] do
      assert Caps.parse(bad) == {:error, :bad_caps}
    end

    assert {:ok, _} = Caps.parse(String.duplicate("a,", 255) <> "a")
    assert Caps.format(["b@1", "a", "b"]) == "a@1,b@1"
    assert Caps.baseline_names() == ["entry@1", "related@1", "section@1"]
  end

  test "decode takes Elixir values and atom keys" do
    m = parse!(@demo)

    {:ok, r} =
      Manifest.decode(m, :block, "card@1", %{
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
      {:ok, r} = Manifest.decode(m, :block, "card@1", %{"n" => v})
      assert [%{code: "type"}] = r.problems
      assert r.value["n"] == 0
    end

    {:ok, r} = Manifest.decode(m, :block, "card@1", %{"n" => 3.0})
    assert r.value["n"] === 3
  end

  test "decoration applies" do
    m =
      parse!(~s({"halyardManifest": 1, "vocabulary": "d", "markup": {"lane@1": {}},
        "decorations": {"all@1": {}, "lanes@1": {"appliesTo": ["lane@1", "block"]}}}))

    cat = Catalog.new!([m])

    for {decor, kind, typ, want} <- [
          {"all@1", :block, "entry@1", true},
          {"all", :markup, "lane", true},
          {"all@1", :link, "related@1", false},
          {"lanes@1", :markup, "lane", true},
          {"lanes@1", :markup, "section@1", false},
          {"lanes@1", :block, "anything@3", true},
          {"lane@1", :markup, "lane@1", false},
          {"nope@1", :block, "entry@1", false}
        ] do
      assert Catalog.decoration_applies?(cat, decor, kind, typ) == want, decor
    end

    bad =
      parse!(
        ~s({"halyardManifest": 1, "vocabulary": "d", "decorations": {"x@1": {"appliesTo": ["related@1"]}}})
      )

    assert {:error, msg} = Catalog.new([bad])
    assert msg =~ "applies to link"
  end

  test "kind names never become new atoms" do
    assert Manifest.kind("block") == {:ok, :block}
    assert Manifest.kind("no_such_kind_atom") == :error
  end
end
