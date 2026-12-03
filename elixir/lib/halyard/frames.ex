defmodule Halyard.Frames do
  @moduledoc "Applying frames and the diff rule (spec 9)."

  alias Halyard.{Frame, Markup, Page, Patch}

  @doc """
  Returns the page after frame `f`. Returns `:gone` for a gone frame and
  `:reload` for a reload frame or a patch the page cannot take.
  """
  @spec apply_frame(Page.t(), Frame.t()) :: {:ok, Page.t()} | :reload | :gone
  def apply_frame(%Page{}, %Frame{gone: %Halyard.Problem{}}), do: :gone
  def apply_frame(%Page{}, %Frame{page: %Page{} = p}), do: {:ok, p}

  def apply_frame(%Page{} = p, %Frame{reload: false, edit: edit} = f) when edit != nil,
    do: Halyard.Edits.apply_edit(p, edit, f.base, f.position)

  def apply_frame(%Page{} = p, %Frame{reload: false, patch: %Patch{} = patch, base: base} = f)
      when base == p.position do
    with {:ok, out} <- replace(p, patch.blocks, patch.markup, patch.classes),
         do: {:ok, %{out | position: f.position}}
  end

  def apply_frame(%Page{}, %Frame{}), do: :reload

  @doc false
  # Applies in-place replacements as a patch does (spec 9).
  @spec replace(Page.t(), [Halyard.Block.t()], [Markup.t()], map()) :: {:ok, Page.t()} | :reload
  def replace(%Page{} = p, blocks, markup, classes) do
    with {:ok, bs} <- replace(p.blocks, blocks, fn _old, _new -> true end),
         {:ok, ms} <- replace(p.markup, markup, &same_structure?/2) do
      {:ok, %{p | blocks: bs, markup: ms, classes: Map.merge(p.classes, classes)}}
    end
  end

  defp replace(items, news, ok?) do
    Enum.reduce_while(news, {:ok, items}, fn n, {:ok, items} ->
      case Enum.find_index(items, &(&1.id == n.id)) do
        nil ->
          {:halt, :reload}

        i ->
          if ok?.(Enum.at(items, i), n),
            do: {:cont, {:ok, List.replace_at(items, i, n)}},
            else: {:halt, :reload}
      end
    end)
  end

  defp same_structure?(%Markup{} = a, %Markup{} = b) do
    a.id == b.id and a.parent == b.parent and a.start == b.start and a.end == b.end and
      a.at == b.at
  end

  @doc """
  Returns the frame that turns `old` into `new` by the diff rule: a patch
  when the structure is unchanged, else the whole page.
  """
  @spec diff(Page.t(), Page.t()) :: Frame.t()
  def diff(%Page{} = old, %Page{} = new) do
    if same_page_structure?(old, new) and only_patchable?(old, new) do
      classes =
        for {k, c} <- new.classes,
            not Map.has_key?(old.classes, k) or not json_equal?(old.classes[k], c),
            into: %{},
            do: {k, c}

      patch = %Patch{
        blocks: changed(old.blocks, new.blocks),
        markup: changed(old.markup, new.markup),
        classes: classes
      }

      %Frame{position: new.position, base: old.position, patch: patch}
    else
      %Frame{position: new.position, page: new}
    end
  end

  @doc """
  Returns the frame that turns `old` into `new` for a client whose caps hold
  `edit@1` (spec 9.1): a patch when the structure is unchanged, an edit when
  one is verified to give `new`, else the whole page.
  """
  @spec diff_edit(Page.t(), Page.t()) :: Frame.t()
  def diff_edit(%Page{} = old, %Page{} = new) do
    f = diff(old, new)

    with %Frame{page: %Page{}} <- f,
         true <- only_patchable?(old, new),
         %Halyard.Edit{} = e <- Halyard.Edits.find_edit(old, new),
         true <- length(e.ops) <= Halyard.Edits.max_ops(old) do
      %Frame{position: new.position, base: old.position, edit: e}
    else
      _ -> f
    end
  end

  defp changed(olds, news) do
    olds
    |> Enum.zip(news)
    |> Enum.reject(fn {o, n} -> json_equal?(o, n) end)
    |> Enum.map(&elem(&1, 1))
  end

  defp same_page_structure?(a, b) do
    length(a.blocks) == length(b.blocks) and length(a.markup) == length(b.markup) and
      Enum.map(a.blocks, & &1.id) == Enum.map(b.blocks, & &1.id) and
      a.markup |> Enum.zip(b.markup) |> Enum.all?(fn {x, y} -> same_structure?(x, y) end)
  end

  defp only_patchable?(a, b) do
    strip = &%{&1 | blocks: [], markup: [], classes: %{}, position: ""}

    json_equal?(strip.(a), strip.(b)) and
      Enum.all?(Map.keys(a.classes), &Map.has_key?(b.classes, &1))
  end

  # Values are equal when they encode to the same JSON. Numbers compare by
  # value, so 1 and 1.0 are equal, as in Go.
  @doc false
  def json_equal?(a, b), do: json(a) == json(b)

  defp json(%mod{} = v), do: v |> mod.to_map() |> json()
  defp json(m) when is_map(m), do: Map.new(m, fn {k, v} -> {k, json(v)} end)
  defp json(l) when is_list(l), do: Enum.map(l, &json/1)
  defp json(x), do: x
end
