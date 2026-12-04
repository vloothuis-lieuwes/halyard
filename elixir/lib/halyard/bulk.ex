defmodule Halyard.Bulk do
  @moduledoc "Bulk actions (spec 6.8): one submit for several blocks."

  alias Halyard.Action

  @doc "The caps name of a client that offers bulk actions."
  @spec cap() :: String.t()
  def cap, do: "many@1"

  @doc "The most block ids a bulk submit holds."
  @spec max_subjects() :: pos_integer()
  def max_subjects, do: 500

  @doc "Reports whether the action is a bulk action: block level, submit and many."
  @spec bulk?(Action.t()) :: boolean()
  def bulk?(%Action{many: true, kind: "submit", scope: %{level: "block"}}), do: true
  def bulk?(%Action{}), do: false
end
