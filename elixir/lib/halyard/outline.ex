defmodule Halyard.Outline do
  @moduledoc "The canonical outline of a page over the baseline (spec 13)."

  alias Halyard.{Block, Form, Link, Markup, Page, Query, Resolver, Tree, TypeName}
  alias Halyard.Baseline.EntryV1
  alias Halyard.Tree.Node

  @doc "Renders the page's outline."
  @spec render(Page.t()) :: {:ok, String.t()} | {:error, Halyard.InvalidPage.t()}
  def render(%Page{} = p) do
    with {:ok, root} <- Tree.build(p) do
      warnings = for w <- p.warnings, do: ["warning ", w.code, ": ", w.detail, "\n"]
      {facts, _} = Halyard.Facts.facts(p)
      facts = for f <- facts, do: ["fact ", f.label, ": ", f.value, "\n"]
      {:ok, IO.iodata_to_binary([nodes(root, 0), links(p), facts, warnings])}
    end
  end

  defp nodes(%Node{children: cs}, depth) do
    ind = String.duplicate("  ", depth)

    Enum.map(cs, fn
      %Node{markup: nil, block: b} ->
        block(b, ind)

      %Node{markup: m} = c ->
        if Markup.layout?(m), do: nodes(c, depth), else: section(m, c, ind, depth)
    end)
  end

  defp section(m, c, ind, depth) do
    head =
      if TypeName.same?(m.kind, Halyard.Baseline.SectionV1.type_name()) or Resolver.form?(m),
        do: [ind, "# ", outline_label(m), "\n"],
        else: [ind, "# ! ", m.kind, ": ", outline_label(m), "\n"]

    [head, nodes(c, depth + 1)]
  end

  defp block(%Block{} = b, ind) do
    case Form.input?(b) && Form.decode(b) do
      {:ok, i} -> input(b, i, ind)
      false -> entry(b, ind)
      :error -> unsupported(b, ind)
    end
  end

  # Typed text never shows: the line prints the value the server sent.
  defp input(b, i, ind) do
    case Query.values(i.input, Form.initial(i)) do
      {:ok, [_ | _] = vs} -> [ind, "- ", outline_label(b), ": ", Enum.join(vs, ", "), "\n"]
      _ -> [ind, "- ", outline_label(b), "\n"]
    end
  end

  defp unsupported(b, ind), do: [ind, "- ! ", b.type, ": ", outline_label(b), "\n"]

  defp entry(%Block{} = b, ind) do
    with true <- TypeName.same?(b.type, Halyard.Baseline.EntryV1.type_name()),
         {:ok, e, _} <- EntryV1.decode(b.props) do
      fields = for f <- e.fields, f.value != "", do: [ind, "  ", f.label, ": ", f.value, "\n"]
      text = if e.text != "", do: [ind, "  > ", e.text, "\n"], else: []
      [ind, "- ", outline_label(b), "\n", fields, text]
    else
      _ -> unsupported(b, ind)
    end
  end

  defp links(p) do
    names = Map.new(p.blocks, &{&1.id, outline_label(&1)})

    for l <- p.links, Map.has_key?(names, l.from), Map.has_key?(names, l.to) do
      head =
        if TypeName.same?(l.kind, Halyard.Baseline.RelatedV1.type_name()),
          do: ["link ", Link.name(l)],
          else: ["link ! ", l.kind]

      [head, ": ", names[l.from], " -> ", names[l.to], "\n"]
    end
  end

  # The label of an item in the outline text: its label, or its id when the
  # label is empty. Only the outline does this; it is for tests, agents and
  # developer tools, never shown to the user (spec 3, 13).
  defp outline_label(%{label: label, id: id}) when label in [nil, ""], do: id
  defp outline_label(%{label: label}), do: label
end
