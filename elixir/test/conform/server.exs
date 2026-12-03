# Serves the conformance fixture on PORT (default 4100):
#
#     MIX_ENV=test mix run test/conform/server.exs
#     go run ./cmd/halyard conform -fixture http://localhost:4100
port = String.to_integer(System.get_env("PORT", "4100"))
Halyard.ConformFixture.start()

opts = [
  provider: Halyard.ConformFixture,
  hub: Halyard.ConformFixture.Hub,
  heartbeat: 200,
  validate: true
]

{:ok, _} =
  Supervisor.start_link(
    [
      {Halyard.Hub, name: Halyard.ConformFixture.Hub},
      {Bandit, plug: {Halyard.Plug, opts}, port: port, ip: :loopback}
    ],
    strategy: :one_for_one
  )

Process.sleep(:infinity)
