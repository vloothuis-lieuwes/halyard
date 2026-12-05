defmodule Halyard.Outline do
  @moduledoc "The canonical outline of a page over the baseline (spec 13)."

  alias Halyard.{Block, Link, Markup, Page, Tree, TypeName}
  alias Halyard.Baseline.EntryV1
  alias Halyard.Tree.Node

  @doc "Renders the page's outline."
  @spec render(Page.t()) :: {:ok, String.t()} | {:error, Halyard.InvalidPage.t()}
  def render(%Page{} = p) do
    with {:ok, root} <- Tree.build(p) do
      warnings = for w <- p.warnings, do: ["warning ", w.code, ": ", w.detail, "\n"]
      {:ok, IO.iodata_to_binary([nodes(root, 0), links(p), warnings])}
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
      if TypeName.same?(m.kind, Halyard.Baseline.SectionV1.type_name()),
        do: [ind, "# ", Markup.name(m), "\n"],
        else: [ind, "# ! ", m.kind, ": ", Markup.name(m), "\n"]

    [head, nodes(c, depth + 1)]
  end

  defp block(%Block{} = b, ind) do
    with true <- TypeName.same?(b.type, Halyard.Baseline.EntryV1.type_name()),
         {:ok, e, _} <- EntryV1.decode(b.props) do
      fields = for f <- e.fields, f.value != "", do: [ind, "  ", f.label, ": ", f.value, "\n"]
      text = if e.text != "", do: [ind, "  > ", e.text, "\n"], else: []
      [ind, "- ", Block.name(b), "\n", fields, text]
    else
      _ -> [ind, "- ! ", b.type, ": ", Block.name(b), "\n"]
    end
  end

  defp links(p) do
    names = Map.new(p.blocks, &{&1.id, Block.name(&1)})

    for l <- p.links, Map.has_key?(names, l.from), Map.has_key?(names, l.to) do
      head =
        if TypeName.same?(l.kind, Halyard.Baseline.RelatedV1.type_name()),
          do: ["link ", Link.name(l)],
          else: ["link ! ", l.kind]

      [head, ": ", names[l.from], " -> ", names[l.to], "\n"]
    end
  end
end
