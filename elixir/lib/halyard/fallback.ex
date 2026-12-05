defmodule Halyard.Fallback.Item do
  @moduledoc """
  The item a code fallback gets (manifest.md 6.6). `label` is the
  effective label (manifest.md 6.2). `props` are decoded against `type`,
  with defaults.
  """
  defstruct id: "", type: "", label: "", props: %{}

  @type t :: %__MODULE__{id: String.t(), type: String.t(), label: String.t(), props: map()}
end

defmodule Halyard.Fallback.Problem do
  @moduledoc """
  A fallback failure, for logging. It holds no values. `id` is the item
  id, or the action id for a selector or placeholder. `reason` is one of
  `:no_route`, `:source_does_not_decode`, `:result_does_not_decode`,
  `:label_not_string`, `:code_failed`, `:budget`, `:selector_unmatched`
  and `:placeholder_unmatched`.
  """
  defstruct id: "", from: "", to: "", reason: nil

  @type t :: %__MODULE__{id: String.t(), from: String.t(), to: String.t(), reason: atom()}
end

defmodule Halyard.Fallback do
  @moduledoc """
  The server's type fallback (manifest.md 6): it rewrites the blocks,
  markup entries, links and region entries of a page whose types are
  outside the caps. A region entry with no route is removed; that is
  reported only when a candidate route failed (manifest.md 6.4).

  Options of `page/4`, `shell/4` and `frame/4`:

  - `:code`: code fallbacks, a list of `{from, to, fun}`. Each replaces
    the expressions of the declared step `from -> to` (manifest.md 6.6).
    `fun.(context, %Halyard.Fallback.Item{})` returns
    `{:ok, label, props}` or `{:error, reason}`. An error, any other
    return, a raise, a throw or an exit fails the step. The function must
    authorize any data it reads, as a provider does. Check the list with
    `check/2` at start.
  - `:context`: the first argument of each code fallback, such as the
    `Plug.Conn`. Default: nil.
  - `:report`: a function that gets each `Halyard.Fallback.Problem`.
  - `:strict`: turn every problem into `{:error, :fallback}`.
  """

  alias Halyard.{Action, Block, Caps, Catalog, Frame, Link, Markup, Page, Scope, TypeName}
  alias Halyard.Fallback.{Item, Problem}
  alias Halyard.Manifest.Fallback, as: Entry

  @last_resort %{block: "entry@1", markup: "section@1", link: "related@1"}
  @placeholder ~r/\{([^{}]*)\}/

  @type code :: {String.t(), String.t(), (term(), Item.t() -> {:ok, String.t(), map()} | term())}

  @doc """
  Checks that each code fallback is a declared step of the catalog, with
  type names in canonical form and a function of two arguments.
  """
  @spec check(Catalog.t(), [code()]) :: :ok | {:error, String.t()}
  def check(%Catalog{} = cat, code) do
    Enum.find_value(code, :ok, fn
      {from, to, fun} = c when is_binary(from) and is_binary(to) ->
        with true <- is_function(fun, 2),
             true <- from == TypeName.canonical(from) and to == TypeName.canonical(to),
             {:ok, kind, _} <- Catalog.lookup(cat, from),
             true <- Catalog.declares?(cat, kind, from, to) do
          nil
        else
          _ -> bad(c)
        end

      c ->
        bad(c)
    end)
  end

  defp bad({from, to, _}) when is_binary(from) and is_binary(to),
    do: {:error, "halyard: code fallback #{from} -> #{to} is not a declared step"}

  defp bad(_), do: {:error, "halyard: a code fallback is not {from, to, fun}"}

  @doc """
  Returns the page with every block, markup entry and link outside the
  caps rewritten, and selectors and placeholders adjusted (manifest.md 6).
  It returns the page itself when no item is outside the caps.
  """
  @spec page(Catalog.t(), Caps.t(), Page.t() | nil, keyword()) ::
          {:ok, Page.t() | nil} | {:error, :fallback}
  def page(cat, caps, page, opts \\ [])
  def page(_cat, _caps, nil, _opts), do: {:ok, nil}

  def page(%Catalog{} = cat, %Caps{} = caps, %Page{} = p, opts) do
    o = %{
      cat: cat,
      caps: caps,
      code: Keyword.get(opts, :code, []),
      context: Keyword.get(opts, :context),
      report: Keyword.get(opts, :report),
      strict: Keyword.get(opts, :strict, false)
    }

    {:ok, run(o, p)}
  catch
    {__MODULE__, :strict} -> {:error, :fallback}
  end

  defp run(o, p) do
    # Candidate routes per source type, computed once per page.
    types =
      Enum.map(p.blocks, & &1.type) ++
        Enum.map(p.markup, & &1.kind) ++
        Enum.map(p.links, & &1.kind) ++ Enum.map(p.regions || [], & &1.type)

    routes =
      for t <- Enum.uniq(types), not Caps.has?(o.caps, t), into: %{} do
        {t, Catalog.candidates(o.cat, t, o.caps)}
      end

    o = Map.put(o, :routes, routes)
    blocks = Enum.map(p.blocks, &rewrite(o, item(:block, &1.id, &1.type, &1.label, &1.props)))
    markup = Enum.map(p.markup, &rewrite(o, item(:markup, &1.id, &1.kind, &1.label, &1.props)))
    links = Enum.map(p.links, &rewrite(o, item(:link, &1.id, &1.kind, &1.label, &1.props)))
    regions = region_items(o, p.regions)

    if Enum.any?(blocks ++ markup ++ links ++ (regions || []), & &1.rewritten) do
      p = %{
        p
        | blocks: Enum.zip_with(p.blocks, blocks, &set_block(o, &1, &2)),
          markup: Enum.zip_with(p.markup, markup, &set_markup(o, &1, &2)),
          links: Enum.zip_with(p.links, links, &set_link/2),
          regions: apply_regions(p.regions, regions)
      }

      actions = Enum.map(p.actions, &selector(o, &1, blocks, markup))
      changed = changed_props(blocks ++ markup, actions)
      %{p | actions: Enum.map(actions, &placeholders(o, &1, changed))}
    else
      p
    end
  end

  defp region_items(_o, nil), do: nil

  defp region_items(o, rs),
    do: Enum.map(rs, &rewrite(o, item(:region, &1.id, &1.type, "", &1.props)))

  # Writes the rewritten region entries and drops the removed ones. A list
  # that becomes empty stays empty.
  defp apply_regions(nil, _items), do: nil

  defp apply_regions(rs, items) do
    for {r, it} <- Enum.zip(rs, items), not it.removed do
      if it.rewritten, do: %{r | type: it.new_typ, props: it.new_props}, else: r
    end
  end

  @doc """
  Returns the shell with its region entries outside the caps rewritten or
  removed (manifest.md 6.7). Takes the options of `page/4`. It returns the
  shell itself when no entry is outside the caps.
  """
  @spec shell(Catalog.t(), Caps.t(), Halyard.Shell.t() | nil, keyword()) ::
          {:ok, Halyard.Shell.t() | nil} | {:error, :fallback}
  def shell(cat, caps, shell, opts \\ [])
  def shell(_cat, _caps, nil, _opts), do: {:ok, nil}

  def shell(%Catalog{} = cat, %Caps{} = caps, %Halyard.Shell{} = s, opts) do
    o = %{
      cat: cat,
      caps: caps,
      code: Keyword.get(opts, :code, []),
      context: Keyword.get(opts, :context),
      report: Keyword.get(opts, :report),
      strict: Keyword.get(opts, :strict, false),
      routes: %{}
    }

    items = region_items(o, s.regions)

    if Enum.any?(items, & &1.rewritten),
      do: {:ok, %{s | regions: apply_regions(s.regions, items)}},
      else: {:ok, s}
  catch
    {__MODULE__, :strict} -> {:error, :fallback}
  end

  defp item(kind, id, typ, label, props) do
    %{
      kind: kind,
      id: id,
      typ: typ,
      label: label,
      props: props || %{},
      new_typ: nil,
      new_label: nil,
      new_props: nil,
      rewritten: false,
      removed: false
    }
  end

  defp set_block(o, %Block{} = b, %{rewritten: true} = it),
    do: %{
      b
      | type: it.new_typ,
        label: it.new_label,
        props: it.new_props,
        decor: trim_decor(o, :block, it.new_typ, b.decor)
    }

  defp set_block(_o, b, _it), do: b

  defp set_markup(o, %Markup{} = m, %{rewritten: true} = it),
    do: %{
      m
      | kind: it.new_typ,
        label: it.new_label,
        props: it.new_props,
        decor: trim_decor(o, :markup, it.new_typ, m.decor)
    }

  defp set_markup(_o, m, _it), do: m

  defp set_link(%Link{} = l, %{rewritten: true} = it),
    do: %{l | kind: it.new_typ, label: it.new_label, props: it.new_props}

  defp set_link(l, _it), do: l

  defp trim_decor(o, kind, typ, decor),
    do: Enum.filter(decor, &Catalog.decoration_applies?(o.cat, &1.name, kind, typ))

  # The label an item of `kind` and type `typ` shows when its label is
  # absent (core 3, 4, 5).
  defp default_label(:link, _id, typ),
    do: typ |> TypeName.canonical() |> String.split("@", parts: 2) |> hd()

  defp default_label(_kind, id, _typ), do: id

  # Applies the fallback to one item (manifest.md 6.3, 6.4).
  defp rewrite(o, it) do
    if Caps.has?(o.caps, it.typ) do
      it
    else
      it = %{it | rewritten: true}

      effective =
        if it.label in [nil, ""], do: default_label(it.kind, it.id, it.typ), else: it.label

      routes = Map.get_lazy(o.routes, it.typ, fn -> Catalog.candidates(o.cat, it.typ, o.caps) end)
      last = {:no_route, TypeName.canonical(it.typ), ""}
      try_routes(o, it, effective, routes, Catalog.max_applications(), last)
    end
  end

  # A region entry with no route is removed; with no candidate at all
  # nothing failed, so nothing is reported (manifest.md 6.4).
  defp try_routes(o, %{kind: :region} = it, _effective, [], _budget, {reason, from, to}) do
    if reason != :no_route,
      do: problem(o, %Problem{id: it.id, from: from, to: to, reason: reason})

    %{it | removed: true}
  end

  defp try_routes(o, it, effective, [], _budget, {reason, from, to}) do
    it = set(it, @last_resort[it.kind], effective, %{})
    problem(o, %Problem{id: it.id, from: from, to: to, reason: reason})
    it
  end

  defp try_routes(o, it, effective, [route | rest], budget, _last) do
    case walk(o, it, route, effective, it.props, budget) do
      {:ok, label, props} ->
        set(it, List.last(route).to, label, props)

      {:budget, from, to} ->
        try_routes(o, it, effective, [], 0, {:budget, from, to})

      {:fail, reason, from, to, budget} ->
        try_routes(o, it, effective, rest, budget, {reason, from, to})
    end
  end

  defp walk(_o, _it, [], label, props, _budget), do: {:ok, label, props}
  defp walk(_o, _it, [s | _], _label, _props, 0), do: {:budget, s.from, s.to}

  defp walk(o, it, [s | rest], label, props, budget) do
    case step(o, it, s, label, props) do
      {:ok, label, props} -> walk(o, it, rest, label, props, budget - 1)
      {:fail, reason} -> {:fail, reason, s.from, s.to, budget - 1}
    end
  end

  # Records the item's new type, label and props. An absent label stays
  # absent when the new type's default label equals the new label.
  defp set(it, typ, label, props) do
    label =
      if it.label in [nil, ""] and label == default_label(it.kind, it.id, typ),
        do: "",
        else: label

    %{it | new_typ: typ, new_label: label, new_props: props}
  end

  # Applies one step (manifest.md 6.3).
  defp step(o, it, s, label, props) do
    with {:src, {:ok, %{ok: true, value: src}}} <-
           {:src, Catalog.decode(o.cat, it.kind, s.from, props)},
         {:ok, label, raw} <- map_step(o, it, s, label, src),
         {:result, {:ok, %{ok: true, value: value}}} <-
           {:result, Catalog.decode(o.cat, it.kind, s.to, raw)} do
      {:ok, label, value}
    else
      {:src, _} -> {:fail, :source_does_not_decode}
      {:result, _} -> {:fail, :result_does_not_decode}
      {:fail, _} = f -> f
    end
  end

  defp map_step(o, it, s, label, src) do
    case Enum.find(o.code, fn {from, to, _} -> from == s.from and to == s.to end) do
      {_, _, fun} ->
        item = %Item{id: it.id, type: s.from, label: label, props: src}

        case call_code(fun, o.context, item) do
          {:ok, label, raw} -> {:ok, label, raw}
          :error -> {:fail, :code_failed}
        end

      nil ->
        case Entry.eval_step(s.entry, %{"label" => label, "props" => src}) do
          {:ok, label, raw} -> {:ok, label, raw}
          :error -> {:fail, :label_not_string}
        end
    end
  end

  defp call_code(fun, context, item) do
    case fun.(context, item) do
      {:ok, label, props} when is_binary(label) and is_map(props) and not is_struct(props) ->
        {:ok, label, props}

      _ ->
        :error
    end
  catch
    _, _ -> :error
  end

  defp problem(o, %Problem{} = p) do
    if o.report, do: o.report.(p)
    if o.strict, do: throw({__MODULE__, :strict})
    :ok
  end

  # Rewrites a selector's type and kind members so it matches the same
  # items as before, or none (manifest.md 6.5).
  defp selector(o, %Action{scope: %Scope{target: sel} = scope} = a, blocks, markup)
       when is_map(sel) do
    {sel, type_kept} = match_kept(blocks, sel, "type")
    {sel, kind_kept} = match_kept(markup, sel, "kind")
    kept = type_kept and kind_kept

    sel =
      if kept do
        sel
      else
        problem(o, %Problem{id: a.id, reason: :selector_unmatched})
        Map.put(sel, "unmatched", "fallback")
      end

    %{a | scope: %{scope | target: sel}}
  end

  defp selector(_o, a, _blocks, _markup), do: a

  defp match_kept(items, sel, member) do
    case Map.fetch(sel, member) do
      {:ok, x} when is_binary(x) ->
        x = TypeName.canonical(x)
        before = for it <- items, TypeName.canonical(it.typ) == x, do: it
        ids = MapSet.new(before, & &1.id)
        types = before |> Enum.map(&final/1) |> Enum.uniq()

        case types do
          [_, _ | _] ->
            {sel, false}

          _ ->
            value = List.first(types, x)
            sel = if value != x, do: Map.put(sel, member, value), else: sel
            matched = for it <- items, final(it) == value, do: it.id

            {sel,
             Enum.all?(matched, &MapSet.member?(ids, &1)) and length(matched) == MapSet.size(ids)}
        end

      _ ->
        {sel, true}
    end
  end

  defp final(%{rewritten: true, new_typ: t}), do: t
  defp final(it), do: TypeName.canonical(it.typ)

  # The prop names read by {props.<name>} placeholders whose value changed
  # on some rewritten block or markup entry.
  defp changed_props(items, actions) do
    rewritten = Enum.filter(items, & &1.rewritten)

    for a <- actions,
        tmpl <- [a.to, a.until],
        [_, "props." <> name] <- Regex.scan(@placeholder, tmpl || ""),
        name != "",
        Enum.any?(rewritten, &(prop_text(&1.props, name) != prop_text(&1.new_props, name))),
        into: MapSet.new(),
        do: name
  end

  # Reads a prop as a {props.<name>} placeholder does: a string, or "".
  defp prop_text(props, name) do
    case Map.get(props || %{}, name) do
      s when is_binary(s) -> s
      _ -> ""
    end
  end

  defp placeholders(o, %Action{} = a, changed) do
    {to, hit_to} = unmatch(a.to, changed)
    {until, hit_until} = unmatch(a.until, changed)

    if hit_to or hit_until do
      problem(o, %Problem{id: a.id, reason: :placeholder_unmatched})
      %{a | to: to, until: until}
    else
      a
    end
  end

  defp unmatch(tmpl, changed) when is_binary(tmpl) do
    out =
      Regex.replace(@placeholder, tmpl, fn
        m, "props." <> name -> if MapSet.member?(changed, name), do: "{unmatched}", else: m
        m, _ -> m
      end)

    {out, out != tmpl}
  end

  defp unmatch(tmpl, _changed), do: {tmpl, false}

  @doc """
  Applies the fallback to a frame of an outcome (manifest.md 6.7). A page
  frame is rewritten. A patch or edit frame that holds an item outside
  the caps gives nil: the server then sends the page after the submit.
  Takes the options of `page/4`.
  """
  @spec frame(Catalog.t(), Caps.t(), Frame.t() | nil, keyword()) ::
          {:ok, Frame.t() | nil} | {:error, :fallback}
  def frame(cat, caps, frame, opts \\ [])
  def frame(_cat, _caps, nil, _opts), do: {:ok, nil}

  def frame(cat, caps, %Frame{page: %Page{} = p} = f, opts) do
    with {:ok, p} <- page(cat, caps, p, opts), do: {:ok, %{f | page: p}}
  end

  def frame(_cat, caps, %Frame{} = f, _opts) do
    {blocks, markup} = frame_items(f)

    if Enum.all?(blocks, &Caps.has?(caps, &1.type)) and
         Enum.all?(markup, &Caps.has?(caps, &1.kind)),
       do: {:ok, f},
       else: {:ok, nil}
  end

  defp frame_items(%Frame{patch: %Halyard.Patch{} = p}), do: {p.blocks, p.markup}

  defp frame_items(%Frame{edit: %Halyard.Edit{} = e}) do
    {e.blocks ++ for(%{block: %Block{} = b} <- e.ops, do: b),
     e.markup ++ for(%{markup: %Markup{} = m} <- e.ops, do: m)}
  end

  # An edit given as JSON values is read as the client reads it.
  defp frame_items(%Frame{edit: e} = f) when is_map(e) and not is_struct(e) do
    case Halyard.Edit.from_map(e) do
      {:ok, e} -> frame_items(%{f | edit: e})
      _ -> {[], []}
    end
  end

  defp frame_items(%Frame{}), do: {[], []}
end
