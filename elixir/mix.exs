defmodule Halyard.MixProject do
  use Mix.Project

  @source_url "https://github.com/vloothuis-lieuwes/halyard"

  def project do
    [
      app: :halyard,
      version: "0.2.0",
      elixir: "~> 1.18",
      start_permanent: Mix.env() == :prod,
      elixirc_paths: elixirc_paths(Mix.env()),
      deps: deps(),
      description: "The Elixir runtime for Halyard, a server-driven UI protocol.",
      package: [licenses: ["MIT"], links: %{"GitHub" => @source_url}],
      source_url: @source_url
    ]
  end

  def application do
    [extra_applications: [:logger, :crypto], mod: {Halyard.Application, []}]
  end

  defp elixirc_paths(:test), do: ["lib", "test/support"]
  defp elixirc_paths(_), do: ["lib"]

  defp deps do
    [
      {:plug, "~> 1.15", optional: true},
      {:phoenix_pubsub, "~> 2.1", optional: true},
      {:bandit, "~> 1.5", only: :test}
    ]
  end
end
