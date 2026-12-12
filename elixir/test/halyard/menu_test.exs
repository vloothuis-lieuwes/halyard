defmodule Halyard.MenuTest do
  use ExUnit.Case, async: true

  import Plug.Test
  import ExUnit.CaptureLog

  alias Halyard.{Action, Block, Catalog, Caps, Menu, Page, Region, Resolver, Scope, Server, Shell}

  defp entry_page(n, extra \\ []) do
    blocks = for i <- 1..n, do: %Block{id: "b#{i}", type: "halyard.entry@1", label: "B#{i}"}

    action =
      struct!(
        %Action{
          id: "go",
          kind: "open",
          label: "Open",
          to: "/x/{id}",
          weight: "main",
          scope: %Scope{level: "block"}
        },
        extra
      )

    %Page{
      halyard: "2.1",
      path: "/_menu",
      title: "Menu",
      position: "1",
      blocks: blocks,
      actions: [action]
    }
  end

  defp resolver(p) do
    {:ok, r} = Resolver.new(p)
    r
  end

  defp entry(extra) do
    [e] = Menu.entries(resolver(entry_page(1, extra)))
    e
  end

  describe "open/4" do
    setup do
      [regions: [%Region{id: "peek", type: "x.pane@1"}]]
    end

    test "an entry with a region of the screen opens in it", %{regions: rs} do
      assert Menu.open(rs, %{}, entry(region: "peek"), false) == {:ok, %{"peek" => ["/x/b1"]}}
    end

    test "an entry opens a screen when a task is on top", %{regions: rs} do
      assert Menu.open(rs, %{}, entry(region: "peek"), true) == :screen
    end

    test "an entry with intent task opens a task", %{regions: rs} do
      assert Menu.open(rs, %{}, entry(intent: "task"), false) == :task
      assert Menu.open(rs, %{}, entry(intent: "task", region: "detail"), false) == :task
      assert Menu.open(rs, %{}, entry(intent: "task", region: "peek"), true) == :task
    end

    test "an entry without region resets the screen stack", %{regions: rs} do
      assert Menu.open(rs, %{}, entry([]), false) == :screen
      assert Menu.open(nil, nil, entry(region: "peek"), false) == :screen
    end
  end

  test "problems reports more than 3 main entries" do
    assert Menu.problems(resolver(entry_page(3))) == []
    assert Menu.problems(resolver(entry_page(4))) == ["menu: more than 3 main entries"]
    assert Menu.main_entries(resolver(entry_page(4))) |> Enum.map(& &1.id) == ~w(b1 b2 b3)
  end

  test "problems counts repeated paths" do
    p = entry_page(4, to: "/same")
    assert Menu.problems(resolver(p)) == ["menu: more than 3 main entries"]
    assert length(Menu.main_entries(resolver(p))) == 1
  end

  test "strict check reports a menu that breaks the path rules" do
    cat = Catalog.baseline()
    {:ok, caps} = Caps.parse("")
    bad = "https://evil.example/"

    assert Server.check_shell(cat, caps, %Shell{halyard: "2.1", title: "T", menu: "/_menu"}) == []

    assert Server.check_shell(cat, caps, %Shell{halyard: "2.1", title: "T", menu: bad}) ==
             ["menu: the path breaks the path rules"]

    p = %{entry_page(1) | menu: "//evil"}
    assert "menu: the path breaks the path rules" in Server.check_page(cat, caps, p)
    assert Server.check_page(cat, caps, %{p | menu: "/s/_menu"}) == []
  end

  defmodule Provider do
    @behaviour Halyard.Provider

    @impl true
    def shell(_conn), do: {:ok, %Shell{halyard: "2.1", title: "T", menu: "/_menu"}}

    @impl true
    def page(_conn, "/_menu", _caps), do: {:ok, Halyard.MenuTest.page(4, "/_menu")}
    def page(_conn, path, _caps), do: {:ok, Halyard.MenuTest.page(4, path)}

    @impl true
    def submit(_conn, _s, _caps), do: {:error, :not_found}

    @impl true
    def topics(_conn, _path), do: {:ok, []}
  end

  @doc false
  def page(n, path), do: %{entry_page(n) | path: path}

  test "the strict check of the plug reports a shell menu page with more than 3 main entries" do
    o = Halyard.Plug.init(provider: Provider, validate: true)

    log =
      capture_log(fn ->
        assert conn(:get, "/page?path=/_menu") |> Halyard.Plug.call(o) |> Map.get(:status) == 500
      end)

    assert log =~ "menu: more than 3 main entries"
    assert conn(:get, "/page?path=/other") |> Halyard.Plug.call(o) |> Map.get(:status) == 200

    capture_log(fn ->
      assert conn(:get, "/page?path=/_menu?x=1") |> Halyard.Plug.call(o) |> Map.get(:status) ==
               500
    end)
  end

  test "a block without a label is no entry and is reported (spec 3)" do
    p = entry_page(2)
    p = %{p | blocks: [hd(p.blocks), %Block{id: "b2", type: "halyard.entry@1"}]}
    r = resolver(p)
    assert Enum.map(Menu.entries(r), & &1.label) == ["B1"]
    assert Menu.problems(r) == ["menu: an entry has no label"]
  end

  test "a block's name is its label, never its id" do
    assert Block.name(%Block{id: "secret", type: "halyard.entry@1"}) == nil
    assert Block.name(%Block{id: "secret", type: "halyard.entry@1", label: ""}) == nil
    assert Block.name(%Block{id: "secret", type: "halyard.entry@1", label: "Fix"}) == "Fix"
  end
end
