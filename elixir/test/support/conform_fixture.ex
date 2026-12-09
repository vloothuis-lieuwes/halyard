defmodule Halyard.ConformFixture do
  @moduledoc """
  The conformance fixture provider (README, "Conformance"). Serve it with
  `test/conform/server.exs` and run `halyard conform -fixture` against it.
  `go/cmd/halyard/conform_test.go` serves the same pages.

  It is test code: the echo and grow pages take any path, so serve it on
  loopback only.
  """

  @behaviour Halyard.Provider

  alias Halyard.{Action, Block, Class, Markup, Outcome, Page, Scope, Shell}

  @live "/conform/live"
  @static "/conform/static"
  @echo "/conform/echo"
  @menu "/conform/menu"
  @counter "/conform/counter"
  @grow "/conform/grow"

  # The number of blocks of a grow page before its first build.
  @grow_base 5000

  @weird_file Path.expand("../../../spec/conform/weird.json", __DIR__)
  @external_resource @weird_file
  @weird @weird_file
         |> File.read!()
         |> JSON.decode!()
         |> Map.fetch!("labels")
         |> Enum.map(&{&1["id"], &1["label"]})

  @broken """
  halyard-conform internal failure
  ** (RuntimeError) halyard-conform internal failure
      (halyard 0.1.0) lib/app/page.ex:42: App.Page.build/2
      (halyard 0.1.0) lib/halyard/plug.ex:120: Halyard.Plug.page/3
  goroutine 1 [running]:
  main.page()
  \t/srv/app/page.go:42\
  """

  @doc """
  Starts the fixture state: the build counters of the race and gone pages,
  and the counter and grow pages by path. Every change is one call to the
  agent, so parallel requests are safe.
  """
  def start do
    {:ok, _} =
      Agent.start_link(fn -> %{race: 0, gone: 0, counts: %{}, grows: %{}} end, name: __MODULE__)

    :ok
  end

  defp next(key) do
    Agent.get_and_update(__MODULE__, fn s ->
      n = s[key] + 1
      {n, Map.put(s, key, n)}
    end)
  end

  defp fixture_page(path, position, text) do
    %Page{
      halyard: Halyard.version(),
      path: path,
      title: "Fixture",
      position: position,
      blocks: [
        %Block{id: "b", type: "halyard.entry@1", label: "Fixture", props: %{"text" => text}}
      ]
    }
  end

  defp counter_page(path, n) do
    c = Integer.to_string(n)

    %Page{
      halyard: Halyard.version(),
      path: path,
      title: "Counter",
      position: c,
      blocks: [
        %Block{
          id: "n",
          type: "halyard.entry@1",
          label: "Counter",
          class: "counter",
          props: %{"fields" => [%{"field" => "count", "label" => "Count", "value" => c}]},
          v: %{"count" => c}
        },
        %Block{id: "locked", type: "halyard.entry@1", label: "Locked", v: %{"count" => c}}
      ],
      actions: [
        %Action{
          id: "bump",
          label: "Bump",
          scope: %Scope{level: "block"},
          kind: "submit",
          touches: ["count"]
        }
      ],
      classes: %{"counter" => %Class{actions: ["bump"]}}
    }
  end

  defp big_page do
    %Page{
      halyard: Halyard.version(),
      path: "/conform/big",
      title: "Big",
      position: "1",
      blocks:
        for i <- 0..9999 do
          %Block{
            id: "b#{i}",
            type: "halyard.entry@1",
            label: "Item #{i}",
            props: %{"text" => "Text #{i}"}
          }
        end,
      markup:
        for j <- 0..99 do
          %Markup{
            id: "s#{j}",
            kind: "halyard.section@1",
            label: "Section #{j}",
            start: "b#{j * 100}",
            end: "b#{j * 100 + 99}"
          }
        end
    }
  end

  defp weird_page do
    %Page{
      halyard: Halyard.version(),
      path: "/conform/weird",
      title: "Weird",
      position: "1",
      blocks:
        for {id, label} <- @weird do
          %Block{id: id, type: "halyard.entry@1", label: label, props: %{"text" => label}}
        end
    }
  end

  defp grow_page(path, n) do
    last = @grow_base + n - 1

    %Page{
      halyard: Halyard.version(),
      path: path,
      title: "Grow",
      position: Integer.to_string(n),
      blocks:
        for(i <- 0..last, do: %Block{id: "g#{i}", type: "halyard.entry@1", label: "Item #{i}"}),
      markup: [
        %Markup{id: "all", kind: "halyard.section@1", label: "All", start: "g0", end: "g#{last}"}
      ]
    }
  end

  defp nav_page do
    page = %Scope{level: "page"}

    %{
      fixture_page("/conform/nav", "1", "")
      | actions: [
          %Action{id: "finish", kind: "submit", label: "Finish", scope: page},
          %Action{id: "close", kind: "dismiss", label: "Close", scope: page},
          %Action{id: "back", kind: "dismiss", label: "Back", scope: page, until: @live}
        ]
    }
  end

  # The menu page (spec 10.6): one entry per fixture page.
  defp menu_page do
    entry = fn id, label, to ->
      {%Block{id: id, type: "halyard.entry@1", label: label},
       %Action{
         id: "go-" <> id,
         kind: "open",
         label: "Open",
         to: to,
         scope: %Scope{level: "block", target: id}
       }}
    end

    {blocks, actions} =
      Enum.unzip([entry.("live", "Live", @live), entry.("static", "Static", @static)])

    %{fixture_page(@menu, "1", "") | title: "Menu", blocks: blocks, actions: actions}
  end

  # Reports whether path is prefix or a path below it.
  defp under?(path, prefix), do: path == prefix or String.starts_with?(path, prefix <> "/")

  @impl true
  def shell(_conn) do
    {:ok,
     %Shell{
       halyard: Halyard.version(),
       title: "Fixture",
       home: @live,
       search: @echo <> "/search",
       menu: @menu
     }}
  end

  @impl true
  def page(_conn, path, _caps) do
    case path do
      p when p in [@live, @static] ->
        {:ok, fixture_page(p, "1", "")}

      "/conform/forbidden" ->
        {:error, :forbidden}

      "/conform/reload" ->
        {:error, :reload}

      "/conform/race" ->
        n = next(:race)
        {:ok, fixture_page(path, "#{n}", "build #{n}")}

      "/conform/gone" ->
        case next(:gone) do
          n when rem(n, 2) == 1 -> {:ok, fixture_page(path, "#{n}", "")}
          _ -> {:error, :not_found}
        end

      "/conform/nav" ->
        {:ok, nav_page()}

      @menu ->
        {:ok, menu_page()}

      "/conform/big" ->
        {:ok, big_page()}

      "/conform/weird" ->
        {:ok, weird_page()}

      "/conform/broken" ->
        {:error, @broken}

      _ ->
        cond do
          under?(path, @counter) ->
            n = Agent.get(__MODULE__, &Map.get(&1.counts, path, 0))
            {:ok, counter_page(path, n)}

          under?(path, @grow) ->
            n =
              Agent.get_and_update(__MODULE__, fn s ->
                n = Map.get(s.grows, path, 0) + 1
                {n, put_in(s.grows[path], n)}
              end)

            {:ok, grow_page(path, n)}

          under?(path, @echo) ->
            {:ok, fixture_page(path, "1", "")}

          true ->
            {:error, :not_found}
        end
    end
  end

  @impl true
  def topics(_conn, path) do
    if path == @static or under?(path, @echo), do: {:error, :static}, else: {:ok, []}
  end

  @impl true
  def submit(conn, s, caps) do
    if under?(s.path, @counter) do
      {:ok, bump(s)}
    else
      with {:ok, p} <- page(conn, s.path, caps) do
        case Halyard.Server.check(p, s) do
          {:error, problem} ->
            {:ok, %Outcome{outcome: "refused", refused: [problem]}}

          {:ok, _} when s.path == "/conform/nav" ->
            {:ok, %Outcome{outcome: "stored", to: @live, intent: "task", dismiss: true}}

          {:ok, _} ->
            {:ok, %Outcome{outcome: "stored"}}
        end
      end
    end
  end

  # Compares the preconditions and adds one in the same agent call (spec 7.1).
  defp bump(s) do
    Agent.get_and_update(__MODULE__, fn st ->
      n = Map.get(st.counts, s.path, 0)
      p = counter_page(s.path, n)

      with {:ok, a} <- Halyard.Server.check(p, s),
           :ok <- Halyard.Server.require_preconditions(p, a, s),
           :ok <- Halyard.Server.check_preconditions(p, s) do
        {%Outcome{outcome: "stored"}, put_in(st.counts[s.path], n + 1)}
      else
        {:error, %Halyard.Problem{} = problem} ->
          {%Outcome{outcome: "refused", refused: [problem]}, st}

        {:error, problems} ->
          {%Outcome{outcome: "refused", refused: problems}, st}
      end
    end)
  end
end
