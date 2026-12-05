defmodule Halyard.Nav do
  @moduledoc """
  Navigation (spec 10.1): the client's stack of screens, the steps an
  action or outcome takes on it, and the fallback for clients without the
  `nav@1` cap.

  A screen is a map `%{"path" => path}`, with `"intent" => "task"` for a
  screen opened as a task. An absent intent is `drill`.
  """

  alias Halyard.{Action, Frame, Outcome, Page, Submit}

  @max_stack 32

  @doc "The caps name of a client that follows navigation."
  def cap, do: "nav@1"

  @doc "The most stack entries a client sends and a server uses."
  def max_stack, do: @max_stack

  @doc "Whether `k` is a navigation key: one character from a-z or 0-9 (spec 10.4)."
  @spec valid_key?(term()) :: boolean()
  def valid_key?(<<c>>) when c in ?a..?z or c in ?0..?9, do: true
  def valid_key?(_), do: false

  @doc """
  The usable navigation keys of a shell, from key to path (spec 10.4). A key
  that is not valid, or that an earlier entry carries, is ignored.
  """
  @spec keys(Halyard.Shell.t() | nil) :: %{String.t() => String.t()}
  def keys(nil), do: %{}

  def keys(%Halyard.Shell{nav: nav}) do
    Enum.reduce(nav, %{}, fn n, acc ->
      if valid_key?(n.key), do: Map.put_new(acc, n.key, n.path), else: acc
    end)
  end

  @doc """
  Whether a client may follow `path`: it starts with `/`, not with `//` or
  `/\\`, and holds no ASCII control character. Browsers drop tabs and line
  breaks from a URL, so `"/\t/x"` would become `"//x"`.
  """
  @spec valid_path?(String.t()) :: boolean()
  def valid_path?("//" <> _), do: false
  def valid_path?("/\\" <> _), do: false
  def valid_path?("/" <> _ = p), do: not String.match?(p, ~r/[\x00-\x1f\x7f]/)
  def valid_path?(_), do: false

  @doc """
  Returns the stack after the navigation `nav`, a map with the optional
  keys `"to"`, `"intent"`, `"dismiss"` and `"until"`. `home` is the shell's
  home path. A navigation with a path a client may not follow leaves the
  stack as it is.
  """
  @spec navigate([map()], map(), String.t()) :: [map()]
  def navigate(stack, nav, home) do
    to = Map.get(nav, "to") || ""
    until = Map.get(nav, "until") || ""
    dismiss? = Map.get(nav, "dismiss") == true

    cond do
      to != "" and not valid_path?(to) -> stack
      dismiss? and until != "" and not valid_path?(until) -> stack
      true -> stack |> dismiss(dismiss?, until, home) |> open(to, Map.get(nav, "intent"))
    end
  end

  defp dismiss(stack, false, _until, _home), do: stack

  defp dismiss(stack, true, until, home) do
    case unwind(stack, until) do
      [] -> [%{"path" => home}]
      s -> s
    end
  end

  defp unwind([], _until), do: []
  defp unwind(stack, ""), do: Enum.drop(stack, -1)

  defp unwind(stack, until) do
    below = Enum.drop(stack, -1)

    case below |> Enum.reverse() |> Enum.find_index(&(&1["path"] == until)) do
      nil -> below ++ [%{"path" => until}]
      i -> Enum.take(below, length(below) - i)
    end
  end

  defp open(stack, "", _intent), do: stack
  defp open(stack, to, "task"), do: stack ++ [%{"path" => to, "intent" => "task"}]
  defp open([], to, "replace"), do: [%{"path" => to}]

  defp open(stack, to, "replace") do
    List.update_at(stack, -1, &Map.put(&1, "path", to))
  end

  defp open(stack, to, _drill) do
    case List.last(stack) do
      %{"path" => ^to} -> stack
      _ -> stack ++ [%{"path" => to}]
    end
  end

  @doc "The navigation of an outcome, as for `navigate/3`. A refused outcome has none."
  @spec outcome_nav(Outcome.t()) :: map()
  def outcome_nav(%Outcome{outcome: "stored"} = o),
    do: %{"to" => o.to, "intent" => o.intent, "dismiss" => o.dismiss, "until" => o.until}

  def outcome_nav(%Outcome{}), do: %{}

  @doc """
  Returns the stack of a submit as a server may use it: at most the last
  32 entries, with intents other than `task` read as `drill`. Empty when
  the last entry is not the submit's path or the stack is not a list of
  entries. A hint only: never use it for authority or validation, and do
  not store or log it.
  """
  @spec screens(Submit.t()) :: [map()]
  def screens(%Submit{stack: stack, path: path}) when is_list(stack) and stack != [] do
    if Enum.all?(stack, &entry?/1) and List.last(stack)["path"] == path do
      stack
      |> Enum.take(-@max_stack)
      |> Enum.map(fn
        %{"intent" => "task", "path" => p} -> %{"path" => p, "intent" => "task"}
        %{"path" => p} -> %{"path" => p}
      end)
    else
      []
    end
  end

  def screens(%Submit{}), do: []

  defp entry?(%{"path" => p}) when is_binary(p), do: true
  defp entry?(_), do: false

  @doc """
  Returns the outcome as a server sends it to a client whose caps lack
  `nav@1`: a dismiss with `until` and no `to` opens `until`, and `intent`,
  `dismiss` and `until` are removed.
  """
  @spec fallback_outcome(Outcome.t()) :: Outcome.t()
  def fallback_outcome(%Outcome{} = o) do
    to = if o.dismiss and o.to == "", do: o.until, else: o.to
    %{o | to: to, intent: "", dismiss: false, until: ""}
  end

  @doc """
  Returns the action as a server sends it to a client whose caps lack
  `nav@1`, or nil when it must be left out. An action of kind `dismiss`
  becomes one of kind `open` whose `to` is the action's `to`, else its
  `until`; without either it is left out. `intent` and `until` are
  removed from every action.
  """
  @spec fallback_action(Action.t()) :: Action.t() | nil
  def fallback_action(%Action{kind: "dismiss", to: "", until: ""}), do: nil

  def fallback_action(%Action{kind: "dismiss"} = a) do
    to = if a.to == "", do: a.until, else: a.to
    %{a | kind: "open", to: to, intent: "", until: "", prefetch: nil}
  end

  def fallback_action(%Action{} = a), do: %{a | intent: "", until: ""}

  @doc "Applies `fallback_action/1` to every action of the page."
  @spec fallback_page(Page.t()) :: Page.t()
  def fallback_page(%Page{} = p) do
    %{p | actions: p.actions |> Enum.map(&fallback_action/1) |> Enum.reject(&is_nil/1)}
  end

  @doc "Applies `fallback_page/1` to a page frame."
  @spec fallback_frame(Frame.t() | nil) :: Frame.t() | nil
  def fallback_frame(%Frame{page: %Page{} = p} = f), do: %{f | page: fallback_page(p)}
  def fallback_frame(f), do: f
end
