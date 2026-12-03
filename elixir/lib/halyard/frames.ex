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

  def apply_frame(%Page{} = p, %Frame{reload: false, patch: %Patch{} = patch, base: base} = f)
      when base == p.position do
    with {:ok, blocks} <- replace(p.blocks, patch.blocks, fn _old, _new -> true end),
         {:ok, markup} <- replace(p.markup, patch.markup, &same_structure?/2) do
      {:ok,
       %{
         p
         | blocks: blocks,
           markup: markup,
           classes: Map.merge(p.classes, patch.classes),
           position: f.position
       }}
    end
  end

  def apply_frame(%Page{}, %Frame{}), do: :reload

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
  defp json_equal?(a, b), do: json(a) == json(b)

  defp json(%mod{} = v), do: v |> mod.to_map() |> json()
  defp json(m) when is_map(m), do: Map.new(m, fn {k, v} -> {k, json(v)} end)
  defp json(l) when is_list(l), do: Enum.map(l, &json/1)
  defp json(x), do: x
end
