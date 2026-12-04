defmodule Halyard.Order do
  @moduledoc """
  The precondition rule for queued submits (spec 7.3). A client that sends
  submits in order updates a submit's preconditions from its own earlier
  answers just before it sends it.
  """

  alias Halyard.{Block, Edit, Frame, Outcome, Submit}

  @typedoc "An answer to an earlier queued submit: the submit, its action's `touches` and the outcome."
  @type answer :: %{submit: Submit.t(), touches: [String.t()], outcome: Outcome.t()}

  @doc """
  The preconditions of `submit` just before it is sent. `answers` are the
  own answers received after the read point of the page the submit was made
  on (spec 7.3, rule 10), in the order received. For each field, the last stored answer
  on the same path and subject whose `touches` hold the field gives the
  token, if its frame holds the subject block with one. Otherwise the
  recorded token stays.
  """
  @spec refresh_preconditions(Submit.t(), [answer()]) :: %{optional(String.t()) => String.t()}
  def refresh_preconditions(%Submit{preconditions: pre}, _answers) when pre in [nil, %{}], do: %{}

  def refresh_preconditions(%Submit{subject: subject} = s, answers) do
    Map.new(s.preconditions, fn {field, token} ->
      last =
        answers
        |> Enum.filter(fn a ->
          a.outcome.outcome == "stored" and a.submit.path == s.path and
            a.submit.subject == subject and field in a.touches
        end)
        |> List.last()

      case last && subject not in [nil, ""] && frame_block(last.outcome.frame, subject) do
        %Block{v: %{^field => t}} when is_binary(t) -> {field, t}
        _ -> {field, token}
      end
    end)
  end

  @doc """
  The block with id `id` in a frame: in `page.blocks`, `patch.blocks`,
  `edit.blocks` or the `block` of an `insert` op. A later entry wins.
  """
  @spec frame_block(Frame.t() | nil, String.t()) :: Block.t() | nil
  def frame_block(%Frame{page: %{blocks: bs}}, id), do: last(bs, id)
  def frame_block(%Frame{patch: %{blocks: bs}}, id), do: last(bs, id)

  def frame_block(%Frame{edit: edit}, id) when edit != nil do
    case edit do
      %Edit{} = e ->
        edit_block(e, id)

      m when is_map(m) ->
        with {:ok, e} <- Edit.from_map(m), do: edit_block(e, id), else: (_ -> nil)

      _ ->
        nil
    end
  end

  def frame_block(_, _), do: nil

  defp edit_block(%Edit{} = e, id) do
    inserted = for %{op: "insert", block: %Block{} = b} <- e.ops || [], do: b
    last(e.blocks, id) || last(inserted, id)
  end

  defp last(blocks, id), do: blocks |> List.wrap() |> Enum.filter(&(&1.id == id)) |> List.last()
end
