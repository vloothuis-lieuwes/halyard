defmodule Halyard.VectorsTest do
  use ExUnit.Case, async: true

  alias Halyard.{
    Action,
    Caps,
    Catalog,
    Decor,
    Decoration,
    Frame,
    Frames,
    Manifest,
    Nav,
    Optimistic,
    Order,
    Outcome,
    Outline,
    Page,
    Resolver,
    SSE,
    Submit,
    Tree
  }

  @dir Path.expand("../../../spec/vectors", __DIR__)
  @files @dir |> Path.join("*.json") |> Path.wildcard() |> Enum.sort()

  for file <- @files,
      @external_resource(file),
      vf = JSON.decode!(File.read!(file)),
      {c, i} <- Enum.with_index(vf["cases"]),
      c["op"] != "scale" do
    @case c
    # Case names repeat across ops in one file, so the index keeps them apart.
    test "#{vf["name"]}/#{i} #{c["op"]}: #{c["name"]}" do
      assert_json(run(@case), @case["expect"])
    end
  end

  test "every vector file is run" do
    assert length(@files) >= 19
  end

  defp run(%{"op" => "tree"} = c) do
    {:ok, root} = Tree.build(page(c))
    tree_json(root)
  end

  defp run(%{"op" => "validate"} = c) do
    case Tree.validate(page(c)) do
      :ok -> nil
      {:error, e} -> e.code
    end
  end

  defp run(%{"op" => "outline"} = c) do
    {:ok, s} = Outline.render(page(c))
    s
  end

  defp run(%{"op" => "facts"} = c) do
    {facts, probs} = Halyard.Facts.facts(page(c))

    facts =
      for f <- facts,
          do:
            Map.new(
              [:label, :value, :kind, :raw, :currency, :tone, :action],
              &{Atom.to_string(&1), Map.fetch!(f, &1)}
            )

    %{"facts" => facts, "problems" => probs}
  end

  defp run(%{"op" => op} = c)
       when op in ~w(page_actions markup_actions block_actions mark_actions field_actions) do
    r = resolver(c)

    acts =
      case op do
        "page_actions" -> Resolver.page_actions(r)
        "markup_actions" -> Resolver.markup_actions(r, c["id"])
        "block_actions" -> Resolver.block_actions(r, c["id"])
        "mark_actions" -> Resolver.mark_actions(r, c["id"])
        "field_actions" -> Resolver.field_actions(r, c["id"], c["field"])
      end

    Enum.map(acts, & &1.id)
  end

  defp run(%{"op" => "marks"} = c) do
    for b <- page(c).blocks, b.id == c["id"], m <- Halyard.Marks.marks(b) do
      m = %{
        "id" => m.id,
        "start" => m.start,
        "end" => m.end,
        "label" => m.label,
        "class" => m.class
      }

      if m["class"] == "", do: Map.delete(m, "class"), else: m
    end
  end

  defp run(%{"op" => "form_actions"} = c),
    do: resolver(c) |> Resolver.form_actions(c["id"]) |> Enum.map(& &1.id)

  defp run(%{"op" => "form_enter"} = c) do
    case Resolver.enter_action(resolver(c), c["id"]) do
      nil -> nil
      a -> a.id
    end
  end

  defp run(%{"op" => "form_inputs"} = c),
    do: resolver(c) |> Resolver.form_inputs(c["id"]) |> Enum.map(& &1.id)

  defp run(%{"op" => "prefetch_paths"} = c), do: Resolver.prefetch_paths(resolver(c))

  defp run(%{"op" => "menu_entries"} = c) do
    for e <- Halyard.Menu.entries(resolver(c)),
        do: %{"id" => e.id, "label" => e.label, "path" => e.path}
  end

  defp run(%{"op" => "menu_main"} = c),
    do: Enum.map(Halyard.Menu.main_entries(resolver(c)), & &1.id)

  defp run(%{"op" => "menu_keys"} = c), do: Halyard.Menu.keys(resolver(c))

  defp run(%{"op" => "menu_of"} = c) do
    {:ok, shell} = Halyard.Shell.from_map(c["shell"])
    Halyard.Menu.menu_of(shell, page(c))
  end

  defp run(%{"op" => "select_key"} = c) do
    case Halyard.Bulk.select_key(resolver(c), c["id"]) do
      {:ok, key} -> key
      :error -> nil
    end
  end

  defp run(%{"op" => "bulk_actions"} = c) do
    for {a, subjects} <- Halyard.Bulk.bulk_actions(resolver(c), c["ids"] || []),
        do: %{"action" => a.id, "subjects" => subjects}
  end

  defp run(%{"op" => "drop_zones"} = c) do
    for {t, subjects} <- Halyard.Bulk.drop_zones(resolver(c), c["action"], c["ids"] || []),
        do: %{"target" => t, "subjects" => subjects}
  end

  defp run(%{"op" => "drop_targets"} = c) do
    r = resolver(c)
    Resolver.drop_targets(r, c["action"], c["id"])
  end

  defp run(%{"op" => "preconditions"} = c) do
    p = page(c)
    {:ok, r} = Resolver.new(p)
    Resolver.preconditions(r, action(p, c["action"]), c["id"]) || %{}
  end

  defp run(%{"op" => "fill"} = c) do
    p = page(c)
    {:ok, r} = Resolver.new(p)

    case Resolver.fill(r, action(p, c["action"]), c["subject"] || "", c["target"] || "") do
      {:ok, s} -> s
      :error -> nil
    end
  end

  defp run(%{"op" => "query"} = c) do
    p = page(c)
    {:ok, r} = Resolver.new(p)

    case Resolver.query(r, action(p, c["action"]), c["values"]) do
      {:ok, s} -> s
      :error -> nil
      {:error, reason} -> Atom.to_string(reason)
    end
  end

  defp run(%{"op" => "commit"} = c) do
    r = resolver(c)

    with %Action{} = a <- Resolver.autosave_action(r, c["id"]),
         {:ok, values, pre} <-
           Resolver.change_submit(r, a, c["id"], c["input"], c["kept"], c["effective"]) do
      %{"action" => a.id, "values" => values, "preconditions" => pre}
    else
      nil -> nil
      {:error, :not_offered} -> nil
      {:error, reason} -> Atom.to_string(reason)
    end
  end

  defp run(%{"op" => "parse_query"} = c),
    do: c["path"] |> Halyard.parse_query() |> Enum.map(&Tuple.to_list/1)

  defp run(%{"op" => "apply_frame"} = c) do
    {:ok, f} = Frame.from_map(c["frame"])

    case Frames.apply_frame(page(c), f) do
      {:ok, p} -> p
      atom -> Atom.to_string(atom)
    end
  end

  defp run(%{"op" => "diff"} = c) do
    {:ok, new} = Page.from_map(c["new"])
    diff = if c["edit"], do: &Frames.diff_edit/2, else: &Frames.diff/2

    case diff.(page(c), new) do
      %Frame{page: %Page{}} ->
        %{"kind" => "page"}

      %Frame{edit: %Halyard.Edit{} = e} = f ->
        {:ok, got} = Frames.apply_frame(page(c), f)
        assert_json(got, c["new"])

        %{
          "kind" => "edit",
          "ops" => e.ops,
          "blocks" => Enum.map(e.blocks, & &1.id),
          "markup" => Enum.map(e.markup, & &1.id),
          "classes" => e.classes |> Map.keys() |> Enum.sort()
        }

      %Frame{patch: patch} ->
        %{
          "kind" => "patch",
          "blocks" => Enum.map(patch.blocks, & &1.id),
          "markup" => Enum.map(patch.markup, & &1.id),
          "classes" => patch.classes |> Map.keys() |> Enum.sort()
        }
    end
  end

  defp run(%{"op" => "move"} = c) do
    {:ok, p} = Optimistic.move(page(c), c["id"], c["target"])
    p
  end

  defp run(%{"op" => "set"} = c) do
    {:ok, p} = Optimistic.set(page(c), catalog(c), c["id"], c["field"], c["value"])
    p
  end

  defp run(%{"op" => "flatten"} = c) do
    p = page(c)
    {:ok, root} = Tree.build(p)
    {blocks, markup} = Tree.flatten(root)
    %{p | blocks: blocks, markup: markup}
  end

  defp run(%{"op" => "optimistic"} = c) do
    {:ok, s} = Submit.from_map(c["submit"])

    case Optimistic.optimistic(page(c), s, catalog(c)) do
      {:ok, p} -> p
      :error -> nil
    end
  end

  defp run(%{"op" => "refresh_preconditions"} = c) do
    {:ok, s} = Submit.from_map(c["submit"])

    answers =
      for a <- c["answers"] do
        {:ok, sub} = Submit.from_map(a["submit"])
        {:ok, out} = Outcome.from_map(a["outcome"])
        %{submit: sub, touches: a["touches"], outcome: out}
      end

    Order.refresh_preconditions(s, answers)
  end

  defp run(%{"op" => "display"} = c) do
    pending =
      for s <- c["pending"] || [] do
        {:ok, s} = Submit.from_map(s)
        s
      end

    Optimistic.display(page(c), pending, catalog(c))
  end

  defp run(%{"op" => "field_raw"} = c) do
    case Halyard.Raw.parse(c["kind"], c["raw"], c["currency"]) do
      {:ok, v} -> v
      :none -> nil
      :malformed -> "malformed"
    end
  end

  defp run(%{"op" => "decode"} = c) do
    {:ok, kind} = Manifest.kind(c["kind"])

    case Catalog.decode(catalog(c), kind, c["type"], c["props"]) do
      {:ok, r} -> r
      :error -> nil
    end
  end

  defp run(%{"op" => "caps"} = c) do
    case Caps.parse(c["caps"]) do
      {:ok, caps} -> Caps.names(caps)
      {:error, :bad_caps} -> nil
    end
  end

  defp run(%{"op" => "format_caps"} = c), do: Caps.format(c["names"] || [])

  defp run(%{"op" => "caps_hash"} = c), do: Caps.hash(c["names"])

  defp run(%{"op" => "caps_value"} = c) do
    case Caps.parse_value(c["caps"]) do
      {:ok, {:list, caps}} -> %{"kind" => "list", "names" => Caps.names(caps)}
      {:ok, {:token, t}} -> %{"kind" => "token", "token" => t}
      {:error, _} -> nil
    end
  end

  defp run(%{"op" => "caps_snap"} = c), do: Caps.snap(Caps.profiles(c["profiles"]), c["posted"])

  defp run(%{"op" => "decor"} = c) do
    {:ok, caps} = Caps.parse(c["caps"])
    {:ok, kind} = if c["kind"] == "page", do: {:ok, :page}, else: Manifest.kind(c["kind"])

    decor =
      for d <- c["decor"] || [] do
        {:ok, d} = Decoration.from_map(d)
        d
      end

    Decor.decor_for(catalog(c), caps, kind, c["type"], decor)
  end

  defp run(%{"op" => "sse"} = c) do
    {frames, _} =
      Enum.reduce(c["chunks"], {[], SSE.new()}, fn chunk, {acc, s} ->
        {:ok, fs, s} = SSE.feed(s, chunk)
        {acc ++ fs, s}
      end)

    frames
  end

  defp run(%{"op" => "pair"} = c),
    do: Halyard.Pair.pair(page(c), page(%{"page" => c["new"]}), c["same"] == true)

  defp run(%{"op" => "sse_bytes"} = c),
    do: run(%{"op" => "sse", "chunks" => Enum.map(c["chunks_b64"], &Base.decode64!/1)})

  defp run(%{"op" => "stream_status"} = c),
    do: c["status"] |> SSE.stream_status() |> Atom.to_string()

  defp run(%{"op" => "fill_until"} = c) do
    p = page(c)
    {:ok, r} = Resolver.new(p)

    case Resolver.fill_until(r, action(p, c["action"]), c["subject"] || "", c["target"] || "") do
      {:ok, s} -> s
      :error -> nil
    end
  end

  defp run(%{"op" => "navigate"} = c), do: Nav.navigate(c["stack"], c["nav"], c["home"])

  defp run(%{"op" => "screens"} = c) do
    {:ok, s} = Submit.from_map(c["submit"])
    Nav.screens(s)
  end

  defp run(%{"op" => "nav_fallback_outcome"} = c) do
    {:ok, o} = Outcome.from_map(c["item"])
    Nav.fallback_outcome(o)
  end

  defp run(%{"op" => "nav_fallback_action"} = c) do
    {:ok, a} = Action.from_map(c["item"])
    Nav.fallback_action(a)
  end

  defp run(%{"op" => "regions_of"} = c) do
    {:ok, shell} = Halyard.Shell.from_map(c["shell"])
    Halyard.Regions.regions_of(c["page"] && page(c), shell)
  end

  defp run(%{"op" => "menu_open"} = c) do
    case Halyard.Menu.open(regions(c["regions"]), c["stacks"], menu_entry(c), c["task"] == true) do
      {:ok, stacks} -> stacks
      _ -> nil
    end
  end

  defp run(%{"op" => "current_entry"} = c) do
    case Halyard.Menu.current_entry(resolver(c), c["path"]) do
      nil -> nil
      e -> e.id
    end
  end

  defp run(%{"op" => "menu_too_many_main"} = c), do: Halyard.Menu.too_many_main?(resolver(c))

  defp run(%{"op" => "menu_stack"} = c), do: Halyard.Menu.stack(c["stack"], menu_entry(c))

  defp run(%{"op" => "region_open"} = c) do
    {:ok, a} = Action.from_map(c["open"])

    case Halyard.Regions.open(regions(c["regions"]), c["stacks"], c["from"], a, c["from_depth"]) do
      {:ok, stacks} -> stacks
      :screen -> nil
    end
  end

  defp run(%{"op" => "region_in_place"} = c) do
    case Halyard.Regions.in_place(
           regions(c["regions"]),
           c["stacks"],
           c["from"],
           c["to"],
           c["from_depth"]
         ) do
      {:ok, stacks} -> stacks
      :no -> nil
    end
  end

  defp run(%{"op" => "region_navigate"} = c) do
    {stack, close} = Halyard.Regions.navigate(c["rule"], c["stack"], c["nav"])
    %{"stack" => stack, "close" => close}
  end

  defp run(%{"op" => "region_keep"} = c),
    do: Halyard.Regions.keep(regions(c["before"]), regions(c["after"]), c["stacks"])

  defp run(%{"op" => "caps_fallback"} = c) do
    {:ok, caps} = Caps.parse(c["caps"])
    Halyard.CapsFallback.page(page(c), caps)
  end

  defp run(%{"op" => "caps_fallback_shell"} = c) do
    {:ok, caps} = Caps.parse(c["caps"])
    {:ok, shell} = Halyard.Shell.from_map(c["shell"])
    Halyard.CapsFallback.shell(shell, caps)
  end

  defp run(%{"op" => "relation_path"} = c),
    do: Halyard.Upload.relation_path(c["source"], c["text"])

  defp run(%{"op" => "create_entries"} = c),
    do: Halyard.Upload.create_entries(c["create"], c["text"])

  defp run(%{"op" => "suggest_entries"} = c), do: Halyard.Upload.suggest_entries(c["suggest"])

  defp run(%{"op" => "suggest_query"} = c),
    do:
      Halyard.Upload.suggest_query(
        Halyard.Upload.suggest_entries(c["suggest"]),
        c["text"],
        c["caret"]
      )

  defp run(%{"op" => "suggest_choices"} = c), do: Halyard.Upload.suggest_choices(page(c))

  defp run(%{"op" => "search_path"} = c) do
    {:ok, shell} = Halyard.Shell.from_map(c["shell"])
    Halyard.Search.path(shell, c["text"])
  end

  defp run(%{"op" => "search_results"} = c) do
    {:ok, r} = Resolver.new(page(c))
    Halyard.Search.results(r)
  end

  defp run(%{"op" => "check"} = c) do
    {:ok, s} = Submit.from_map(c["submit"])

    case Halyard.Server.check(page(c), s) do
      {:ok, a} -> %{"action" => a.id}
      {:error, p} -> %{p | detail: ""}
    end
  end

  defp run(%{"op" => "fallback"} = c) do
    {:ok, caps} = Caps.parse(c["caps"])

    case Halyard.Fallback.page(catalog(c), caps, page(c), strict: c["strict"] == true) do
      {:ok, p} -> p
      {:error, :fallback} -> "error"
    end
  end

  defp regions(list) do
    for r <- list || [] do
      {:ok, r} = Halyard.Region.from_map(r)
      r
    end
  end

  defp menu_entry(c) do
    {:ok, a} = Action.from_map(c["action"])
    %Halyard.Menu.Entry{id: "e", label: a.label, path: c["path"], action: a}
  end

  defp page(c) do
    {:ok, p} = Page.from_map(c["page"])
    p
  end

  # The client of the action ops runs the vocabulary kinds in `caps` whose
  # manifest is in `manifests`.
  defp resolver(c) do
    {:ok, caps} = Caps.parse(c["caps"] || "")
    {:ok, r} = Resolver.new(page(c), catalog: catalog(c), caps: caps)
    r
  end

  defp action(p, id), do: Enum.find(p.actions, &(&1.id == id)) || flunk("no action #{id}")

  defp catalog(c) do
    (c["manifests"] || [])
    |> Enum.map(fn m ->
      {:ok, m} = Manifest.parse(m)
      m
    end)
    |> Catalog.new!()
  end

  defp tree_json(n) do
    Enum.map(n.children, fn
      %{block: %{id: id}} -> id
      c -> %{"m" => c.markup.id, "c" => tree_json(c)}
    end)
  end

  defp assert_json(got, want) do
    assert got |> JSON.encode!() |> JSON.decode!() == want
  end
