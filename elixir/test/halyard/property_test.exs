defmodule Halyard.PropertyTest do
  use ExUnit.Case, async: true

  # Pieces random hostile strings are built from: path separators, scheme
  # and authority markers, percent escapes, controls, line separators, bidi
  # controls and invalid UTF-8.
  @atoms [
    "/",
    "//",
    "\\",
    "/\\",
    ":",
    "@",
    "?",
    "#",
    "%",
    "%2F",
    "%5C",
    "%00",
    ".",
    "..",
    "a",
    "0",
    " ",
    "\t",
    "\n",
    "\r",
    <<0>>,
    <<0x1B>>,
    <<0x7F>>,
    "\u0085",
    "\u009b",
    "\u2028",
    "\u2029",
    "\u200e",
    "\u202e",
    "\u2066",
    "\u2069",
    "\ufeff",
    "\u00e9",
    "\u65e5",
    "\u{1F600}",
    <<0xFF>>,
    <<0xC2>>,
    "http:",
    "https://",
    "javascript:",
    "evil.example",
    "<",
    "&"
  ]
  @runs 20_000
  @unsafe ~r/[\x{0}-\x{1f}\x{7f}-\x{9f}\x{2028}\x{2029}\x{200e}\x{200f}\x{202a}-\x{202e}\x{2066}-\x{2069}]/u

  defp hostile(n) do
    for _ <- 1..:rand.uniform(n + 1)//1, into: "", do: Enum.random(@atoms)
  end

  setup do
    :rand.seed(:exsss, {1, 2, 3})
    :ok
  end

  test "a valid path stays on the origin when resolved" do
    base = URI.parse("https://h.example/app/")

    # Paths arrive in JSON, so they are valid UTF-8; URI.new raises otherwise.
    for _ <- 1..@runs, p = hostile(8), String.valid?(p), Halyard.Nav.valid_path?(p) do
      case URI.new(p) do
        {:ok, ref} ->
          u = URI.merge(base, ref)

          assert {u.scheme, u.host} == {"https", "h.example"},
                 "valid_path?(#{inspect(p)}) resolves to #{URI.to_string(u)}"

        {:error, _} ->
          :ok
      end
    end
  end

  test "a cleaned notice is safe, short and stable" do
    for _ <- 1..@runs do
      s = hostile(120)
      out = Halyard.Notice.clean(s)
      assert String.valid?(out), inspect(s)
      refute Regex.match?(@unsafe, out), "clean(#{inspect(s)}) = #{inspect(out)}"
      assert length(String.to_charlist(out)) <= Halyard.Notice.max(), inspect(s)
      assert Halyard.Notice.clean(out) == out, inspect(s)
    end
  end
end
