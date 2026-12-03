defmodule Halyard.Baseline do
  @moduledoc """
  The baseline vocabulary `halyard`, which every client renders, as typed
  structs. `priv/halyard.json` is a copy of `spec/manifests/halyard.json`.
  """
  use Halyard.Vocabulary, manifest: "../../priv/halyard.json"
end
