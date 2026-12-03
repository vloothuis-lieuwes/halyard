defmodule Halyard.Fallback do
  @moduledoc """
  What a server leaves out for the caps of a request: navigation without
  `nav@1` (spec 10.1), `side` without `side@1` (10.2), bulk actions without
  `many@1` (6.8) and actions with a file input without `upload@1` (6.5.2).
  """

  alias Halyard.{Action, Bulk, Caps, Frame, Nav, Page, Shell, Side, Upload}

  @doc "Returns the page as a server sends it for the caps."
  @spec page(Page.t(), Caps.t()) :: Page.t()
  def page(%Page{} = p, %Caps{} = caps) do
    p = if Caps.has?(caps, Nav.cap()), do: p, else: Nav.fallback_page(p)
    p = if Caps.has?(caps, Side.cap()), do: p, else: %{p | side: ""}
    many = Caps.has?(caps, Bulk.cap())
    upload = Caps.has?(caps, Upload.cap())
    %{p | actions: Enum.reject(p.actions, &drop?(&1, many, upload))}
  end

  defp drop?(%Action{} = a, many, upload),
    do: (not many and a.many) or (not upload and Enum.any?(a.form, &(&1.type == "file")))

  @doc "Returns the shell as a server sends it for the caps."
  @spec shell(Shell.t(), Caps.t()) :: Shell.t()
  def shell(%Shell{} = s, %Caps{} = caps),
    do: if(Caps.has?(caps, Side.cap()), do: s, else: %{s | side: ""})

  @doc "Applies `page/2` to a page frame."
  @spec frame(Frame.t() | nil, Caps.t()) :: Frame.t() | nil
  def frame(%Frame{page: %Page{} = p} = f, caps), do: %{f | page: page(p, caps)}
  def frame(f, _caps), do: f
end
