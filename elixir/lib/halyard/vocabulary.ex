defmodule Halyard.Vocabulary do
  @moduledoc """
  Defines typed structs for a vocabulary manifest at compile time.

      defmodule MyApp.Vocab.Demo do
        use Halyard.Vocabulary, manifest: "../../../priv/demo.json"
      end

  The path is a literal string, relative to the directory of the file that
  calls `use`. The module is compiled again when the manifest changes.

  The calling module gets:

    * `manifest/0`: the parsed manifest;
    * `names/0`: every type name, for caps;
    * `decorations/0`: the decoration names.

  Each struct `name` of the manifest becomes the module `Root.Name`, and
  each type `name@N` becomes `Root.NameVN`. A name is split on hyphens and
  each part is capitalised, so `due-date@2` becomes `Root.DueDateV2`.

  Struct modules have `defstruct`, a type `t`, `from_value/1` and
  `encode/1`. Type modules also have `type_name/0`, `kind/0` and
  `decode/1`, which decodes props with defaults and problems.

  Give each vocabulary its own namespace. Compilation fails when a module
  that the manifest names already exists in another file.

  A bad manifest fails compilation with a `CompileError` on the `use` line.
  The message lists every problem with a hint.
  """

  alias Halyard.Manifest
  alias Halyard.Manifest.{Member, MemberType}

  @values Halyard.Manifest.Values
  @max_module_bytes 250
  @max_atom 255
  @max_token 80

  defmacro __using__(opts) do
    caller = __CALLER__
    rel = option!(opts, caller)
    path = Path.expand(rel, Path.dirname(caller.file))
    shown = Path.relative_to_cwd(path)
    m = load!(path, rel, shown, caller)
    records = records(m, caller.module)
    records = check_names!(records, shown, caller)
    root_doc = "The types of vocabulary #{m.vocabulary}, from `#{shown}`. #{one_line(m.doc)}"

    quote do
      @external_resource unquote(path)
      @halyard_vocabulary_doc unquote(String.trim(root_doc))
      @before_compile Halyard.Vocabulary

      unquote(root_functions(m))
      unquote_splicing(Enum.map(records, &record(m, caller.module, shown, &1)))
    end
  end

  @doc false
  defmacro __before_compile__(env) do
    if Module.get_attribute(env.module, :moduledoc) == nil do
      doc = Module.get_attribute(env.module, :halyard_vocabulary_doc)
      quote(do: @moduledoc(unquote(doc)))
    end
  end

  ## Options and loading

  defp option!(opts, caller) do
    case opts do
      [manifest: rel] when is_binary(rel) ->
        rel

      _ ->
        fail!(caller, """
        bad options for Halyard.Vocabulary: #{esc(Macro.to_string(opts))}

          Use a literal path, relative to this file:

              use Halyard.Vocabulary, manifest: "../../priv/my_vocabulary.json"\
        """)
    end
  end

  defp load!(path, rel, shown, caller) do
    data =
      case File.read(path) do
        {:ok, data} ->
          data

        {:error, reason} ->
          fail!(caller, """
          cannot read Halyard manifest #{inspect(rel)}: #{:file.format_error(reason)}

            Resolved path: #{path}
            Relative paths start at the directory of this file: #{Path.dirname(caller.file)}\
          """)
      end

    map = decode_json!(data, shown, caller)

    m =
      case Manifest.from_map(map) do
        {:ok, m} -> m
        {:error, %Halyard.DecodeError{path: p}} -> fail!(caller, shape_error(shown, map, p))
      end

    case Manifest.problems(m) do
      [] -> m
      problems -> fail!(caller, problems_text(shown, problems))
    end
  end

  defp fail!(caller, description) do
    raise CompileError, file: caller.file, line: caller.line, description: description
  end

  ## JSON

  defp decode_json!(<<0xEF, 0xBB, 0xBF, _::binary>>, shown, caller) do
    fail!(caller, """
    Halyard manifest #{shown} starts with a byte order mark.

      Save it as UTF-8 without a byte order mark.\
    """)
  end

  defp decode_json!(data, shown, caller) do
    decoders = [
      object_finish: fn pairs, old ->
        case duplicate(pairs) do
          nil -> {Map.new(pairs), old}
          key -> {{:halyard_duplicate_key, key}, old}
        end
      end
    ]

    case JSON.decode(data, nil, decoders) do
      {value, _, rest} ->
        if not (rest =~ ~r/\A[ \t\r\n]*\z/) do
          [space] = Regex.run(~r/\A[ \t\r\n]*/, rest)
          offset = byte_size(data) - byte_size(rest) + byte_size(space)
          fail!(caller, json_error(shown, data, offset, "data after the JSON value"))
        end

        case find_duplicate(value, "") do
          nil ->
            :ok

          {path, key} ->
            fail!(caller, """
            Halyard manifest #{shown} repeats the key #{esc(inspect(key))} in #{esc(pointer(path))}.

              Keep one of them. Tools that read the file disagree on which one counts.\
            """)
        end

        if not is_map(value) do
          fail!(caller, "Halyard manifest #{shown} must hold a JSON object.")
        end

        value

      {:error, {:unexpected_end, offset}} ->
        fail!(caller, json_error(shown, data, offset, "the file ends too early"))

      {:error, {:invalid_byte, offset, byte}} ->
        fail!(
          caller,
          json_error(shown, data, offset, "unexpected #{esc(inspect(<<byte>>))}")
        )

      {:error, {:unexpected_sequence, offset, "\\" <> _ = seq}} ->
        fail!(caller, json_error(shown, data, offset, "bad escape #{esc(inspect(seq))}"))

      {:error, {:unexpected_sequence, offset, seq}} ->
        fail!(caller, json_error(shown, data, offset, "number #{esc(seq)} out of range"))
    end
  end

  defp duplicate(pairs) do
    pairs
    |> Enum.reduce_while(MapSet.new(), fn {k, _}, seen ->
      if MapSet.member?(seen, k), do: {:halt, {:dup, k}}, else: {:cont, MapSet.put(seen, k)}
    end)
    |> case do
      {:dup, k} -> k
      _ -> nil
    end
  end

  defp find_duplicate({:halyard_duplicate_key, key}, path), do: {path, key}

  defp find_duplicate(map, path) when is_map(map) do
    map
    |> Enum.sort()
    |> Enum.find_value(fn {k, v} -> find_duplicate(v, path <> "/" <> Halyard.Wire.escape(k)) end)
  end

  defp find_duplicate(list, path) when is_list(list) do
    list
    |> Enum.with_index()
    |> Enum.find_value(fn {v, i} -> find_duplicate(v, "#{path}/#{i}") end)
  end

  defp find_duplicate(_, _), do: nil

  defp json_error(shown, data, offset, what) do
    # The file may hold bytes that are not UTF-8; show them as U+FFFD.
    before = binary_part(data, 0, min(offset, byte_size(data)))
    line = before |> :binary.matches("\n") |> length() |> Kernel.+(1)
    line_start = before |> String.split("\n") |> List.last() |> String.replace_invalid()
    col = String.length(line_start) + 1
    text = data |> String.split("\n") |> Enum.at(line - 1, "") |> String.replace_invalid()

    """
    Halyard manifest #{shown} is not valid JSON: #{what} at line #{line}, column #{col}.

        #{esc(cut(text, col))}
        #{String.duplicate(" ", caret(text, col))}^\
    """
  end

  # Long lines are cut around the column, so the caret still points at it.
  defp cut(text, col) do
    if String.length(text) <= 100, do: text, else: String.slice(text, max(col - 60, 0), 100)
  end

  defp caret(text, col) do
    if String.length(text) <= 100, do: col - 1, else: col - 1 - max(col - 60, 0)
  end

  ## Shape errors: a member that is unknown or has the wrong JSON type

  defp shape_error(shown, _map, "") do
    "Halyard manifest #{shown} must hold a JSON object."
  end

  defp shape_error(shown, _map, path) do
    segs = path |> String.split("/") |> tl() |> Enum.map(&unescape/1)

    detail =
      case walk({:struct, Manifest}, segs) do
        {:unknown, name, allowed} ->
          hint =
            case Manifest.Validator.did_you_mean(name, allowed) do
              nil -> ""
              s -> " Did you mean #{inspect(s)}?"
            end

          "unknown member #{esc(inspect(name))}.#{hint}\n     Allowed: #{Enum.join(allowed, ", ")}."

        {:wrong, want} ->
          "wrong type. Want #{want}."
      end

    # An unknown member is shown at its parent, a wrong one at itself.
    at_segs = if match?("unknown" <> _, detail), do: Enum.drop(segs, -1), else: segs
    at = if at_segs == [], do: "top level", else: esc(pointer(at_segs))

    """
    invalid Halyard manifest #{shown}

      #{at}: #{detail}\
    """
  end

  defp walk({:struct, mod}, [seg | rest]) do
    fields = mod.__wire_fields__()

    case Enum.find(fields, fn {_, {name, _, _}} -> name == seg end) do
      nil ->
        {:unknown, seg, Enum.map(fields, fn {_, {name, _, _}} -> name end)}

      {_, {_, type, _}} when rest == [] ->
        {:wrong, describe(type)}

      {_, {_, type, _}} ->
        walk(type, rest)
    end
  end

  defp walk({kind, t}, [_ | rest]) when kind in [:map, :list, :nil_list] do
    if rest == [], do: {:wrong, describe(t)}, else: walk(t, rest)
  end

  defp walk(type, _), do: {:wrong, describe(type)}

  defp describe(:string), do: "a string"
  defp describe(:int), do: "an integer"
  defp describe(:bool), do: "true or false"
  defp describe({kind, t}) when kind in [:list, :nil_list], do: "a list of #{plural(t)}"
  defp describe({:map, _}), do: "an object"
  defp describe({:struct, _}), do: "an object"
  defp describe(_), do: "another JSON value"

  defp plural(:string), do: "strings"
  defp plural(t), do: describe(t)

  defp pointer(path) when is_binary(path), do: if(path == "", do: "the top level", else: path)
  defp pointer(segs), do: Enum.map_join(segs, &("/" <> Halyard.Wire.escape(&1)))

  defp unescape(s), do: s |> String.replace("~1", "/") |> String.replace("~0", "~")

  ## Validation problems

  defp problems_text(shown, problems) do
    n = length(problems)
    count = if n == 1, do: "1 problem", else: "#{n} problems"

    items =
      problems
      |> Enum.with_index(1)
      |> Enum.map_join("\n\n", fn {p, i} ->
        indent = String.duplicate(" ", String.length("#{i}. ") + 2)
        first = "  #{i}. #{esc(p.where)}: #{esc(p.message)}."
        if p.hint, do: first <> "\n" <> indent <> esc(p.hint), else: first
      end)

    "invalid Halyard manifest #{shown} (#{count})\n\n" <> items
  end

  @doc false
  # Escapes control characters and cuts long words, so that manifest text
  # cannot write terminal escapes or CI commands into a log.
  def esc(s) do
    s
    |> String.replace_invalid()
    |> String.replace(~r/[\x00-\x1f\x7f\x{80}-\x{9f}\x{2028}-\x{202e}\x{2066}-\x{2069}]/u, fn c ->
      <<cp::utf8>> = c
      "\\u{" <> Integer.to_string(cp, 16) <> "}"
    end)
    |> String.split(" ")
    |> Enum.map_join(" ", fn w ->
      if String.length(w) > @max_token, do: String.slice(w, 0, @max_token) <> "…", else: w
    end)
  end

  ## Names

  defp records(m, root) do
    structs =
      for {name, s} <- Enum.sort(m.structs) do
        %{
          kind: nil,
          name: name,
          module: "Elixir.#{inspect(root)}.#{exported(name)}",
          members: s.members,
          doc: s.doc
        }
      end

    types =
      for {kind, name} <- Manifest.names(m) do
        {:ok, t} = Manifest.type(m, kind, name)
        {:ok, {_v, n, major}} = Halyard.TypeName.parse(name)
        mod = "Elixir.#{inspect(root)}.#{exported(n)}V#{major}"
        %{kind: kind, name: name, module: mod, members: t.props, doc: t.doc}
      end

    # Module names stay strings until check_names!/3 has checked their length.
    structs ++ types
  end

  @doc false
  # The name mapping of go/gen/model.go.
  def exported(s) do
    out =
      s
      |> String.split(~r/[^\p{L}\p{N}]+/u, trim: true)
      |> Enum.map_join(fn part ->
        {first, rest} = String.split_at(part, 1)
        String.upcase(first) <> rest
      end)

    if out == "" or out =~ ~r/\A\p{N}/u, do: "X" <> out, else: out
  end

  defp label(%{kind: nil, name: name}), do: "struct #{name}"
  defp label(%{kind: kind, name: name}), do: "#{kind} #{name}"

  defp check_names!(records, shown, caller) do
    problems =
      case Enum.flat_map(records, &length_problems/1) do
        [] -> clash_problems(records) ++ existing_problems(records, caller)
        too_long -> too_long
      end

    if problems != [], do: fail!(caller, problems_text(shown, problems))
    Enum.map(records, &%{&1 | module: String.to_atom(&1.module)})
  end

  defp length_problems(r) do
    mod = r.module

    module =
      if byte_size(mod) > @max_module_bytes do
        [
          %{
            where: label(r),
            message: "module name #{String.slice(mod, 7, 40)}… is #{byte_size(mod)} bytes long",
            hint:
              "The limit is #{@max_module_bytes} bytes, including \"Elixir.\", so the .beam file name fits. Use a shorter root module or name."
          }
        ]
      else
        []
      end

    members =
      for {name, _} <- Enum.sort(r.members), String.length(name) > @max_atom do
        %{
          where: "#{label(r)}: #{name}",
          message: "member name is #{String.length(name)} characters long",
          hint: "The limit is #{@max_atom} characters."
        }
      end

    module ++ members
  end

  defp clash_problems(records) do
    records
    |> Enum.group_by(&String.downcase(&1.module))
    |> Enum.filter(fn {_, rs} -> length(rs) > 1 end)
    |> Enum.sort()
    |> Enum.map(fn {_, rs} ->
      mods = rs |> Enum.map(&String.replace_prefix(&1.module, "Elixir.", "")) |> Enum.uniq()

      %{
        where: Enum.map_join(rs, " and ", &label/1),
        message: "both map to module #{Enum.join(mods, " and ")}",
        hint:
          if(length(mods) > 1,
            do:
              "Module names that differ only in case collide on file systems that ignore case, such as on macOS. Rename one of them.",
            else: "Rename one of them."
          )
      }
    end)
  end

  defp existing_problems(records, caller) do
    for r <- records,
        mod = String.to_atom(r.module),
        Code.ensure_loaded?(mod),
        source = source(mod),
        source != caller.file do
      %{
        where: label(r),
        message: "module #{inspect(mod)} already exists in #{source || "another application"}",
        hint:
          "The vocabulary would replace it. Give the vocabulary its own namespace, such as #{inspect(Module.concat(caller.module, Vocab))}."
      }
    end
  end

  defp source(mod) do
    case mod.module_info(:compile)[:source] do
      nil -> nil
      s -> List.to_string(s)
    end
  end

  ## Code

  defp root_functions(m) do
    names = for {_, name} <- Manifest.names(m), do: name
    decorations = for {:decoration, name} <- Manifest.names(m), do: name
    voc = m.vocabulary

    quote do
      @doc unquote("Returns the manifest of vocabulary #{voc}.")
      @spec manifest() :: Halyard.Manifest.t()
      def manifest, do: unquote(Macro.escape(m))

      @doc unquote("Returns every type name of vocabulary #{voc}, for caps.")
      @spec names() :: [String.t()]
      def names, do: unquote(names)

      @doc unquote(
             "Returns the decoration names of vocabulary #{voc}. A client may always ignore a decoration."
           )
      @spec decorations() :: [String.t()]
      def decorations, do: unquote(decorations)
    end
  end

  defp record(m, root, shown, r) do
    members = for {name, mem} <- Enum.sort(r.members), do: member(m, root, name, mem)
    v = Macro.var(:v, __MODULE__)
    map = Macro.var(:m, __MODULE__)

    quote do
      defmodule unquote(r.module) do
        @moduledoc unquote(record_doc(r, shown, members))

        defstruct unquote(Enum.map(members, &{&1.atom, &1.zero}))

        @type t :: unquote(struct_spec(members))

        unquote(type_functions(root, r))

        @doc false
        @spec from_value(term()) :: t()
        unquote(from_value(members, v, map))

        @doc "Returns `v` as JSON values, writing every member."
        @spec encode(t()) :: map()
        unquote(encode(members, v))
      end
    end
  end

  defp type_functions(_root, %{kind: nil}), do: nil

  defp type_functions(root, r) do
    quote do
      @doc unquote("Returns the type name `#{r.name}`.")
      @spec type_name() :: String.t()
      def type_name, do: unquote(r.name)

      @doc unquote("Returns the kind of `#{r.name}`.")
      @spec kind() :: Halyard.Manifest.kind()
      def kind, do: unquote(r.kind)

      @doc unquote("""
           Decodes the props of #{r.kind} `#{r.name}`. Returns `{:ok, value, problems}`, or
           `{:error, value, problems}` when a core prop is missing or bad.
           """)
      @spec decode(term()) :: {:ok | :error, t(), [Halyard.Manifest.Problem.t()]}
      def decode(props) do
        unquote(@values).decode(
          unquote(root).manifest(),
          unquote(r.kind),
          unquote(r.name),
          props,
          &from_value/1
        )
      end
    end
  end

  defp member(m, root, name, mem) do
    {:ok, {list, base}} = MemberType.parse(mem.type)

    {spec, zero, read, conv} =
      if MemberType.struct?(base) and foreign?(m, base) do
        # A struct of a required vocabulary: the module of that vocabulary
        # is not known here, so the member is a decoded map.
        {quote(do: map()), nil, {@values, :object}, nil}
      else
        if MemberType.struct?(base) do
          mod = struct_module(m, root, base)

          {quote(do: unquote(mod).t()), nil, {mod, :from_value}, {mod, :encode}}
        else
          {spec, zero, fun} = scalar(base)
          {spec, zero, {@values, fun}, nil}
        end
      end

    x = %{name: name, atom: String.to_atom(name), mem: mem, optional: false}

    cond do
      list ->
        Map.merge(x, %{spec: [spec], zero: [], read: {:list, read}, write: {:list, conv}})

      MemberType.struct?(base) and not Member.core?(mem) ->
        Map.merge(x, %{
          spec: quote(do: unquote(spec) | nil),
          zero: nil,
          read: {:optional, read},
          write: {:optional, conv},
          optional: true
        })

      true ->
        Map.merge(x, %{spec: spec, zero: zero, read: {:one, read}, write: {:one, conv}})
    end
  end

  defp scalar(base) when base in ["string", "enum"], do: {quote(do: String.t()), "", :string}
  defp scalar("integer"), do: {quote(do: integer()), 0, :int}
  defp scalar("number"), do: {quote(do: number()), 0.0, :number}
  defp scalar("boolean"), do: {quote(do: boolean()), false, :bool}

  defp foreign?(m, base) do
    case String.split(base, ".", parts: 2) do
      [v, _] -> v not in ["halyard", m.vocabulary]
      _ -> false
    end
  end

  defp struct_module(m, root, base) do
    {:ok, _, qualified} = Manifest.struct_def(m, base)
    [voc, name] = String.split(qualified, ".", parts: 2)

    if voc == m.vocabulary,
      do: Module.concat(root, exported(name)),
      else: Module.concat(Halyard.Baseline, exported(name))
  end

  defp struct_spec(members) do
    pairs = Enum.map(members, &{&1.atom, &1.spec})
    {:%, [], [{:__MODULE__, [], nil}, {:%{}, [], pairs}]}
  end

  defp from_value([], _v, _map) do
    quote do
      def from_value(_v), do: %__MODULE__{}
    end
  end

  defp from_value(members, v, map) do
    fields =
      for x <- members do
        field = quote(do: unquote(map)[unquote(x.name)])

        expr =
          case x.read do
            {:list, f} ->
              quote(do: unquote(@values).list(unquote(field), unquote(capture(f))))

            {:optional, f} ->
              quote(do: unquote(@values).optional(unquote(field), unquote(capture(f))))

            {:one, f} ->
              call(f, field)
          end

        {x.atom, expr}
      end

    quote do
      def from_value(unquote(v)) do
        unquote(map) = unquote(@values).object(unquote(v))
        unquote({:%, [], [{:__MODULE__, [], nil}, {:%{}, [], fields}]})
      end
    end
  end

  defp call({mod, fun}, arg), do: quote(do: unquote(mod).unquote(fun)(unquote(arg)))
  defp capture({mod, fun}), do: quote(do: &(unquote(mod).unquote(fun) / 1))

  defp encode([], _v) do
    quote do
      def encode(%__MODULE__{}), do: %{}
    end
  end

  defp encode(members, v) do
    pairs =
      for x <- members do
        value = quote(do: Map.fetch!(unquote(v), unquote(x.atom)))

        expr =
          case x.write do
            {_, nil} ->
              value

            {:list, f} ->
              quote(do: unquote(@values).list_value(unquote(value), unquote(capture(f))))

            {:optional, f} ->
              quote(do: unquote(@values).optional_value(unquote(value), unquote(capture(f))))

            {:one, f} ->
              call(f, value)
          end

        {x.name, expr}
      end

    map = {:%{}, [], pairs}
    optional = for x <- members, x.optional, do: x.name

    body =
      if optional == [],
        do: map,
        else: quote(do: unquote(@values).compact(unquote(map), unquote(optional)))

    quote do
      def encode(%__MODULE__{} = unquote(v)), do: unquote(body)
    end
  end

  ## Docs

  defp record_doc(r, shown, members) do
    head =
      case r.kind do
        nil -> "Struct #{r.name}."
        kind -> "The props of #{kind} #{r.name}."
      end

    head = String.trim("#{head} #{one_line(r.doc)}")
    title = if r.kind, do: "Props", else: "Members"

    list =
      if members == [],
        do: "None.",
        else: Enum.map_join(members, "\n", &member_doc/1)

    """
    #{head}

    Defined by `Halyard.Vocabulary` from `#{shown}`.

    ## #{title}

    #{list}
    """
  end

  defp member_doc(x) do
    mem = x.mem

    detail =
      cond do
        Member.core?(mem) -> "core"
        mem.default == :absent -> "optional"
        true -> "default `#{JSON.encode!(mem.default)}`"
      end

    values =
      if mem.values, do: ", one of #{Enum.map_join(mem.values, ", ", &"`#{&1}`")}", else: ""

    doc = if mem.doc == "", do: "", else: " - " <> one_line(mem.doc)
    "  * `#{x.name}` (`#{mem.type}`, #{detail}#{values})#{doc}"
  end

  defp one_line(s), do: s |> String.split() |> Enum.join(" ")
end
