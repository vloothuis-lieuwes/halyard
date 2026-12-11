defmodule Halyard.Decor do
  @moduledoc "Decorations (spec 20): which ones a client draws, and trimming a page to the caps."

  alias Halyard.{Caps, Catalog, Decoration, Page}

  @doc """
  Returns the decorations a client draws on an item of `kind` (`:block`,
  `:markup` or `:page`, with `typ` "") and type `typ`, outermost first, as `%{"name" =>
  name, "props" => decoded props}`. It drops a decoration outside the caps,
  one that is not a decoration of the catalog or does not apply to the
  item, and one whose props fail to decode.
  """
  @spec decor_for(Catalog.t(), Caps.t(), :block | :markup | :page, String.t(), [Decoration.t()]) ::
          [
            map()
          ]
  def decor_for(%Catalog{} = cat, %Caps{} = caps, kind, typ, decor) do
    for d <- decor,
        Caps.has?(caps, d.name),
        Catalog.decoration_applies?(cat, d.name, kind, typ),
        {:ok, %{ok: true, value: v}} <- [Catalog.decode(cat, :decoration, d.name, d.props)],
        do: %{"name" => d.name, "props" => v}
  end

  @doc """
  Removes from the page, its blocks and its markup every decoration that is
  outside the caps, is not a decoration of the catalog, or does not apply
  to its item. A server calls it after it has chosen the types of a page.
  """
  @spec trim(Page.t(), Catalog.t(), Caps.t()) :: Page.t()
  def trim(%Page{} = p, %Catalog{} = cat, %Caps{} = caps) do
    keep = fn kind, typ, ds ->
      Enum.filter(
        ds,
        &(Caps.has?(caps, &1.name) and Catalog.decoration_applies?(cat, &1.name, kind, typ))
      )
    end

    %{
      p
      | decor: keep.(:page, "", p.decor),
        blocks: Enum.map(p.blocks, &%{&1 | decor: keep.(:block, &1.type, &1.decor)}),
        markup: Enum.map(p.markup, &%{&1 | decor: keep.(:markup, &1.kind, &1.decor)})
    }
  end
end
