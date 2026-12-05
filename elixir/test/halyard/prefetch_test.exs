defmodule Halyard.PrefetchTest do
  use ExUnit.Case, async: true

  import Plug.Test

  test "prefetch?/1 is true only for a marked page request" do
    marked = fn url -> Halyard.Plug.prefetch?(%{conn(:get, url) | path_info: path(url)}) end
    assert marked.("/page?path=%2Fa&prefetch=1")
    refute marked.("/page?path=%2Fa%3Fprefetch%3D1")
    refute marked.("/stream?path=%2Fa&prefetch=1")
  end

  defp path(url), do: url |> URI.parse() |> Map.fetch!(:path) |> String.split("/", trim: true)
end
