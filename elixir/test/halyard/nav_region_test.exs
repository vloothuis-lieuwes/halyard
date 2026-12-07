defmodule Halyard.NavRegionTest do
  use ExUnit.Case, async: true

  alias Halyard.{NavItem, Region, Regions, Shell}

  test "nav_problems reports a bad or unknown region id" do
    shell = %Shell{
      halyard: "2.1",
      title: "S",
      regions: [%Region{id: "peek", type: "x.pane@1"}],
      nav: [
        %NavItem{label: "A", path: "/a"},
        %NavItem{label: "B", path: "/b", region: "peek"},
        %NavItem{label: "C", path: "/c", region: "Peek!"},
        %NavItem{label: "D", path: "/d", region: "detail"}
      ]
    }

    assert Regions.nav_problems(shell) == [
             "nav: a region id breaks the grammar",
             "nav: a region names no region of the shell"
           ]
  end
end
