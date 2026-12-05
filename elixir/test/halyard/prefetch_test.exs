defmodule Halyard.PrefetchTest do
  use ExUnit.Case, async: true

  import Plug.Test

  test "prefetch/1 gives the level of a marked page request only" do
    marked = fn url -> Halyard.Plug.prefetch(%{conn(:get, url) | path_info: path(url)}) end
    assert marked.("/page?path=%2Fa&prefetch=intent") == "intent"
    assert marked.("/page?path=%2Fa&prefetch=visible") == "visible"
    refute marked.("/page?path=%2Fa&prefetch=1")
    refute marked.("/page?path=%2Fa%3Fprefetch%3Dintent")
    refute marked.("/stream?path=%2Fa&prefetch=intent")
  end

  defp path(url), do: url |> URI.parse() |> Map.fetch!(:path) |> String.split("/", trim: true)
end
