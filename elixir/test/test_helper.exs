# The :distributed tests need Erlang distribution. Start it when we can,
# and say so when we cannot.
_ = System.cmd("epmd", ["-daemon"], stderr_to_stdout: true)

exclude =
  case Node.start(:"halyard_test_#{System.unique_integer([:positive])}@127.0.0.1", :longnames) do
    {:ok, _} ->
      []

    {:error, reason} ->
      IO.puts("Skipping :distributed tests: no Erlang distribution (#{inspect(reason)})")
      [:distributed]
  end

ExUnit.start(exclude: exclude)
