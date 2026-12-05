defmodule Halyard.Form do
  @moduledoc """
  Input blocks and form markup (spec 6.5): the baseline types
  `halyard.input@1` and `halyard.form@1`. `Halyard.Resolver` finds a form's
  inputs and its form actions.
  """

  alias Halyard.{Block, TypeName}
  alias Halyard.Baseline.{FormV1, InputV1}

  @doc "The type name of an input block."
  @spec input_type() :: String.t()
  def input_type, do: InputV1.type_name()

  @doc "The kind of form markup."
  @spec form_type() :: String.t()
  def form_type, do: FormV1.type_name()

  @doc "Reports whether the block is an input block."
  @spec input?(Block.t()) :: boolean()
  def input?(%Block{type: t}), do: TypeName.same?(t, InputV1.type_name())

  @doc "Decodes an input block's props, or returns `:error` when a core prop is missing or bad."
  @spec decode(Block.t()) :: {:ok, InputV1.t()} | :error
  def decode(%Block{props: props}) do
    case InputV1.decode(props) do
      {:ok, i, _problems} -> {:ok, i}
      {:error, _, _} -> :error
    end
  end

  @doc """
  Returns the initial value of an input (spec 6.5.1): `values` for
  `multichoice`, `value == "true"` for `boolean`, and `value` otherwise.
  """
  @spec initial(InputV1.t()) :: String.t() | boolean() | [String.t()]
  def initial(%InputV1{input: "multichoice", values: vs}), do: vs
  def initial(%InputV1{input: "boolean", value: v}), do: v == "true"
  def initial(%InputV1{input: "file"}), do: ""
  def initial(%InputV1{value: v}), do: v
end
