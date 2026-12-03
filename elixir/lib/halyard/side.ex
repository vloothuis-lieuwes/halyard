defmodule Halyard.Side do
  @moduledoc """
  The side page (spec 10.2): a page the client shows beside the current
  screen, with its own stream. It is not a stack entry.
  """

  alias Halyard.{Nav, Page, Shell}

  @doc "The caps name of a client that shows side pages."
  @spec cap() :: String.t()
  def cap, do: "side@1"

  @doc """
  Returns the side path of a screen whose page is `page`: the page's `side`,
  else the shell's. Returns nil when there is none or when the path breaks
  the path rules of spec 10.1.
  """
  @spec path(Page.t() | nil, Shell.t() | nil) :: String.t() | nil
  def path(page, shell) do
    side =
      case {page, shell} do
        {%Page{side: s}, _} when s != "" -> s
        {_, %Shell{side: s}} -> s
        _ -> ""
      end

    if side != "" and Nav.valid_path?(side), do: side, else: nil
  end

  @doc """
  Returns the stack after a navigation from the side page: a valid `to`
  replaces the whole stack with one drill entry; `intent`, `dismiss` and
  `until` have no effect.
  """
  @spec navigate([map()], map()) :: [map()]
  def navigate(stack, nav) do
    to = nav["to"] || ""
    if to != "" and Nav.valid_path?(to), do: [%{"path" => to}], else: stack
  end
end
