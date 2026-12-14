defmodule Halyard.InvalidPage do
  @moduledoc """
  Why a page's tree cannot be built (spec 12). `code` is one of
  `duplicate_id`, `unknown_block`, `unknown_parent`, `parent_cycle`,
  `half_range`, `reversed_range`, `outside_parent`, `overlap` and
  `at_on_range`. `id` names the item at fault.
  """
  defexception [:code, :id]

  @type t :: %__MODULE__{code: String.t(), id: String.t()}

  @impl true
  def message(%{code: code, id: id}), do: "invalid page: #{code} (#{id})"
end
