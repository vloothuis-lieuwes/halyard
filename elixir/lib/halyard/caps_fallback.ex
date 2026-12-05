defmodule Halyard.CapsFallback do
  @moduledoc """
  What a server leaves out for the caps of a request: navigation without
  `nav@1` (spec 10.1), region entries whose type is not in the caps (10.2.2),
  `many` without `many@1` (6.8, the action stays a single-block action) and
  the form actions of a form holding a file input without `upload@1`
  (6.5.2).
  """

  alias Halyard.{Bulk, Caps, Form, Frame, Nav, Page, Resolver, Shell, Upload}

  @doc "Returns the page as a server sends it for the caps."
  @spec page(Page.t(), Caps.t()) :: Page.t()
  def page(%Page{} = p, %Caps{} = caps) do
    p = if Caps.has?(caps, Nav.cap()), do: p, else: Nav.fallback_page(p)
    # A page list that becomes empty stays empty: the page still declares
    # no regions.
    p = %{p | regions: regions(p.regions, caps)}
    many = Caps.has?(caps, Bulk.cap())
    upload = Caps.has?(caps, Upload.cap())

    file_forms = if upload, do: MapSet.new(), else: file_forms(p)

    actions =
      for a <- p.actions,
          not file_form_action?(a, p, file_forms),
          do: if(many, do: a, else: %{a | many: false})

    %{p | actions: actions}
  end

  # The ids of forms that hold a file input. A page that does not resolve
  # is sent as is.
  defp file_forms(p) do
    case Resolver.new(p) do
      {:ok, r} ->
        for m <- p.markup,
            Resolver.form?(m),
            Enum.any?(Resolver.form_inputs(r, m.id), &file_input?/1),
            into: MapSet.new(),
            do: m.id

      {:error, _} ->
        MapSet.new()
    end
  end

  defp file_input?(b), do: match?({:ok, %{input: "file"}}, Form.decode(b))

  defp file_form_action?(a, p, ids) do
    MapSet.size(ids) > 0 and
      Enum.any?(p.markup, &(&1.id in ids and Resolver.form_action?(a, &1) and targets?(a, &1)))
  end

  defp targets?(%{scope: %{target: id}}, m) when is_binary(id), do: id == m.id
  # A selector may match the form: leave the action out to be safe.
  defp targets?(_a, _m), do: true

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
