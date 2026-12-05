defmodule Halyard.Application do
  @moduledoc false
  use Application

  @impl true
  def start(_type, _args) do
    children = [{Halyard.Caps.Store, name: Halyard.Caps.Store.Default, mode: :open}]
    Supervisor.start_link(children, strategy: :one_for_one, name: Halyard.Supervisor)
  end
end
