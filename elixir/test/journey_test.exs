defmodule Halyard.JourneyTest do
  use ExUnit.Case, async: true

  test "portable journey" do
    path = System.get_env("HALYARD_JOURNEY", "../spec/client-journey.json")
    j = path |> File.read!() |> JSON.decode!()
    assert length(j["events"]) == 4

    assert :ok =
             Halyard.Journey.replay!(j, fn e ->
               if e.submit do
                 task = Enum.find(e.after.blocks, &(&1.id == e.outcome.focus))
                 assert task.label == e.submit.values["title"]
               end
             end)

    bad = put_in(j, ["events", Access.at(1), "submit", "position"], "wrong")

    assert_raise ArgumentError, ~r/step 2: submit/, fn ->
      Halyard.Journey.replay!(bad, fn _ -> :ok end)
    end
  end

  test "refusal, storage and correction on independent actors" do
    j = File.read!("../spec/client-refusal.json") |> JSON.decode!()
    Halyard.Journey.replay!(j, fn e -> send(self(), {:label, hd(e.after.blocks).label}) end)

    for label <- ["Alpha", "Alpha saved", "Alpha corrected"],
        do: assert_received({:label, ^label})
  end

  if path = System.get_env("HALYARD_APP_JOURNEY") do
    @path path
    test "app transcript" do
      @path |> File.read!() |> JSON.decode!() |> Halyard.Journey.replay!(fn _ -> :ok end)
    end
  end
end
