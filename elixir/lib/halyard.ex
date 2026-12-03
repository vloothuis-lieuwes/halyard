defmodule Halyard do
  @moduledoc """
  Halyard core 2.1 for Elixir: the wire structs, the core functions and
  the server checks. `Halyard.Plug` serves pages over HTTP.

  The functions here are shortcuts to the modules that hold them.
  """

  @version "2.1"

  @doc "Returns the core version a page carries in `halyard`."
  @spec version() :: String.t()
  def version, do: @version

  @doc """
  Decodes JSON text, or an already decoded map, into the wire struct
  `mod`, such as `Halyard.Page`. Data after the JSON value is refused.
  """
  @spec decode(module(), binary() | map()) :: {:ok, struct()} | {:error, Exception.t()}
  def decode(mod, data) when is_binary(data) do
    case JSON.decode(data) do
      {:ok, v} -> mod.from_map(v)
      {:error, _} -> {:error, %Halyard.DecodeError{path: ""}}
    end
  end

  def decode(mod, data) when is_map(data), do: mod.from_map(data)

  @doc "Encodes a wire struct as JSON text."
  @spec encode!(struct()) :: String.t()
  def encode!(v), do: JSON.encode!(v)

  defdelegate tree(page), to: Halyard.Tree, as: :build
  defdelegate validate(page), to: Halyard.Tree
  defdelegate flatten(root), to: Halyard.Tree
  defdelegate apply_frame(page, frame), to: Halyard.Frames
  defdelegate diff(old, new), to: Halyard.Frames
  defdelegate outline(page), to: Halyard.Outline, as: :render
  defdelegate parse_query(path), to: Halyard.Query, as: :parse
  defdelegate optimistic(page, submit, types \\ nil), to: Halyard.Optimistic
  defdelegate display(page, pending, types \\ nil), to: Halyard.Optimistic
end
