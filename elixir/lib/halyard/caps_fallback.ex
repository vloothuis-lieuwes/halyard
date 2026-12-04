defmodule Halyard.CapsFallback do
  @moduledoc """
  What a server leaves out for the caps of a request: navigation without
  `nav@1` (spec 10.1), `side` without `side@1` (10.2), `many` without `many@1`
  (6.8, the action stays a single-block action) and actions with a file input without `upload@1` (6.5.2).
  """

  alias Halyard.{Bulk, Caps, Frame, Nav, Page, Shell, Side, Upload}

  @doc "Returns the page as a server sends it for the caps."
  @spec page(Page.t(), Caps.t()) :: Page.t()
  def page(%Page{} = p, %Caps{} = caps) do
    p = if Caps.has?(caps, Nav.cap()), do: p, else: Nav.fallback_page(p)
    p = if Caps.has?(caps, Side.cap()), do: p, else: %{p | side: ""}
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
  def shell(%Shell{} = s, %Caps{} = caps),
    do: if(Caps.has?(caps, Side.cap()), do: s, else: %{s | side: ""})

  @doc "Applies `page/2` to a page frame."
  @spec frame(Frame.t() | nil, Caps.t()) :: Frame.t() | nil
  def frame(%Frame{page: %Page{} = p} = f, caps), do: %{f | page: page(p, caps)}
  def frame(f, _caps), do: f
end
