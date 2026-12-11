defmodule Halyard.Server do
  @moduledoc """
  Server-side checks: the re-check of a submit (spec 7.1) and the strict
  check of a page against the catalog and the caps (manifest.md 4.4).
  """

  alias Halyard.{Action, Block, Caps, Catalog, Frame, Markup, Page, Problem, Resolver, Submit}

  @doc """
  Re-resolves a submit against the actions of kind `submit` on the page as
  the server now builds it (spec 7.1). It returns the action, or a
  refusal. It does not check preconditions: see
  `check_preconditions/2` and `require_preconditions/3`, and compare them
  again in the data source's write.

  A submit with `subjects` is a bulk submit (spec 6.8). It is refused in
  the order of spec 6.8: `invalid` when it breaks the shape rules, then
  `unknown_action` when the action is not a bulk action, when `target` is
  present on a bulk action that is not a drop or absent on a bulk drop, or
  naming the first subject the action does not apply to. Authorize each
  subject in the data source as well.

  The subject of a form action is its form, wherever the action is drawn
  (spec 6.5): a submit names it only with the form as `subject`. A submit
  of a form action is refused as `invalid` when a value names no input of
  the form, and a change of an autosave action (spec 6.5.4) also when it
  sends no value.
  """
  @spec check(Page.t(), Submit.t()) :: {:ok, Action.t()} | {:error, Problem.t()}
  def check(%Page{} = p, %Submit{subjects: [_ | _]} = s) do
    case Resolver.new(p) do
      {:ok, r} -> check_bulk(r, p, s)
      {:error, _} -> {:error, %Problem{code: "invalid", detail: "The page is invalid."}}
    end
  end

  def check(%Page{}, %Submit{subject_preconditions: sp}) when map_size(sp) > 0,
    do: {:error, %Problem{code: "invalid", detail: "Subject preconditions go with subjects."}}

  def check(%Page{} = p, %Submit{} = s) do
    case Resolver.new(p) do
      {:ok, r} ->
        case Enum.find(candidates(r, p, s), &(&1.id == s.action and &1.kind == "submit")) do
          nil ->
            {:error,
             %Problem{
               code: "unknown_action",
               subject: s.subject,
               detail: "This action is not available."
             }}

          a ->
            with {:ok, a} <- check_change(r, a, s), do: check_quote(a, s)
        end

      {:error, _} ->
        {:error, %Problem{code: "invalid", detail: "The page is invalid."}}
    end
  end

  # Refuses a quote submit whose values break the bounds (spec 6.4). The
  # server still has to find the quote in the block's text.
  defp check_quote(a, s) do
    case Halyard.Marks.quote?(a) and Halyard.Marks.quote_problem(s.values) do
      path when is_binary(path) ->
        {:error,
         %Problem{
           code: "invalid",
           path: path,
           subject: s.subject,
           detail: "The quote is not valid."
         }}

      _ ->
        {:ok, a}
    end
  end

  # Refuses a submit of a form action with a value whose name is not an
  # input of the form, naming the first such name in code-point order (spec
  # 6.5), and a change of an autosave action with no values (spec 6.5.4). A
  # client that does not know `commit` sends the whole form, so several
  # inputs and readonly inputs pass; the data source never writes a
  # readonly input.
  defp check_change(r, a, %Submit{subject: subject, values: values}) do
    values = values || %{}
    form = Resolver.form_of(a)

    cond do
      form == "" ->
        {:ok, a}

      map_size(values) == 0 and
          match?(%Action{id: id} when id == a.id, Resolver.autosave_action(r, form)) ->
        {:error, %Problem{code: "invalid", subject: subject, detail: "A change sends an input."}}

      true ->
        names =
          case Resolver.form_fields(r, form) do
            {:ok, fields} -> MapSet.new(fields, fn {_, i} -> i.name end)
            :error -> MapSet.new()
          end

        case values |> Map.keys() |> Enum.sort() |> Enum.find(&(not MapSet.member?(names, &1))) do
          nil ->
            {:ok, a}

          bad ->
            {:error,
             %Problem{
               code: "invalid",
               path: "/values/" <> Halyard.Wire.escape(bad),
               subject: subject,
               detail: "This form has no such input."
             }}
        end
    end
  end

  @doc """
  Compares the submit's preconditions with the version tokens (`v`) of the
  subject block or form on the page as the server now builds it (spec
  7.1, rule 3; 6.5). It returns `:ok` when they match. Otherwise it
  returns one `stale` problem per mismatch, in field order; a field that
  no longer has a token counts as changed. Preconditions on a subject that
  is neither a block nor a form give one `invalid` problem.

  This is a first line of defence, not a lock. Another write can land
  between this check and the data source's write, so the data source
  should still compare the tokens and write in one atomic step.

  For a bulk submit it compares `subject_preconditions` for each subject,
  in the order of `subjects` (spec 6.8).
  """
  @spec check_preconditions(Page.t(), Submit.t()) :: :ok | {:error, [Problem.t()]}
  def check_preconditions(%Page{} = p, %Submit{subjects: [_ | _] = ids} = s),
    do: ids |> Enum.flat_map(&check_subject(p, &1, s.subject_preconditions[&1])) |> result()

  def check_preconditions(%Page{} = p, %Submit{subject: subject, preconditions: pre}),
    do: p |> check_subject(subject, pre) |> result()

  defp check_subject(_p, _subject, pre) when pre == nil or map_size(pre) == 0, do: []

  defp check_subject(p, subject, pre) do
    case Enum.find(p.blocks, &(&1.id == subject)) ||
           Enum.find(p.markup, &(&1.id == subject and Resolver.form?(&1))) do
      nil ->
        [
          %Problem{
            code: "invalid",
            subject: subject,
            detail: "Preconditions need a block or form subject."
          }
        ]

      %{v: v} ->
        pre
        |> Map.keys()
        |> Enum.sort()
        |> Enum.reject(&(Map.fetch(v, &1) == {:ok, pre[&1]}))
        |> Enum.map(&field_problem("stale", subject, &1, "Changed by someone else."))
    end
  end

  @doc """
  Refuses a submit that lacks a precondition the client should have sent:
  a field in the action's `touches` for which the subject block or form
  has a token. A change of an autosave action needs only the field of the
  input it sends (spec 6.5.4). `action` is the one `check/2` returned. It returns `:ok`, or one
  `invalid` problem per missing field, in field order. Core 2 lets a client
  omit preconditions, so this is opt-in. It does not compare tokens; use
  `check_preconditions/2` for that.

  For a bulk submit it checks `subject_preconditions` for each subject, in
  the order of `subjects` (spec 6.8).
  """
  @spec require_preconditions(Page.t(), Action.t(), Submit.t()) :: :ok | {:error, [Problem.t()]}
  def require_preconditions(%Page{} = p, %Action{} = a, %Submit{} = s) do
    case Resolver.new(p) do
      {:ok, r} ->
        case s.subjects do
          [] -> require_subject(r, a, s.subject, s.preconditions, change_fields(r, a, s))
          ids -> Enum.flat_map(ids, &require_subject(r, a, &1, s.subject_preconditions[&1], nil))
        end
        |> result()

      {:error, _} ->
        {:error, [%Problem{code: "invalid", detail: "The page is invalid."}]}
    end
  end

  # A change of an autosave action needs only its input's field (spec 6.5.4).
  defp change_fields(r, a, s) do
    case Resolver.autosave_action(r, Resolver.form_of(a)) do
      %Action{id: id} when id == a.id -> Map.keys(s.values || %{})
      _ -> nil
    end
  end

  defp require_subject(r, a, subject, pre, fields) do
    pre = pre || %{}

    (Resolver.preconditions(r, a, subject, fields) || %{})
    |> Map.keys()
    |> Enum.sort()
    |> Enum.reject(&Map.has_key?(pre, &1))
    |> Enum.map(&field_problem("invalid", subject, &1, "Missing version for this field."))
  end

  defp check_bulk(r, p, %Submit{subjects: [first | _] = ids} = s) do
    with :ok <- bulk_shape(s) do
      a = Enum.find(p.actions, &(&1.id == s.action and Halyard.Bulk.bulk?(&1)))

      cond do
        a == nil or Halyard.Bulk.bulk_drop?(a) != (s.target != "") ->
          unknown(first)

        id = Enum.find(ids, &(Halyard.Bulk.applicable_subjects(r, a, [&1], s.target) == [])) ->
          unknown(id)

        true ->
          {:ok, a}
      end
    end
  end

  defp unknown(id),
    do:
      {:error,
       %Problem{code: "unknown_action", subject: id, detail: "This action is not available."}}

  defp bulk_shape(%Submit{subjects: ids} = s) do
    cond do
      length(ids) > Halyard.Bulk.max_subjects() ->
        {:error, %Problem{code: "invalid", detail: "Too many subjects."}}

      s.subject != "" or s.field != "" or map_size(s.preconditions) > 0 ->
        {:error,
         %Problem{
           code: "invalid",
           detail: "Subjects go without subject, field and preconditions."
         }}

      "" in ids or length(Enum.uniq(ids)) != length(ids) ->
        {:error, %Problem{code: "invalid", detail: "Subjects must be distinct block ids."}}

      Enum.any?(Map.keys(s.subject_preconditions), &(&1 not in ids)) ->
        {:error,
         %Problem{
           code: "invalid",
           detail: "Subject preconditions name a subject that is not sent."
         }}

      true ->
        :ok
    end
  end

  defp result([]), do: :ok
  defp result(problems), do: {:error, problems}

  defp field_problem(code, subject, field, detail),
    do: %Problem{
      code: code,
      path: "/fields/" <> Halyard.Wire.escape(field),
      subject: subject,
      detail: detail
    }

  defp candidates(r, p, %Submit{target: target} = s) when target != "" do
    if target in Resolver.drop_targets(r, s.action, s.subject),
      do: p.actions |> Enum.filter(&(&1.id == s.action)) |> Enum.take(-1),
      else: []
  end

  defp candidates(r, _p, %Submit{field: field} = s) when field != "",
    do: Resolver.field_actions(r, s.subject, field)

  defp candidates(r, p, s) do
    own =
      Resolver.block_actions(r, s.subject) ++
        Resolver.markup_actions(r, s.subject) ++ Resolver.mark_actions(r, s.subject)

    own = if s.subject in ["", p.subject], do: own ++ Resolver.page_actions(r), else: own
    # A form action's subject is its form, wherever it is drawn (spec 6.5):
    # only the form's actions match it.
    Enum.reject(own, &Resolver.form_action?/1) ++ Resolver.form_actions(r, s.subject)
  end

  @doc """
  Checks a page against the catalog and the caps. It returns one line per
  problem, for logs only: an invalid page, a type outside the caps and the
  baseline, a type not in the catalog, an undeclared prop, and any decoding
  problem. Decorations are checked the same way, and also fail when they
  do not apply to their item. A form with a form action that offers none,
  a bad relation source, a file input without `upload@1` and a bad query
  form are reported too (spec 6.5), as are bad region entries and region
  props (10.2.1), facts a client drops, cuts or reports, or that are
  over the server budget (2.2, 17, 19), and a `menu` that breaks the path
  rules (10.6). A page served as a menu page is checked with
  `Halyard.Menu.problems/1` too.

  Each action is checked against its kind (spec 6.1, manifest.md 4.4): a
  missing or unknown kind, a vocabulary kind outside the caps or the
  catalog and its props, a member that does not belong to the kind, an
  action of kind `open` without `to`, and a gesture action of a kind other
  than `open` or `submit`.
  """
  @spec check_page(Catalog.t(), Caps.t(), Page.t()) :: [String.t()]
  def check_page(%Catalog{} = cat, %Caps{} = caps, %Page{} = p) do
    invalid =
      case Halyard.Tree.validate(p) do
        :ok -> []
        {:error, e} -> [Exception.message(e)]
      end

    lens =
      cond do
        p.lens != "" -> item(cat, caps, :lens, "page", p.lens, p.props)
        map_size(p.props) > 0 -> ["page: props without a lens"]
        true -> []
      end

    links = Enum.flat_map(p.links, &item(cat, caps, :link, "link " <> &1.id, &1.kind, &1.props))

    invalid ++
      lens ++
      blocks(cat, caps, p.blocks) ++
      markup(cat, caps, p.markup) ++
      decor(cat, caps, :page, "page", "", p.decor) ++
      links ++
      regions(cat, caps, p.regions) ++
      Enum.flat_map(p.actions, &(action(cat, caps, &1) ++ many(&1))) ++
      forms(caps, p) ++
      facts(p) ++
      menu(p.menu)
  end

  # Facts a client drops, cuts or reports, and facts over the server budget
  # (spec 2.2, 17, 19). The budget is the server's: it counts every entry as
  # sent, where a client counts the facts it keeps.
  defp facts(p) do
    {_, probs} = Halyard.Facts.facts(p)
    reports = for pr <- probs, pr.code != "budget", do: "facts: #{pr.path}: #{pr.code}"

    case Halyard.Facts.check_budget(p.facts) do
      :ok -> reports
      {:error, _} -> reports ++ ["facts: /facts: budget"]
    end
  end

  @doc """
  Checks a shell after the caps fallback against the catalog and the caps:
  bad region entries and region types and props (spec 10.2.1), and a
  `menu` that breaks the path rules (10.6).
  """
  @spec check_shell(Catalog.t(), Caps.t(), Halyard.Shell.t()) :: [String.t()]
  def check_shell(%Catalog{} = cat, %Caps{} = caps, %Halyard.Shell{} = s),
    do: regions(cat, caps, s.regions) ++ menu(s.menu)

  # A `menu` that breaks the path rules of 10.1 (spec 10.6).
  defp menu(m) when m in [nil, ""], do: []

  defp menu(m),
    do: if(Halyard.Nav.valid_path?(m), do: [], else: ["menu: the path breaks the path rules"])

  # Bad region entries and region types and props (spec 10.2.1).
  defp regions(cat, caps, rs) do
    Halyard.Regions.problems(rs) ++
      Enum.flat_map(rs || [], &item(cat, caps, :region, "region " <> &1.id, &1.type, &1.props))
  end

  # A bulk flag on an action that cannot be a bulk action (spec 6.8).
  defp many(%Action{} = a) do
    if a.many and not Halyard.Bulk.bulk?(a),
      do: ["action " <> a.id <> ": many on an action that is not a block-level submit"],
      else: []
  end

  # Forms and input blocks (spec 6.5): a form action at a scope level other
  # than page or markup, or whose `form` is not form markup; a submit scoped
  # to form markup without `form`; a form with actions that offers none; a
  # relation input whose source a client ignores (6.5.2), a file input
  # without upload@1, and query forms whose `to` holds `#` or reuses an
  # input name as a query key, or that hold a file input (6.5.1).
  defp forms(caps, %Page{} = p) do
    case Resolver.new(p) do
      {:ok, r} ->
        inputs = Enum.flat_map(p.blocks, &input_block(caps, &1))

        actions = Enum.flat_map(p.actions, &form_member(p, &1))

        forms =
          for m <- p.markup, Resolver.form?(m), msg <- form(r, p, m), do: msg

        inputs ++ actions ++ forms

      {:error, _} ->
        []
    end
  end

  defp input_block(caps, %Block{} = b) do
    case Halyard.Form.input?(b) && Halyard.Form.decode(b) do
      {:ok, i} ->
        at = "block " <> b.id <> ": "
        rel = if i.input == "relation", do: Enum.map(relation(i.source), &(at <> &1)), else: []

        file =
          if i.input == "file" and not Caps.has?(caps, Halyard.Upload.cap()),
            do: [at <> "a file input without " <> Halyard.Upload.cap()],
            else: []

        preset =
          if i.input == "file" and (i.value != "" or i.readonly),
            do: [at <> "a file input with a value or readonly (6.5.2)"],
            else: []

        rel ++ file ++ preset

      _ ->
        []
    end
  end

  defp form_member(p, %Action{} = a) do
    at = "action " <> a.id <> ": "

    case Resolver.form_of(a) do
      "" ->
        if a.kind == "submit" and a.scope.level == "markup" and is_binary(a.scope.target) and
             form_markup?(p, a.scope.target),
           do: [at <> "a submit on form " <> a.scope.target <> " without form sends no values"],
           else: []

      form ->
        level =
          if a.scope.level in ["page", "markup"],
            do: [],
            else: [at <> "a form action at scope level " <> a.scope.level]

        markup =
          if form_markup?(p, form), do: [], else: [at <> "form " <> form <> " is not form markup"]

        level ++ markup
    end
  end

  defp form_markup?(p, id), do: Enum.any?(p.markup, &(&1.id == id and Resolver.form?(&1)))

  defp form(r, p, m) do
    at = "markup " <> m.id <> ": "
    acts = Enum.filter(p.actions, &(Resolver.form_of(&1) == m.id))

    cond do
      acts == [] ->
        []

      Resolver.form_fields(r, m.id) == :error ->
        [at <> "a form that offers no form action" <> why(r, m)]

      true ->
        {:ok, fields} = Resolver.form_fields(r, m.id)
        names = for {_, i} <- fields, do: i.name
        file = Enum.any?(fields, fn {_, i} -> i.input == "file" end)

        for %Action{kind: "open"} = a <- acts, msg <- query_form(a, names, file) do
          "action " <> a.id <> ": " <> msg
        end
    end
  end

  defp why(r, m) do
    cond do
      Halyard.Markup.layout?(m) ->
        " (no label)"

      id =
          Enum.find_value(r.markup, fn {id, c} ->
            Resolver.form?(c) and below?(r, id, m.id) and id
          end) ->
        " (it holds form " <> id <> ")"

      Enum.any?(r.markup, fn {id, c} -> Resolver.form?(c) and below?(r, m.id, id) end) ->
        " (it lies in another form)"

      Resolver.form_inputs(r, m.id) |> Enum.any?(&(Halyard.Form.decode(&1) == :error)) ->
        " (an input whose props do not decode)"

      true ->
        " (an empty or repeated input name)"
    end
  end

  # Reports whether item `id` lies below markup `anc` in the resolved tree.
  defp below?(r, id, anc) do
    case Map.get(r.parent, id, "") do
      "" -> false
      ^anc -> true
      p -> below?(r, p, anc)
    end
  end

  defp query_form(a, names, file) do
    hash = if String.contains?(a.to, "#"), do: ["a query form with # in to"], else: []
    file = if file, do: ["a query form with a file input"], else: []

    keys =
      for {key, _} <- Halyard.Query.parse(a.to), key in names do
        "input #{q(key)} is already a query key in to"
      end

    hash ++ file ++ keys
  end

  defp relation(source) do
    bad =
      if Halyard.Upload.relation_path(source, "") == nil,
        do: [" has a source a client ignores"],
        else: []

    q =
      if Enum.any?(Halyard.parse_query(source), &(elem(&1, 0) == "q")),
        do: [" has a source with the query key q"],
        else: []

    bad ++ q
  end

  @doc """
  Leaves out every action of a vocabulary kind that is not in the caps
  (spec 18.3). A server applies it to every page it sends.
  """
  @spec trim_actions(Page.t(), Caps.t()) :: Page.t()
  def trim_actions(%Page{} = p, %Caps{} = caps) do
    keep = fn a -> not Action.vocabulary_kind?(a.kind) or Caps.has?(caps, a.kind) end
    %{p | actions: Enum.filter(p.actions, keep)}
  end

  # The members each kind takes besides the shared ones (spec 6.1). A
  # vocabulary kind takes none, and no `key`.
  @kind_members %{
    "open" => [:to, :intent, :region, :prefetch, :form],
    "submit" => [:confirm, :touches, :optimistic, :order, :many, :form],
    "dismiss" => [:until, :to, :intent]
  }
  @kind_only [
    :to,
    :confirm,
    :touches,
    :optimistic,
    :order,
    :many,
    :intent,
    :until,
    :region,
    :prefetch,
    :form
  ]
  @member_names %{
    to: "to",
    confirm: "confirm",
    touches: "touches",
    optimistic: "optimistic",
    order: "order",
    many: "many",
    intent: "intent",
    until: "until",
    region: "region",
    prefetch: "prefetch",
    form: "form",
    key: "key"
  }

  defp action(cat, caps, %Action{} = a) do
    at = "action #{a.id}"

    {kind, members} =
      cond do
        a.kind == "" ->
          {[at <> ": no kind"], []}

        Map.has_key?(@kind_members, a.kind) ->
          {[], wrong_members(at, a, @kind_only -- @kind_members[a.kind])}

        Action.vocabulary_kind?(a.kind) ->
          {item(cat, caps, :action, at, a.kind, a.props),
           wrong_members(at, a, [:key | @kind_only])}

        true ->
          {[at <> ": unknown kind #{q(a.kind)}"], []}
      end

    open = if a.kind == "open" and a.to == "", do: [at <> ": kind \"open\" without to"], else: []

    gesture =
      if a.scope.level == "gesture" and a.kind not in ["open", "submit"],
        do: [at <> ": a gesture of kind #{q(a.kind)}"],
        else: []

    quote =
      if Halyard.Marks.quote?(a) and a.kind == "open",
        do: [at <> ": a quote gesture of kind \"open\""],
        else: []

    kind ++ members ++ open ++ gesture ++ quote
  end

  defp wrong_members(at, a, keys) do
    for key <- keys, Map.fetch!(a, key) not in ["", [], nil, false] do
      "#{at}: member #{q(@member_names[key])} does not belong to kind #{q(a.kind)}"
    end
  end

  @doc "Checks the page or patch of a frame like `check_page/3`."
  @spec check_frame(Catalog.t(), Caps.t(), Frame.t() | nil) :: [String.t()]
  def check_frame(_cat, _caps, nil), do: []
  def check_frame(cat, caps, %Frame{page: %Page{} = p}), do: check_page(cat, caps, p)

  def check_frame(cat, caps, %Frame{patch: %Halyard.Patch{} = patch}),
    do: blocks(cat, caps, patch.blocks) ++ markup(cat, caps, patch.markup)

  def check_frame(cat, caps, %Frame{edit: %Halyard.Edit{} = e}) do
    inserted = Enum.filter(e.ops, &(&1.op == "insert"))
    bs = for %{block: %Block{} = b} <- inserted, do: b
    ms = for %{markup: %Markup{} = m} <- inserted, do: m
    blocks(cat, caps, e.blocks ++ bs) ++ markup(cat, caps, e.markup ++ ms)
  end

  def check_frame(_cat, _caps, %Frame{}), do: []

  defp blocks(cat, caps, blocks) do
    Enum.flat_map(blocks, fn %Block{} = b ->
      where = "block " <> b.id

      item(cat, caps, :block, where, b.type, b.props) ++
        decor(cat, caps, :block, where, b.type, b.decor)
    end)
  end

  defp markup(cat, caps, markup) do
    Enum.flat_map(markup, fn %Markup{} = m ->
      where = "markup " <> m.id

      item(cat, caps, :markup, where, m.kind, m.props) ++
        decor(cat, caps, :markup, where, m.kind, m.decor)
    end)
  end

  defp item(cat, caps, kind, where, name, props) do
    case Catalog.lookup(cat, name) do
      {:ok, ^kind, t} ->
        if Caps.has?(caps, name),
          do: props(cat, kind, where, name, t, props),
          else: ["#{where}: #{kind} #{q(name)} is not in the caps"]

      _ ->
        ["#{where}: #{kind} #{q(name)} is not in the catalog"]
    end
  end

  defp decor(cat, caps, kind, where, typ, decor) do
    decor
    |> Enum.with_index()
    |> Enum.flat_map(fn {d, i} ->
      at = "#{where}: decor #{i}"
      out = item(cat, caps, :decoration, at, d.name, d.props)

      case Catalog.lookup(cat, d.name) do
        {:ok, :decoration, _} ->
          cond do
            Catalog.decoration_applies?(cat, d.name, kind, typ) -> out
            kind == :page -> out ++ ["#{at}: decoration #{q(d.name)} does not apply to a page"]
            true -> out ++ ["#{at}: decoration #{q(d.name)} does not apply to #{kind} #{q(typ)}"]
          end

        _ ->
          out
      end
    end)
  end

  defp props(cat, kind, where, name, t, props) do
    undeclared =
      for key <- Map.keys(props), not Map.has_key?(t.props, key) do
        "#{where}: prop #{q(key)} is not declared by #{name}"
      end

    {:ok, r} = Catalog.decode(cat, kind, name, props)
    Enum.sort(undeclared) ++ Enum.map(r.problems, &"#{where}: prop #{&1.path}: #{&1.code}")
  end

  defp q(s), do: inspect(s)
end
