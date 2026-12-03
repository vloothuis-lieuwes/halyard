defmodule Halyard.Resolver do
  @moduledoc """
  Answers which actions apply where on one page (spec 6). Build it once
  per page with `new/1`. Action lists hold `%Halyard.Action{}` values in
  page order.
  """

  alias Halyard.{Action, Block, Class, InvalidPage, Markup, Page, Query, Tree, TypeName}
  alias Halyard.Tree.Node

  defstruct page: nil, root: nil, parent: %{}, blocks: %{}, markup: %{}

  @type t :: %__MODULE__{
          page: Page.t(),
          root: Node.t(),
          parent: %{optional(String.t()) => String.t()},
          blocks: %{optional(String.t()) => Block.t()},
          markup: %{optional(String.t()) => Markup.t()}
        }

  @doc "Resolves the page's tree. It fails on an invalid page."
  @spec new(Page.t()) :: {:ok, t()} | {:error, InvalidPage.t()}
  def new(%Page{} = p) do
    with :ok <- Tree.validate(p), {:ok, root} <- Tree.build(p) do
      {:ok, index(root.children, "", %__MODULE__{page: p, root: root})}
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

  defp match_markup(_r, nil, _m), do: true
  defp match_markup(_r, id, m) when is_binary(id), do: id == m.id

  defp match_markup(r, sel, m) do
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

  defp usable?(r, a, subject, target) do
    to_ok? =
      case a.to do
        "" ->
          true

        _ ->
          case fill(r, a, subject, target) do
            {:ok, filled} -> not Query.query_form?(a) or Query.ok?(a, filled)
            :error -> false
          end
      end

    to_ok? and (a.until == "" or match?({:ok, _}, fill_until(r, a, subject, target)))
  end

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
    match_block(r, a.scope.target, b) and (not a.submit or class_has?(cls, :actions, a.id)) and
      usable?(r, a, b.id, "")
  end

  defp block_action?(r, %Action{scope: %{level: "gesture", gesture: "drop"}} = a, b, _cls),
    do: drop_targets_of(r, a, b) != []

  defp block_action?(r, %Action{scope: %{level: "gesture", gesture: "drag"}} = a, b, cls),
    do:
      match_block(r, a.scope.target, b) and class_has?(cls, :actions, a.id) and
        not Query.query_form?(a)

  defp block_action?(_r, _a, _b, _cls), do: false

  @doc "Returns the actions on `field` of block `id`."
  @spec field_actions(t(), String.t(), String.t()) :: [Action.t()]
  def field_actions(%__MODULE__{} = r, id, field) do
    case Map.fetch(r.blocks, id) do
      {:ok, b} ->
        cls = class(r, b)

        Enum.filter(r.page.actions, fn a ->
          a.scope.level == "field" and a.scope.field == field and
            match_block(r, a.scope.target, b) and
            (not a.submit or class_has?(cls, :edit, field)) and usable?(r, a, id, "")
        end)

      :error ->
        []
    end
  end

  defp drop_targets_of(r, a, b) do
    case class(r, b) do
      nil ->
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

  defp fill_path(r, tmpl, subject, target) do
    parts = Regex.split(~r/\{[^{}]*\}/, tmpl, include_captures: true)

    {out, ok} =
      Enum.map_reduce(parts, true, fn part, ok ->
        if String.starts_with?(part, "{") and String.ends_with?(part, "}") and
             byte_size(part) >= 2 do
          v = placeholder(r, binary_part(part, 1, byte_size(part) - 2), subject, target)
          {escape(v), ok and v not in ["", ".", ".."]}
        else
          {part, ok}
        end
      end)

    if ok, do: {:ok, IO.iodata_to_binary(out)}, else: :error
  end

  @doc """
  Builds the path a query form opens (spec 6.5.1). `values` holds what
  the user entered by input name. A name absent from `values` takes the
  input's initial value; `nil` clears it. Returns `:error` when the action
  is not a query form, its `to` cannot be filled, or a form or value breaks
  the rules of spec 6.5.1. It does not check that the action applies to
  `subject`: take the action from the action lists.
  """
  @spec query(t(), Action.t(), String.t(), String.t(), %{optional(String.t()) => term()}) ::
          {:ok, String.t()} | :error | {:error, :required | :too_long}
  def query(%__MODULE__{} = r, %Action{} = a, subject, target, values) do
    with true <- Query.query_form?(a),
         {:ok, filled} <- fill(r, a, subject, target),
         true <- Query.ok?(a, filled),
         {:ok, pairs, missing, n} <- pairs(a.form, values, byte_size(filled)) do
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
  defp pairs(form, values, n) do
    max = Query.max_path()

    form
    |> Enum.reduce_while({:ok, [], false, n}, fn input, {:ok, acc, missing, n} ->
      case Query.values(input.type, Map.get(values, input.name, input.value)) do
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

  @doc "Returns the subject block's version tokens for the fields the action touches, or nil."
  @spec preconditions(t(), Action.t(), String.t()) :: %{optional(String.t()) => String.t()} | nil
  def preconditions(%__MODULE__{} = r, %Action{touches: touches}, subject) do
    case Map.fetch(r.blocks, subject) do
      {:ok, b} when touches != [] -> Map.take(b.v, touches)
      _ -> nil
    end
  end
end
