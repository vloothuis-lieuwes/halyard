defmodule Halyard.ShellLangTest do
  use ExUnit.Case, async: true

  test "the shell writes lang and timeZone, and omits them when empty" do
    s = %Halyard.Shell{
      halyard: "2.1",
      title: "T",
      nav: [],
      lang: "nl",
      time_zone: "Europe/Amsterdam"
    }

    assert %{"lang" => "nl", "timeZone" => "Europe/Amsterdam"} = Halyard.Shell.to_map(s)
    plain = Halyard.Shell.to_map(%Halyard.Shell{halyard: "2.1", title: "T", nav: []})
    refute Map.has_key?(plain, "lang")
    refute Map.has_key?(plain, "timeZone")
  end
end
