defmodule Halyard.Resolver do
  @moduledoc """
  Answers which actions apply where on one page (spec 6). Build it once
  per page with `new/2`. Action lists hold `%Halyard.Action{}` values in
  page order.

  An action is offered only when the client runs its kind (spec 6.1.1):
  see `runs?/2`.
  """

  alias Halyard.{
    Action,
    Block,
    Caps,
    Catalog,
    Class,
    InvalidPage,
    Markup,
    Page,
    Form,
    Query,
    Tree,
    TypeName
  }

  alias Halyard.Tree.Node

  defstruct page: nil,
            root: nil,
            parent: %{},
            blocks: %{},
            markup: %{},
            marks: %{},
            catalog: nil,
            caps: %Caps{}

  @type t :: %__MODULE__{
          page: Page.t(),
          root: Node.t(),
          parent: %{optional(String.t()) => String.t()},
          blocks: %{optional(String.t()) => Block.t()},
          markup: %{optional(String.t()) => Markup.t()},
          marks: %{optional(String.t()) => {Block.t(), Halyard.Marks.mark()}},
          catalog: Catalog.t(),
          caps: Caps.t()
        }

  @type option :: {:catalog, Catalog.t()} | {:caps, Caps.t()}

  @doc """
  Resolves the page's tree. It fails on an invalid page.

  Options:

    * `:catalog` - the manifests the client knows. Default: the baseline.
    * `:caps` - the client's caps. Default: none.

  The client runs a vocabulary action kind only when the catalog has it
  as an action kind and the caps hold it. Without options it runs none.
  """
  @spec new(Page.t(), [option()]) :: {:ok, t()} | {:error, InvalidPage.t()}
  def new(%Page{} = p, opts \\ []) do
    with :ok <- Tree.validate(p), {:ok, root} <- Tree.build(p) do
      r = %__MODULE__{
        page: p,
        root: root,
        catalog: Keyword.get_lazy(opts, :catalog, &Catalog.baseline/0),
        caps: Keyword.get(opts, :caps, %Caps{})
      }

      marks =
        for b <- p.blocks, m <- Halyard.Marks.marks(b), into: %{}, do: {m.id, {b, m}}

      {:ok, index(root.children, "", %{r | marks: marks})}
    end
  end

  defp index(children, parent, r) do
    Enum.reduce(children, r, fn
      %Node{block: %Block{id: id} = b}, r ->
        %{r | parent: Map.put(r.parent, id, parent), blocks: Map.put(r.blocks, id, b)}

      %Node{markup: %Markup{id: id} = m} = c, r ->
        r = %{r | parent: Map.put(r.parent, id, parent), markup: Map.put(r.markup, id, m)}
        index(c.children, id, r)
    end)
  end

  @doc "Returns the resolved tree."
  @spec root(t()) :: Node.t()
  def root(%__MODULE__{root: root}), do: root

  defp match_markup(r, t, m) do
    not Halyard.Markup.layout?(m) and match_markup_target(r, t, m)
  end

  defp match_markup_target(_r, nil, _m), do: true
  defp match_markup_target(_r, id, m) when is_binary(id), do: id == m.id

  defp match_markup_target(r, sel, m) do
    Enum.all?(sel, fn
      {"kind", v} when is_binary(v) -> TypeName.same?(m.kind, v)
      {"parent", v} -> Map.get(r.parent, m.id) == v
      _ -> false
    end)
  end

  defp match_block(_r, nil, _b), do: true
  defp match_block(_r, id, b) when is_binary(id), do: id == b.id

  defp match_block(r, sel, b) do
    Enum.all?(sel, fn
      {"type", v} when is_binary(v) -> TypeName.same?(b.type, v)
      {"class", v} -> b.class == v
      {"parent", v} -> Map.get(r.parent, b.id) == v
      _ -> false
    end)
  end

  defp class(_r, %Block{class: ""}), do: nil
  defp class(r, %Block{class: c}), do: Map.get(r.page.classes, c)

  defp class_has?(nil, _key, _x), do: false
  defp class_has?(%Class{} = c, key, x), do: x in Map.fetch!(c, key)

  @doc """
  Reports whether the client runs the action's kind (spec 6.1.1): `open`
  with a `to`, `submit` and `dismiss` always, and a vocabulary kind when
  the catalog has it as an action kind, the caps hold it and its props
  decode. A missing or unknown kind never runs.
  """
  @spec runs?(t(), Action.t()) :: boolean()
  def runs?(%__MODULE__{}, %Action{scope: %{level: "gesture", gesture: "quote"}, kind: k})
      when k != "submit",
      do: false

  def runs?(%__MODULE__{}, %Action{kind: "open", to: to}), do: to != ""
  def runs?(%__MODULE__{}, %Action{kind: k}) when k in ["submit", "dismiss"], do: true

  def runs?(%__MODULE__{} = r, %Action{kind: k} = a) do
    TypeName.valid?(k) and
      Caps.has?(r.caps, k) and
      match?({:ok, %{ok: true}}, Catalog.decode(r.catalog, :action, k, a.props))
  end

  defp gesture_kind?(%Action{kind: k}), do: k in ["open", "submit"]

  # Placeholders are filled only in the members of the action's kind
  # (spec 6.6): `to` of open and dismiss, `until` of dismiss. A form action
  # is usable only at scope level page or markup and when its form offers
  # form actions; its subject is the form. A query form also needs no file
  # input and no `#` in the filled `to` (spec 6.5, 6.5.1).
  defp usable?(r, a, subject, target) do
    case form_of(a) do
      "" ->
        kind_usable?(r, a, subject, target)

      form ->
        a.scope.level in ["page", "markup"] and runs?(r, a) and form_usable?(r, a, form)
    end
  end

  defp form_usable?(r, a, form) do
    case form_fields(r, form) do
      {:ok, fields} ->
        case a.kind do
          "open" ->
            case fill(r, a, form, "") do
              {:ok, filled} ->
                not String.contains?(filled, "#") and
                  not Enum.any?(fields, fn {_, i} -> i.input == "file" end)

              :error ->
                false
            end

          _ ->
            true
        end

      :error ->
        false
    end
  end

  defp kind_usable?(r, a, subject, target) do
    runs?(r, a) and
      case a.kind do
        "open" ->
          match?({:ok, _}, fill(r, a, subject, target))

        "dismiss" ->
          (a.to == "" or match?({:ok, _}, fill(r, a, subject, target))) and
            (a.until == "" or match?({:ok, _}, fill_until(r, a, subject, target)))

        _ ->
          true
      end
  end

  # How many marked actions of a page count for prefetch (spec 10.3).
  @max_prefetch_actions 16

  @doc """
  Returns the paths a client may fetch early (spec 10.3), from the offered
  actions of the page: a map from path to its highest level, `"intent"` or
  `"visible"`.
  """
  @spec prefetch_paths(t()) :: %{String.t() => String.t()}
  def prefetch_paths(%__MODULE__{} = r) do
    marked =
      r.page.actions
      |> Stream.filter(&prefetch_marked?/1)
      |> Stream.filter(&(byte_size(&1.to) <= Halyard.Query.max_path()))
      |> Enum.take(@max_prefetch_actions)

    # At most 1000 paths are filled, subjects taken in page order.
    candidates =
      marked
      |> Stream.flat_map(fn a -> Enum.map(prefetch_subjects(r, a), &{a, &1}) end)
      |> Enum.take(1000)

    from_actions =
      for {%Action{prefetch: level} = a, subject} <- candidates,
          {:ok, path} <- [fill_path(r, a.to, subject, "", Halyard.Query.max_path())],
          byte_size(path) <= Halyard.Query.max_path() do
        {path, level}
      end

    Enum.reduce(from_actions, %{}, fn {path, level}, acc ->
      if byte_size(path) <= Halyard.Query.max_path() and Halyard.Nav.valid_path?(path),
        do: Map.update(acc, path, level, &if(level == "visible", do: level, else: &1)),
        else: acc
    end)
  end

  defp prefetch_marked?(%Action{prefetch: p, kind: "open", to: to, scope: scope} = a),
    do:
      p in ["intent", "visible"] and to != "" and not form_action?(a) and
        scope.level in ~w(page markup block field mark)

  defp prefetch_marked?(_), do: false

  defp prefetch_subjects(r, %{scope: %{level: "page"}}), do: [r.page.subject]

  defp prefetch_subjects(r, %{scope: %{level: "markup", target: t}}),
    do:
      for(
        %{id: id} <- r.page.markup || [],
        m = r.markup[id],
        match_markup(r, t, m),
        do: id
      )

  defp prefetch_subjects(r, %{scope: %{level: level, target: t}})
       when level in ["block", "field"],
       do: for(%{id: id} <- r.page.blocks || [], b = r.blocks[id], match_block(r, t, b), do: id)

  defp prefetch_subjects(r, %{scope: %{level: "mark", target: t}}),
    do:
      for(
        %{id: id} <- r.page.blocks || [],
        b = r.blocks[id],
        match_block(r, t, b),
        m <- Halyard.Marks.marks(b),
        do: m.id
      )

  defp prefetch_subjects(_r, _a), do: []

  @doc "Returns the page-level actions."
  @spec page_actions(t()) :: [Action.t()]
  def page_actions(%__MODULE__{} = r) do
    Enum.filter(
      r.page.actions,
      &(&1.scope.level == "page" and usable?(r, &1, r.page.subject, ""))
    )
  end

  @doc "Returns the actions on markup `id`."
  @spec markup_actions(t(), String.t()) :: [Action.t()]
  def markup_actions(%__MODULE__{} = r, id) do
    case Map.fetch(r.markup, id) do
      {:ok, m} ->
        Enum.filter(r.page.actions, fn a ->
          a.scope.level == "markup" and match_markup(r, a.scope.target, m) and
            usable?(r, a, id, "")
        end)

      :error ->
        []
    end
  end

  @doc "Returns the block-level actions on block `id`, with the non-gesture twins of gesture actions (spec 6.4)."
  @spec block_actions(t(), String.t()) :: [Action.t()]
  def block_actions(%__MODULE__{} = r, id) do
    case Map.fetch(r.blocks, id) do
      {:ok, b} ->
        cls = class(r, b)
        Enum.filter(r.page.actions, &block_action?(r, &1, b, cls))

      :error ->
        []
    end
  end

  defp block_action?(r, %Action{scope: %{level: "block"}} = a, b, cls) do
    match_block(r, a.scope.target, b) and
      (a.kind != "submit" or class_has?(cls, :actions, a.id)) and usable?(r, a, b.id, "")
  end

  defp block_action?(r, %Action{scope: %{level: "gesture", gesture: "drop"}} = a, b, _cls),
    do: drop_targets_of(r, a, b) != []

  defp block_action?(r, %Action{scope: %{level: "gesture", gesture: g}} = a, b, cls)
       when g in ["drag", "quote"],
       do:
         gesture_kind?(a) and not form_action?(a) and runs?(r, a) and
           match_block(r, a.scope.target, b) and class_has?(cls, :actions, a.id)

  defp block_action?(_r, _a, _b, _cls), do: false

  @doc """
  Returns the actions on mark `id`: actions of level `mark` whose target
  matches the mark's block. A submit applies only when the mark's own
  class lists it (spec 3.1, 6.2, 6.3). A mark the client ignores has none.
  """
  @spec mark_actions(t(), String.t()) :: [Action.t()]
  def mark_actions(%__MODULE__{} = r, id) do
    case Map.fetch(r.marks, id) do
      {:ok, {b, m}} ->
        cls = if m.class == "", do: nil, else: Map.get(r.page.classes, m.class)

        Enum.filter(r.page.actions, fn a ->
          a.scope.level == "mark" and match_block(r, a.scope.target, b) and
            (a.kind != "submit" or class_has?(cls, :actions, a.id)) and usable?(r, a, id, "")
        end)

      :error ->
        []
    end
  end

  @doc "Returns the actions on `field` of block `id`."
  @spec field_actions(t(), String.t(), String.t()) :: [Action.t()]
  def field_actions(%__MODULE__{} = r, id, field) do
    case Map.fetch(r.blocks, id) do
      {:ok, b} ->
        cls = class(r, b)

        Enum.filter(r.page.actions, fn a ->
          a.scope.level == "field" and a.scope.field == field and
            match_block(r, a.scope.target, b) and
            class_has?(cls, :edit, field) and usable?(r, a, id, "")
        end)

      :error ->
        []
    end
  end

  defp drop_targets_of(r, a, b) do
    case gesture_kind?(a) and class(r, b) do
      x when x in [false, nil] ->
        []

      cls ->
        for m <- r.page.markup,
            m = Map.get(r.markup, m.id),
            m != nil,
            match_markup(r, a.scope.target, m),
            "*" in cls.drop or m.id in cls.drop,
            usable?(r, a, b.id, m.id),
            do: m.id
    end
  end

  @doc "Returns the markup ids block `id` may be dropped on with drop action `action_id`, in markup order."
  @spec drop_targets(t(), String.t(), String.t()) :: [String.t()]
  def drop_targets(%__MODULE__{} = r, action_id, id) do
    with {:ok, b} <- Map.fetch(r.blocks, id),
         %Action{} = a <- Enum.find(r.page.actions, &(&1.id == action_id and drop?(&1))) do
      drop_targets_of(r, a, b)
    else
      _ -> []
    end
  end

  @doc "Returns the first drop action that lets block `id` land on markup `target`, or nil."
  @spec drop_action(t(), String.t(), String.t()) :: Action.t() | nil
  def drop_action(%__MODULE__{} = r, id, target) do
    case Map.fetch(r.blocks, id) do
      {:ok, b} -> Enum.find(r.page.actions, &(drop?(&1) and target in drop_targets_of(r, &1, b)))
      :error -> nil
    end
  end

  defp drop?(a), do: a.scope.level == "gesture" and a.scope.gesture == "drop"

  @doc """
  Resolves the placeholders of the action's `to` for `subject` and
  `target` (spec 6.6). Returns `:error` when a placeholder has no value.
  """
  @spec fill(t(), Action.t(), String.t(), String.t()) :: {:ok, String.t()} | :error
  def fill(%__MODULE__{} = r, %Action{to: to}, subject, target),
    do: fill_path(r, to, subject, target)

  @doc "Resolves the placeholders of the action's `until` as `fill/4` does for `to` (spec 6.6, 10.1)."
  @spec fill_until(t(), Action.t(), String.t(), String.t()) :: {:ok, String.t()} | :error
  def fill_until(%__MODULE__{} = r, %Action{until: until}, subject, target),
    do: fill_path(r, until, subject, target)

  # Gives up once the values alone pass `max` bytes, so a long value is not
  # copied again and again.
  defp fill_path(r, tmpl, subject, target, max \\ :infinity) do
    parts = Regex.split(~r/\{[^{}]*\}/, tmpl, include_captures: true)

    {out, {ok, _used}} =
      Enum.map_reduce(parts, {true, 0}, fn part, {ok, used} ->
        if String.starts_with?(part, "{") and String.ends_with?(part, "}") and
             byte_size(part) >= 2 do
          v = placeholder(r, binary_part(part, 1, byte_size(part) - 2), subject, target)
          used = used + byte_size(v)

          if max != :infinity and used > max,
            do: {"", {false, used}},
            else: {escape(v), {ok and v not in ["", ".", ".."], used}}
        else
          {part, {ok, used}}
        end
      end)

    if ok, do: {:ok, IO.iodata_to_binary(out)}, else: :error
  end

  @doc "Reports whether the markup is a form (spec 6.5)."
  @spec form?(Markup.t()) :: boolean()
  def form?(%Markup{kind: k}), do: TypeName.same?(k, Form.form_type())

  @doc """
  Returns the input blocks of form `id`: every input block in its subtree,
  in block order (spec 6.5). It returns `[]` when `id` is not a form.
  """
  @spec form_inputs(t(), String.t()) :: [Block.t()]
  def form_inputs(%__MODULE__{} = r, id) do
    case Map.fetch(r.markup, id) do
      {:ok, m} ->
        if form?(m),
          do: Enum.filter(r.page.blocks, &(Form.input?(&1) and under?(r, &1.id, id))),
          else: []

      :error ->
        []
    end
  end

  defp under?(r, item, id) do
    case Map.get(r.parent, item, "") do
      "" -> false
      ^id -> true
      p -> under?(r, p, id)
    end
  end

  defp form_ancestor?(r, id) do
    case Map.get(r.parent, id, "") do
      "" -> false
      p -> form?(r.markup[p]) or form_ancestor?(r, p)
    end
  end

  defp holds_form?(r, id),
    do: Enum.any?(r.markup, fn {mid, m} -> form?(m) and under?(r, mid, id) end)

  @doc """
  Returns the decoded inputs of form `id` with their blocks, in block
  order, or `:error` when the form offers no form action (spec 6.5): it is
  not a form, has no label, holds or lies in another form, an input name
  is empty or used twice, or an input's props do not decode.
  """
  @spec form_fields(t(), String.t()) ::
          {:ok, [{Block.t(), Halyard.Baseline.InputV1.t()}]} | :error
  def form_fields(%__MODULE__{} = r, id) do
    with {:ok, m} <- Map.fetch(r.markup, id),
         true <- form?(m) and not Markup.layout?(m),
         false <- form_ancestor?(r, id) or holds_form?(r, id),
         {:ok, fields} <- decode_inputs(form_inputs(r, id)),
         names = Enum.map(fields, &elem(&1, 1).name),
         true <- "" not in names and length(Enum.uniq(names)) == length(names) do
      {:ok, fields}
    else
      _ -> :error
    end
  end

  defp decode_inputs(blocks) do
    Enum.reduce_while(blocks, {:ok, []}, fn b, {:ok, acc} ->
      case Form.decode(b) do
        {:ok, i} -> {:cont, {:ok, [{b, i} | acc]}}
        :error -> {:halt, :error}
      end
    end)
    |> case do
      {:ok, acc} -> {:ok, Enum.reverse(acc)}
      :error -> :error
    end
  end

  @doc """
  Returns the form the action names when it is a form action (spec 6.5):
  an action of kind `submit` or `open` with a non-empty `form`. It returns
  `""` for any other action.
  """
  @spec form_of(Action.t()) :: String.t()
  def form_of(%Action{kind: k, form: form}) when k in ["open", "submit"] and is_binary(form),
    do: form

  def form_of(%Action{}), do: ""

  @doc "Reports whether the action is a form action (spec 6.5). It does not say whether it is offered."
  @spec form_action?(Action.t()) :: boolean()
  def form_action?(%Action{} = a), do: form_of(a) != ""

  @doc "Reports whether the action is a query form: an `open` form action (spec 6.5.1)."
  @spec query_form?(Action.t()) :: boolean()
  def query_form?(%Action{kind: k} = a), do: k == "open" and form_action?(a)

  @doc """
  Returns the form's actions (spec 6.5): the offered form actions that
  name form `id`, in page order, wherever their scope draws them. An
  action at scope level `markup` counts when it applies to at least one
  markup entry.
  """
  @spec form_actions(t(), String.t()) :: [Action.t()]
  def form_actions(%__MODULE__{}, ""), do: []

  def form_actions(%__MODULE__{} = r, id) do
    Enum.filter(r.page.actions, fn a ->
      form_of(a) == id and usable?(r, a, id, "") and
        (a.scope.level == "page" or
           Enum.any?(r.markup, fn {_, m} -> match_markup(r, a.scope.target, m) end))
    end)
  end

  @doc """
  Returns the action Enter in a one-line input of form `id` runs (spec
  6.5): the form's one action of weight `main`, else its only action. It
  returns nil when there is none, or when the form has an autosave action,
  where Enter keeps the input (spec 6.5.4).
  """
  @spec enter_action(t(), String.t()) :: Action.t() | nil
  def enter_action(%__MODULE__{} = r, id) do
    acts = if autosave_action(r, id) == nil, do: form_actions(r, id), else: []

    case {Enum.filter(acts, &(&1.weight == "main")), acts} do
      {[a], _} -> a
      {_, [a]} -> a
      _ -> nil
    end
  end

  # The filled `to` and the inputs of a query form the client offers (spec
  # 6.5.1).
  defp query_form(r, a) do
    form = form_of(a)

    with true <- query_form?(a) and Enum.any?(form_actions(r, form), &(&1.id == a.id)),
         {:ok, fields} <- form_fields(r, form),
         {:ok, filled} <- fill(r, a, form, "") do
      {:ok, filled, fields}
    else
      _ -> :error
    end
  end

  @doc """
  Builds the path the query form `a` opens (spec 6.5.1). Its form is
  `a.form`. `values` holds what the user entered by input name. A name
  absent from `values` takes the input's initial value; `nil` clears it. A
  `readonly` input always gives its initial value. Returns `:error` when
  the action is not an offered query form, its `to` cannot be filled, or a
  form or value breaks the rules of spec 6.5 and 6.5.1.
  """
  @spec query(t(), Action.t(), %{optional(String.t()) => term()}) ::
          {:ok, String.t()} | :error | {:error, :required | :too_long}
  def query(%__MODULE__{} = r, %Action{} = a, values) do
    with {:ok, filled, fields} <- query_form(r, a),
         {:ok, pairs, missing, n} <- pairs(fields, values, byte_size(filled)) do
      cond do
        missing -> {:error, :required}
        n > Query.max_path() -> {:error, :too_long}
        pairs == [] -> {:ok, filled}
        String.contains?(filled, "?") -> {:ok, filled <> "&" <> Enum.join(pairs, "&")}
        true -> {:ok, filled <> "?" <> Enum.join(pairs, "&")}
      end
    else
      _ -> :error
    end
  end

  # n is the length of the path so far. Pairs stop being encoded once it
  # passes the limit, so the work is bounded whatever the input size; an
  # escaped value is never shorter than the raw one.
  defp pairs(fields, values, n) do
    max = Query.max_path()

    fields
    |> Enum.reduce_while({:ok, [], false, n}, fn {_b, input}, {:ok, acc, missing, n} ->
      value =
        if input.readonly,
          do: Form.initial(input),
          else: Map.get(values, input.name, Form.initial(input))

      case Query.values(input.input, value) do
        {:ok, vs} ->
          {acc, n} =
            Enum.reduce(vs, {acc, n}, fn v, {acc, n} ->
              if n > max or n + 2 + byte_size(input.name) + byte_size(v) > max do
                {acc, max + 1}
              else
                p = escape(input.name) <> "=" <> escape(v)
                {[p | acc], n + 1 + byte_size(p)}
              end
            end)

          {:cont, {:ok, acc, missing or (input.required and vs == []), n}}

        :error ->
          {:halt, :error}
      end
    end)
    |> case do
      {:ok, acc, missing, n} -> {:ok, Enum.reverse(acc), missing, n}
      :error -> :error
    end
  end

  defp placeholder(_r, "id", subject, _target), do: subject
  defp placeholder(r, "subject", _subject, _target), do: r.page.subject
  defp placeholder(_r, "target", _subject, target), do: target

  defp placeholder(r, "props." <> prop, subject, _target) when prop != "" do
    props =
      case r.blocks do
        %{^subject => b} -> b.props
        _ -> r.markup |> Map.get(subject, %{props: %{}}) |> Map.get(:props)
      end

    case Map.get(props || %{}, prop) do
      s when is_binary(s) -> s
      _ -> ""
    end
  end

  defp placeholder(_r, _name, _subject, _target), do: ""

  @doc "Percent-encodes every byte except the unreserved characters."
  @spec escape(String.t()) :: String.t()
  def escape(s), do: URI.encode(s, &URI.char_unreserved?/1)

  @doc """
  Returns the subject's version tokens for the fields the action touches,
  or nil. The subject is a block, or for a form action its form, whatever
  `subject` is (spec 6.5).
  Only an action of kind `submit` touches fields. With `fields`, only
  those fields count: the inputs a change of an autosave action sends
  (spec 6.5.4).
  """
  @spec preconditions(t(), Action.t(), String.t(), [String.t()] | nil) ::
          %{optional(String.t()) => String.t()} | nil
  def preconditions(r, a, subject, fields \\ nil)

  def preconditions(
        %__MODULE__{} = r,
        %Action{kind: "submit", touches: touches} = a,
        subject,
        fields
      ) do
    item =
      case form_of(a) do
        "" -> Map.get(r.blocks, subject)
        form -> Map.get(r.markup, form)
      end

    touches = if fields == nil, do: touches, else: Enum.filter(touches, &(&1 in fields))
    if item != nil and touches != [], do: Map.take(item.v, touches)
  end

  def preconditions(%__MODULE__{}, %Action{}, _subject, _fields), do: nil

  @doc """
  Returns the autosave action of form `id` (spec 6.5.4): the one submit
  with `commit: "change"` among the form's actions (`form_actions/2`),
  whatever its scope. It returns nil when the form
  offers none or several, when that action has a `confirm`, or when the
  form holds a `file` input.
  """
  @spec autosave_action(t(), String.t()) :: Action.t() | nil
  def autosave_action(%__MODULE__{} = r, id) do
    with {:ok, fields} <- form_fields(r, id),
         false <- Enum.any?(fields, fn {_, i} -> i.input == "file" end),
         [%Action{confirm: ""} = a] <-
           Enum.filter(form_actions(r, id), &(&1.kind == "submit" and &1.commit == "change")) do
      a
    else
      _ -> nil
    end
  end

  @doc """
  Returns what the change of autosave action `a` on form `id` sends when
  the user keeps `value` in input `name` (spec 6.5.4): `values` with that
  one input, and the form's tokens for its field when `touches` names it.
  `effective` is the value of the input's last pending change, or nil when
  none is pending; then its value on this page counts.

  It returns `:not_offered` when `a` is not the form's autosave action,
  `name` is not a non-readonly input of the form, or a value has the wrong
  shape; `:required` when a required input has no value; and `:unchanged`
  when `value` equals the effective value.
  """
  @spec change_submit(t(), Action.t(), String.t(), String.t(), term(), term()) ::
          {:ok, %{optional(String.t()) => term()}, %{optional(String.t()) => String.t()}}
          | {:error, :not_offered | :required | :unchanged}
  def change_submit(%__MODULE__{} = r, %Action{} = a, id, name, value, effective \\ nil) do
    with %Action{id: auto} when auto == a.id <- autosave_action(r, id),
         {:ok, fields} = form_fields(r, id),
         {_, %{readonly: false} = input} <- Enum.find(fields, fn {_, i} -> i.name == name end),
         {:ok, vs} <- Query.values(input.input, value),
         {:ok, was} <-
           Query.values(
             input.input,
             if(effective == nil, do: Form.initial(input), else: effective)
           ) do
      cond do
        input.required and vs == [] ->
          {:error, :required}

        vs == was ->
          {:error, :unchanged}

        true ->
          {:ok, %{name => submit_value(input.input, vs)}, preconditions(r, a, id, [name]) || %{}}
      end
    else
      _ -> {:error, :not_offered}
    end
  end

  defp submit_value("boolean", vs), do: vs != []
  defp submit_value("multichoice", vs), do: vs
  defp submit_value(_type, [v | _]), do: v
  defp submit_value(_type, []), do: ""
end
