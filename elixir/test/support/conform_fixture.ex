defmodule Halyard.ConformFixture do
  @moduledoc """
  The conformance fixture provider (README, "Conformance"). Serve it with
  `test/conform/server.exs` and run `halyard conform -fixture` against it.
  """

  @behaviour Halyard.Provider

  alias Halyard.{Block, NavItem, Outcome, Page, Shell}

  @counters {__MODULE__, :counters}

  @doc "Creates the build counters of the race and gone pages."
  def start, do: :persistent_term.put(@counters, :counters.new(2, [:atomics]))

  defp count(i) do
    c = :persistent_term.get(@counters)
    :counters.add(c, i, 1)
    :counters.get(c, i)
  end

  defp fixture_page(path, position, text) do
    %Page{
      halyard: "2.0",
      path: path,
      title: "Fixture",
      position: position,
      blocks: [%Block{id: "b", type: "entry@1", label: "Fixture", props: %{"text" => text}}]
    }
  end

  @impl true
  def shell(_conn) do
    {:ok,
     %Shell{
       halyard: "2.0",
       title: "Fixture",
       home: "/conform/live",
       nav: [
         %NavItem{label: "Live", path: "/conform/live"},
         %NavItem{label: "Static", path: "/conform/static"}
       ]
     }}
  end

  @impl true
  def page(_conn, path, _caps) do
    case path do
      p when p in ["/conform/live", "/conform/static"] ->
        {:ok, fixture_page(p, "1", "")}

      "/conform/forbidden" ->
        {:error, :forbidden}

      "/conform/reload" ->
        {:error, :reload}

      "/conform/race" ->
        n = count(1)
        {:ok, fixture_page(path, "#{n}", "build #{n}")}

      "/conform/gone" ->
        case count(2) do
          n when rem(n, 2) == 1 -> {:ok, fixture_page(path, "#{n}", "")}
          _ -> {:error, :not_found}
        end

      _ ->
        {:error, :not_found}
    end
  end

  @impl true
  def topics(_conn, "/conform/static"), do: {:error, :static}
  def topics(_conn, _path), do: {:ok, []}

  @impl true
  def submit(conn, s, caps) do
    with {:ok, p} <- page(conn, s.path, caps) do
      case Halyard.Server.check(p, s) do
        {:ok, _} -> {:ok, %Outcome{outcome: "stored"}}
        {:error, problem} -> {:ok, %Outcome{outcome: "refused", refused: [problem]}}
      end
    end
  end
end
