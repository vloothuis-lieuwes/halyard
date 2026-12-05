defmodule Halyard.CapsFallback do
  @moduledoc """
  What a server leaves out for the caps of a request: navigation without
  `nav@1` (spec 10.1), region entries whose type is not in the caps (10.2.2),
  `many` without `many@1` (6.8, the action stays a single-block action) and
  actions with a file input without `upload@1` (6.5.2).
  """

  alias Halyard.{Bulk, Caps, Frame, Nav, Page, Shell, Upload}

  @doc "Returns the page as a server sends it for the caps."
  @spec page(Page.t(), Caps.t()) :: Page.t()
  def page(%Page{} = p, %Caps{} = caps) do
    p = if Caps.has?(caps, Nav.cap()), do: p, else: Nav.fallback_page(p)
    # A page list that becomes empty stays empty: the page still declares
    # no regions.
    p = %{p | regions: regions(p.regions, caps)}
    many = Caps.has?(caps, Bulk.cap())
    upload = Caps.has?(caps, Upload.cap())

    actions =
      for a <- p.actions,
          upload or not Enum.any?(a.form, &(&1.type == "file")),
          do: if(many, do: a, else: %{a | many: false})

    %{p | actions: actions}
  end

  @doc "Returns the shell as a server sends it for the caps."
  @spec shell(Shell.t(), Caps.t()) :: Shell.t()
  def shell(%Shell{} = s, %Caps{} = caps), do: %{s | regions: regions(s.regions, caps)}

  defp regions(nil, _caps), do: nil
  defp regions(rs, caps), do: Enum.filter(rs, &Caps.has?(caps, &1.type))

  @doc "Applies `page/2` to a page frame."
  @spec frame(Frame.t() | nil, Caps.t()) :: Frame.t() | nil
  def frame(%Frame{page: %Page{} = p} = f, caps), do: %{f | page: page(p, caps)}
  def frame(f, _caps), do: f
end
