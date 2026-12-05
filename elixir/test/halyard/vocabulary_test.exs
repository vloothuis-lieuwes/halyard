defmodule Halyard.VocabularyTest do
  # Compiles modules into the shared code server, so not async.
  use ExUnit.Case, async: false

  import ExUnit.CaptureIO

  @moduletag :tmp_dir

  @card ~s({"halyardManifest": 1, "vocabulary": "v", "blocks": {"card@1": {"props": {"owner": {"type": "string", "role": "core"}}}}})

  # Writes the manifest next to a source file and compiles the source.
  # Returns the CompileError description, or :ok.
  defp compile(dir, source, manifest \\ @card) do
    if manifest, do: File.write!(Path.join(dir, "m.json"), manifest)
    file = Path.join(dir, "vocab.ex")

    docs = Code.get_compiler_option(:docs)
    Code.put_compiler_option(:docs, true)

    try do
      for {mod, beam} <- Code.compile_string(source, file),
          do: File.write!(Path.join(dir, "#{mod}.beam"), beam)

      :ok
    rescue
      e in CompileError ->
        assert e.file == file
        assert e.line == 2
        e.description
    after
      Code.put_compiler_option(:docs, docs)
    end
  end

  defp use_manifest(mod, opts \\ ~s(manifest: "m.json")) do
    """
    defmodule #{mod} do
      use Halyard.Vocabulary, #{opts}
    end
    """
  end

  # Code.fetch_docs/1 needs a .beam file; compile/3 writes them to dir.
  defp moduledoc(dir, mod) do
    {:docs_v1, _, _, _, doc, _, _} = Code.fetch_docs(Path.join(dir, "#{mod}.beam"))
    doc
  end

  defp shown(dir), do: Path.relative_to_cwd(Path.join(dir, "m.json"))

  test "defines the modules", %{tmp_dir: dir} do
    assert compile(dir, use_manifest("VocabT.Ok")) == :ok
    # Through variables, because the modules do not exist when this file compiles.
    {root, card} = {Module.concat(VocabT, Ok), Module.concat(VocabT, "Ok.CardV1")}
    assert root.names() == ["v.card@1"]

    assert {:error, %{owner: ""}, [%{path: "/owner", code: "missing"}]} =
             card.decode(%{})

    %{"en" => doc} = moduledoc(dir, VocabT.Ok.CardV1)
    assert doc =~ "  * `owner` (`string`, core)"
  end

  test "the name mapping matches Go" do
    cases = "../go/gen/testdata/names.json" |> File.read!() |> JSON.decode!()

    for [kind, name, want] <- cases do
      got =
        case kind do
          "struct" ->
            Halyard.Vocabulary.exported(name)

          "type" ->
            # Keys are short (card@1); a full name works the same.
            full = if Halyard.TypeName.short?(name), do: "v." <> name, else: name
            {:ok, {_v, n, major}} = Halyard.TypeName.parse(full)
            Halyard.Vocabulary.exported(n) <> "V#{major}"
        end

      assert got == want, "#{kind} #{name}"
    end
  end

  describe "options" do
    test "a non-literal path", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Opt1", "manifest: @path")) == """
             bad options for Halyard.Vocabulary: [manifest: @path]

               Use a literal path, relative to this file:

                   use Halyard.Vocabulary, manifest: "../../priv/my_vocabulary.json"\
             """
    end

    test "an unknown option", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Opt2", ~s(manifest: "m.json", x: 1))) =~
               ~s(bad options for Halyard.Vocabulary: [manifest: "m.json", x: 1])
    end
  end

  describe "file and JSON errors" do
    test "a missing file", %{tmp_dir: dir} do
      msg = compile(dir, use_manifest("VocabT.Missing", ~s(manifest: "nope.json")), nil)

      assert msg == """
             cannot read Halyard manifest "nope.json": no such file or directory

               Resolved path: #{Path.join(dir, "nope.json")}
               Relative paths start at the directory of this file: #{dir}\
             """
    end

    test "bad JSON shows the line and a caret", %{tmp_dir: dir} do
      msg = compile(dir, use_manifest("VocabT.Json"), ~s({\n  "a": 1,\n  }))

      assert msg == """
             Halyard manifest #{shown(dir)} is not valid JSON: unexpected "}" at line 3, column 3.

                   }
                   ^\
             """
    end

    test "a file that ends early", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Early"), ~s({"a": )) =~
               "the file ends too early at line 1, column 7"
    end

    test "data after the JSON value", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Trail"), ~s({} {})) =~
               "data after the JSON value at line 1, column 4"
    end

    test "bytes that are not UTF-8", %{tmp_dir: dir} do
      for {json, mod} <- [
            {~s({"vocabulary": "a\xff b"}), "VocabT.Utf1"},
            {~s({"vocabulary": "a\xe2\x82), "VocabT.Utf2"}
          ] do
        msg = compile(dir, use_manifest(mod), json)
        assert msg =~ "is not valid JSON"
        assert String.valid?(msg)
      end
    end

    test "a byte order mark", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Bom"), "\uFEFF{}") =~
               "starts with a byte order mark"
    end

    test "a number out of range", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Num"), ~s({"a": 1e400})) =~
               ~s(number 1.0e400 out of range at line 1, column 7)
    end

    test "whitespace that JSON does not allow", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Nbsp"), "{}\u00A0") =~
               "data after the JSON value at line 1, column 3"
    end

    test "a JSON string that holds a manifest", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Str"), JSON.encode!(@card)) ==
               "Halyard manifest #{shown(dir)} must hold a JSON object."
    end

    test "a repeated key", %{tmp_dir: dir} do
      json =
        ~s({"halyardManifest": 1, "vocabulary": "v", "blocks": {"a@1": {"doc": "x", "doc": "y"}}})

      assert compile(dir, use_manifest("VocabT.Dup"), json) == """
             Halyard manifest #{shown(dir)} repeats the key "doc" in /blocks/a@1.

               Keep one of them. Tools that read the file disagree on which one counts.\
             """
    end
  end

  describe "shape errors" do
    test "an unknown member", %{tmp_dir: dir} do
      json =
        ~s({"halyardManifest": 1, "vocabulary": "v", "blocks": {"a@1": {"props": {"x": {"typ": "string"}}}}})

      assert compile(dir, use_manifest("VocabT.Unknown"), json) == """
             invalid Halyard manifest #{shown(dir)}

               /blocks/a@1/props/x: unknown member "typ". Did you mean "type"?
                  Allowed: type, role, default, values, doc.\
             """
    end

    test "an unknown top-level member", %{tmp_dir: dir} do
      json = ~s({"halyardManifest": 1, "vocabulary": "v", "block": {}})

      assert compile(dir, use_manifest("VocabT.Top"), json) =~
               ~s(top level: unknown member "block". Did you mean "blocks"?)
    end

    test "a wrong JSON type", %{tmp_dir: dir} do
      json = ~s({"halyardManifest": 1, "vocabulary": "v", "blocks": {"a@1": {"blocks": [1]}}})

      assert compile(dir, use_manifest("VocabT.Wrong"), json) =~
               "/blocks/a@1/blocks/0: wrong type. Want a string."

      assert compile(dir, use_manifest("VocabT.Wrong2"), ~s({"halyardManifest": 1, "doc": 5})) =~
               "/doc: wrong type. Want a string."
    end
  end

  describe "validation" do
    test "lists every problem with a hint", %{tmp_dir: dir} do
      json = ~s({"halyardManifest": 1, "vocabulary": "v", "blocks": {"card@1": {"props": {
               "owner": {"type": "strin", "role": "core"},
               "count": {"type": "integer"}}}}})

      assert compile(dir, use_manifest("VocabT.Invalid"), json) == """
             invalid Halyard manifest #{shown(dir)} (2 problems)

               1. block card@1: count: an optional member needs a default.
                  Add "default": 0, or "role": "core" to make it required.

               2. block card@1: owner: unknown struct "strin".
                  Did you mean "string"?\
             """
    end

    test "an unknown struct suggests a close name", %{tmp_dir: dir} do
      json =
        ~s({"halyardManifest": 1, "vocabulary": "v", "structs": {"span": {}}, "blocks": {"a@1": {"props": {"s": {"type": "spam"}}}}})

      assert compile(dir, use_manifest("VocabT.Struct"), json) =~
               ~s(unknown struct "spam".\n     Did you mean "span"?)
    end

    test "a default that expands too far", %{tmp_dir: dir} do
      structs =
        Enum.map_join(0..39, ", ", fn
          39 ->
            ~s("s39": {})

          i ->
            ~s("s#{i}": {"members": {"next": {"type": "list<s#{i + 1}>", "default": [{}, {}]}}})
        end)

      json = ~s({"halyardManifest": 1, "vocabulary": "v", "structs": {#{structs}}})
      {time, msg} = :timer.tc(fn -> compile(dir, use_manifest("VocabT.Big"), json) end)
      assert msg =~ "default expands to more than 10000 values"
      assert time < 2_000_000
    end
  end

  describe "names" do
    test "two names that map to one module", %{tmp_dir: dir} do
      json =
        ~s({"halyardManifest": 1, "vocabulary": "v", "structs": {"a-b": {}, "ab": {}, "x-v1": {}}, "blocks": {"x@1": {}}})

      assert compile(dir, use_manifest("VocabT.Clash"), json) == """
             invalid Halyard manifest #{shown(dir)} (2 problems)

               1. struct a-b and struct ab: both map to module VocabT.Clash.AB and VocabT.Clash.Ab.
                  Module names that differ only in case collide on file systems that ignore case, such as on macOS. Rename one of them.

               2. struct x-v1 and block v.x@1: both map to module VocabT.Clash.XV1.
                  Rename one of them.\
             """
    end

    test "a module that exists elsewhere", %{tmp_dir: dir} do
      Code.compile_string("defmodule VocabT.Taken.CardV1 do end", "/elsewhere/taken.ex")

      assert compile(dir, use_manifest("VocabT.Taken")) == """
             invalid Halyard manifest #{shown(dir)} (1 problem)

               1. block v.card@1: module VocabT.Taken.CardV1 already exists in /elsewhere/taken.ex.
                  The vocabulary would replace it. Give the vocabulary its own namespace, such as VocabT.Taken.Vocab.\
             """
    end

    test "compiling the same file again", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.Again")) == :ok
      capture_io(:stderr, fn -> assert compile(dir, use_manifest("VocabT.Again")) == :ok end)
    end

    test "a module name over 250 bytes", %{tmp_dir: dir} do
      name = String.duplicate("a", 200)
      json = ~s({"halyardManifest": 1, "vocabulary": "v", "structs": {"#{name}": {}}})
      root = "VocabT.Long" <> String.duplicate("x", 40)
      msg = compile(dir, use_manifest(root), json)
      assert msg =~ "is 259 bytes long"
      assert msg =~ "The limit is 250 bytes"
    end

    test "a member name over 255 characters", %{tmp_dir: dir} do
      name = String.duplicate("a", 256)

      json =
        ~s({"halyardManifest": 1, "vocabulary": "v", "structs": {"s": {"members": {"#{name}": {"type": "string", "role": "core"}}}}})

      assert compile(dir, use_manifest("VocabT.LongMember"), json) =~
               "member name is 256 characters long"
    end
  end

  describe "untrusted text" do
    test "stays literal in code and docs", %{tmp_dir: dir} do
      doc = ~S(#{raise "x"} \"\"\" @moduledoc false)

      json =
        JSON.encode!(%{
          "halyardManifest" => 1,
          "vocabulary" => "v",
          "doc" => doc,
          "structs" => %{"s" => %{"doc" => doc}}
        })

      assert compile(dir, use_manifest("VocabT.Literal"), json) == :ok
      %{"en" => d} = moduledoc(dir, VocabT.Literal.S)
      assert d =~ doc
    end

    test "is escaped and cut in errors", %{tmp_dir: dir} do
      key = "\e[2J::error::x\n" <> String.duplicate("b", 100)

      json =
        JSON.encode!(%{"halyardManifest" => 1, "vocabulary" => "v", "structs" => %{key => %{}}})

      msg = compile(dir, use_manifest("VocabT.Escape"), json)
      refute msg =~ "\e"
      assert msg =~ ~r/struct \\u\{1B\}\[2J::error::x\\u\{A\}b+…: bad struct name/
      refute msg =~ String.duplicate("b", 80)
    end

    test "line separators are escaped" do
      assert Halyard.Vocabulary.esc("a\u2028b\u2029c\u0085d") == "a\\u{2028}b\\u{2029}c\\u{85}d"
    end

    test "is escaped in the path of a repeated key", %{tmp_dir: dir} do
      key = "\e[2J\u2028" <> String.duplicate("b", 100)
      json = ~s({"structs": {#{JSON.encode!(key)}: {"doc": "x", "doc": "y"}}})
      msg = compile(dir, use_manifest("VocabT.DupEscape"), json)
      refute msg =~ "\e"
      refute msg =~ "\u2028"
      refute msg =~ String.duplicate("b", 80)
    end
  end

  describe "moduledoc" do
    test "the caller's own doc wins, before or after use, without warnings", %{tmp_dir: dir} do
      for {mod, src} <- [
            {VocabT.DocBefore,
             "defmodule VocabT.DocBefore do\n  @moduledoc \"Mine.\"\n  use Halyard.Vocabulary, manifest: \"m.json\"\nend\n"},
            {VocabT.DocAfter,
             "defmodule VocabT.DocAfter do\n  use Halyard.Vocabulary, manifest: \"m.json\"\n  @moduledoc \"Mine.\"\nend\n"}
          ] do
        File.write!(Path.join(dir, "m.json"), @card)
        err = capture_io(:stderr, fn -> assert compile(dir, src) == :ok end)
        assert err == ""
        assert moduledoc(dir, mod) == %{"en" => "Mine."}
      end
    end

    test "a default doc otherwise", %{tmp_dir: dir} do
      assert compile(dir, use_manifest("VocabT.DocDefault")) == :ok
      %{"en" => d} = moduledoc(dir, VocabT.DocDefault)
      assert d =~ "The types of vocabulary v"
    end
  end

  test "the baseline copy equals the spec file" do
    assert File.read!("priv/halyard.json") == File.read!("../spec/manifests/halyard.json")
  end
end