end

defmodule Halyard.ScaleVectorsTest do
  # The scale vectors (spec/vectors/README.md, "Scale"), as go/vectors/scale_test.go
  # runs them. Not async, so other tests do not skew the timings.
  use ExUnit.Case, async: false

  alias Halyard.{Action, Block, Edit, Frame, Frames, Markup, Op, Outline, Page, Scope, SSE, Tree}

  @file_path Path.expand("../../../spec/vectors/scale.json", __DIR__)
  @external_resource @file_path

  for c <- @file_path |> File.read!() |> JSON.decode!() |> Map.fetch!("cases") do
    @case c
    @tag timeout: 300_000
    test "scale/#{c["name"]}" do
      run_scale(@case)
    end
  end

  defp run_scale(c) do
    big = build(c["gen"])
    small = build(c["small"])

    for task <- c["run"] do
      assert json(task(big, task)) == c["expect"][task], task
    end

    if ratio = c["ratio"] do
      time_all(c, small)
      ts = time_all(c, small)
      tb = time_all(c, big)

      IO.puts(
        "scale/#{c["name"]}: small #{ms(ts)}, big #{ms(tb)}, ratio #{Float.round(tb / ts, 1)}"
      )

      if tb >= 200_000 and tb > ratio * ts do
        flunk(
          "8 times the input took #{Float.round(tb / ts, 1)} times as long " <>
            "(#{ms(tb)} against #{ms(ts)}), over #{ratio}: the work grows faster than linear"
        )
      end
    end
  end

  # The best of three runs of all tasks, in microseconds. Each run starts
  # with a collected heap, so garbage of the run before is not charged to it.
  defp time_all(c, input) do
    for _ <- 1..3, reduce: nil do
      best ->
        :erlang.garbage_collect()
        {t, _} = :timer.tc(fn -> Enum.each(c["run"], &task(input, &1)) end)
        if best == nil, do: t, else: min(best, t)
    end
  end

  defp ms(us), do: "#{Float.round(us / 1000, 1)} ms"

  defp scale_page(blocks) do
    %Page{
      halyard: "2.1",
      path: "/scale",
      title: "Scale",
      position: "1",
      blocks:
        for(
          i <- 0..(blocks - 1)//1,
          do: %Block{id: "b#{i}", type: "halyard.entry@1", label: "Item #{i}"}
        )
    }
  end

  defp flat_page(n) do
    %{
      scale_page(n)
      | markup: [
          %Markup{id: "s", kind: "halyard.section@1", label: "All", start: "b0", end: "b#{n - 1}"}
        ]
    }
  end

  defp cut(text, size) when byte_size(text) > size do
    <<chunk::binary-size(^size), rest::binary>> = text
    [chunk | cut(rest, size)]
  end

  defp cut(text, _size), do: [text]

  defp build(%{"kind" => "flat", "n" => n}), do: {:page, flat_page(n)}

  defp build(%{"kind" => "sections", "s" => s, "k" => k}) do
    markup =
      for j <- 0..(s - 1)//1 do
        %Markup{
          id: "s#{j}",
          kind: "halyard.section@1",
          label: "Section #{j}",
          start: "b#{j * k}",
          end: "b#{j * k + k - 1}"
        }
      end

    {:page, %{scale_page(s * k) | markup: markup}}
  end

  defp build(%{"kind" => "deep", "d" => d}) do
    markup =
      for j <- 0..(d - 1)//1 do
        %Markup{
          id: "m#{j}",
          kind: "halyard.section@1",
          label: "Level #{j}",
          start: "b0",
          end: "b0",
          parent: if(j > 0, do: "m#{j - 1}", else: "")
        }
      end

    {:page, %{scale_page(1) | markup: markup}}
  end

  defp build(%{"kind" => "actions", "n" => n}) do
    actions =
      for i <- 0..(n - 1)//1 do
        %Action{id: "a#{i}", label: "Action #{i}", scope: %Scope{level: "page"}, kind: "submit"}
      end

    {:page, %{flat_page(1) | actions: actions}}
  end

  defp build(%{"kind" => "stream", "frames" => frames, "chunk" => chunk}) do
    text =
      Enum.map_join(0..(frames - 1)//1, fn i ->
        ~s(event: frame\ndata: {"position": "#{i}", "reload": true}\n\n)
      end)

    {:chunks, cut(text, chunk)}
  end

  defp build(%{"kind" => "bigframe", "n" => n, "chunk" => chunk}) do
    data = JSON.encode!(%Frame{position: "1", page: flat_page(n)})
    {:chunks, cut("event: frame\ndata: " <> data <> "\n\n", chunk)}
  end

  defp build(%{"kind" => "query", "pairs" => pairs}),
    do: {:path, "/b?" <> Enum.map_join(0..(pairs - 1)//1, "&", &"a#{&1}=v#{&1}")}

  defp digest(s),
    do: %{
      "sha256" => :crypto.hash(:sha256, s) |> Base.encode16(case: :lower),
      "bytes" => byte_size(s)
    }

  defp task({:page, p}, "validate") do
    case Tree.validate(p) do
      :ok -> nil
      {:error, e} -> e.code
    end
  end

  defp task({:page, p}, "outline") do
    {:ok, s} = Outline.render(p)
    digest(s)
  end

  defp task({:page, p}, "diff_patch") do
    {last, rest} = List.pop_at(p.blocks, -1)
    next = %{p | position: "2", blocks: rest ++ [%{last | label: "Changed"}]}
    diff_applied(p, next, Frames.diff(p, next))
  end

  defp task({:page, p}, "diff_edit") do
    {moved, rest} = List.pop_at(p.blocks, -1)
    first = hd(p.blocks).id
    before = List.last(rest).id

    markup =
      Enum.map(p.markup, fn m ->
        m = if m.start == first, do: %{m | start: moved.id}, else: m
        if m.end == moved.id, do: %{m | end: before}, else: m
      end)

    next = %{p | position: "2", blocks: [moved | rest], markup: markup}
    diff_applied(p, next, Frames.diff_edit(p, next))
  end

  defp task({:page, p}, "apply_reverse") do
    ops = for i <- 1..(length(p.blocks) - 1)//1, do: %Op{op: "move", id: "b#{i}", into: "s"}
    {:ok, out} = Frames.apply_frame(p, %Frame{position: "2", base: "1", edit: %Edit{ops: ops}})
    {:ok, s} = Outline.render(out)
    digest(s)
  end

  defp task({:chunks, chunks}, "sse") do
    {count, last, _} =
      Enum.reduce(chunks, {0, "", SSE.new()}, fn chunk, {count, last, s} ->
        {:ok, fs, s} = SSE.feed(s, chunk)

        case List.last(fs) do
          nil -> {count, last, s}
          f -> {count + length(fs), f.position, s}
        end
      end)

    %{"count" => count, "last" => last}
  end

  defp task({:path, path}, "parse_query") do
    case Halyard.parse_query(path) do
      [] -> %{"count" => 0}
      pairs -> %{"count" => length(pairs), "last" => pairs |> List.last() |> Tuple.to_list()}
    end
  end

  defp diff_applied(old, next, f) do
    {:ok, out} = Frames.apply_frame(old, f)
    assert Frames.json_equal?(out, next), "applying the diff does not give the new page"

    case f do
      %Frame{page: %Page{}} -> %{"kind" => "page"}
      %Frame{edit: %Edit{}} -> %{"kind" => "edit"}
      %Frame{patch: patch} -> %{"kind" => "patch", "blocks" => Enum.map(patch.blocks, & &1.id)}
    end
  end

  defp json(v), do: v |> JSON.encode!() |> JSON.decode!()
end
