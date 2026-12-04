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
      c <- vf["cases"] do
    @case c
    test "#{vf["name"]}/#{c["name"]}" do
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

  defp run(%{"op" => op} = c)
       when op in ~w(page_actions markup_actions block_actions field_actions) do
    r = resolver(c)

    acts =
      case op do
        "page_actions" -> Resolver.page_actions(r)
        "markup_actions" -> Resolver.markup_actions(r, c["id"])
        "block_actions" -> Resolver.block_actions(r, c["id"])
        "field_actions" -> Resolver.field_actions(r, c["id"], c["field"])
      end

    Enum.map(acts, & &1.id)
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

    case Resolver.query(
           r,
           action(p, c["action"]),
           c["subject"] || "",
           c["target"] || "",
           c["values"]
         ) do
      {:ok, s} -> s
      :error -> nil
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

  defp run(%{"op" => "decor"} = c) do
    {:ok, caps} = Caps.parse(c["caps"])
    {:ok, kind} = Manifest.kind(c["kind"])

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

  defp run(%{"op" => "side_path"} = c) do
    {:ok, shell} = Halyard.Shell.from_map(c["shell"])
    Halyard.Side.path(page(c), shell)
  end

  defp run(%{"op" => "side_navigate"} = c), do: Halyard.Side.navigate(c["stack"], c["nav"])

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
