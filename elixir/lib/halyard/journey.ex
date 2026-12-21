defmodule Halyard.Journey do
  @moduledoc """
  Replay a decoded portable journey with the protocol resolver, navigation
  and frame implementations. The property receives typed pages and submits
  and can raise an ExUnit assertion. No application server is contacted.
  """
  alias Halyard.{Frames, Nav, Outcome, Page, Resolver, Submit}

  def replay!(
        %{"version" => 1, "events" => events, "home" => home, "start" => start, "seed" => seed} =
          j,
        check
      ) do
    events
    |> Enum.with_index(1)
    |> Enum.reduce(%{}, fn {e, i}, actors ->
      s = e["step"]
      actor = s["actor"] || 0
      {:ok, before} = Page.from_map(e["before"])
      {:ok, after_page} = Page.from_map(e["after"])
      {stack, previous} = Map.get(actors, actor, {[%{"path" => start}], before})

      verify = fn ok, reason ->
        unless ok, do: raise(ArgumentError, "seed #{seed} step #{i}: #{reason}")
      end

      verify.(
        previous == before and before.path == List.last(stack)["path"] and
          before.path == s["from"],
        "discontinuous page"
      )

      {:ok, r} = Resolver.new(before)
      {nav, sent, outcome} = perform(r, s, e, stack, j)

      verify.(
        if(sent, do: Submit.to_map(sent)) == e["submit"] and
          outcome != nil == (e["outcome"] != nil),
        "submit"
      )

      verify.(
        (outcome != nil or s["result"] == "navigate") and
          (s["focus"] || "") == (get_in(e, ["outcome", "focus"]) || "") and
          (s["choice"] || "") == (get_in(e, ["outcome", "choice", "value"]) || "") and
          (s["to"] || "") == (get_in(e, ["outcome", "to"]) || ""),
        "observations"
      )

      next = Nav.navigate(stack, nav, home)
      verify.(next == e["stack"] and List.last(next)["path"] == after_page.path, "navigation")

      settled =
        cond do
          nav["dismiss"] == true or nav["to"] not in [nil, ""] or s["op"] in ["refresh", "stream"] ->
            after_page

          outcome && outcome.frame ->
            case Frames.apply_frame(before, outcome.frame) do
              {:ok, p} -> p
              :reload -> after_page
              :gone -> raise ArgumentError, "unexpected gone"
            end

          true ->
            before
        end

      verify.(settled == after_page, "settled page")

      check.(%{
        step: s,
        before: before,
        after: settled,
        stack: next,
        submit: sent,
        outcome: outcome
      })

      Map.put(actors, actor, {next, settled})
    end)

    :ok
  end

  defp perform(r, s, e, stack, j) do
    case s["op"] do
      "back" ->
        {%{"dismiss" => true}, nil, nil}

      "menu" ->
        {%{"to" => if(r.page.menu == "", do: j["menu"], else: r.page.menu)}, nil, nil}

      op when op in ["stream", "refresh"] ->
        {%{}, nil, nil}

      nil ->
        a = Enum.find(r.page.actions, &(&1.id == s["action"]))
        true = Resolver.runs?(r, a)
        subject = if a.scope.level == "page", do: r.page.subject, else: s["subject"] || ""
        target = s["target"] || ""

        cond do
          s["subjects"] ->
            true = Halyard.Bulk.applicable_subjects(r, a, s["subjects"], target) == s["subjects"]

          a.scope.gesture == "drop" ->
            true = target in Resolver.drop_targets(r, a.id, subject)

          true ->
            :ok
        end

        cond do
          a.kind == "submit" ->
            {:ok, o} = Outcome.from_map(e["outcome"])
            true = Enum.join([o.outcome | Enum.map(o.refused, & &1.code)], "/") == s["result"]
            {navigation(o), submit(r, a, s, stack), o}

          Resolver.query_form?(a) ->
            {:ok, path} = Resolver.query(r, a, s["values"] || %{})
            {%{"to" => path, "intent" => a.intent}, nil, nil}

          true ->
            {:ok, to} = Resolver.fill(r, a, subject, target)
            {:ok, until} = Resolver.fill_until(r, a, subject, target)

            {%{
               "to" => to,
               "until" => until,
               "intent" => a.intent,
               "dismiss" => a.kind == "dismiss"
             }, nil, nil}
        end
    end
  end

  defp navigation(%Outcome{outcome: "refused", refused: [%{code: "needs_input"}], to: to}) do
    if Nav.valid_path?(to), do: %{"to" => to, "intent" => "task"}, else: %{}
  end

  defp navigation(%Outcome{frame: %{gone: gone}} = o) when not is_nil(gone) and o.to == "",
    do: %{"dismiss" => true}

  defp navigation(o), do: Nav.outcome_nav(o)

  defp submit(r, a, s, stack) do
    values = s["values"] || %{}

    values =
      cond do
        s["change"] ->
          {:ok, changed, _} =
            Resolver.change_submit(r, a, s["subject"], s["change"], values[s["change"]])

          changed

        Resolver.form_action?(a) ->
          true = a in Resolver.form_actions(r, a.form)
          {:ok, inputs} = Resolver.form_fields(r, a.form)

          Map.new(inputs, fn {_, input} ->
            initial = Halyard.Form.initial(input)
            value = if input.readonly, do: initial, else: Map.get(values, input.name, initial)
            {:ok, vs} = Halyard.Query.values(input.input, value)
            true = not input.required or vs != []

            {input.name,
             case input.input do
               "boolean" -> vs != []
               "multichoice" -> vs
               _ -> List.first(vs, "")
             end}
          end)

        true ->
          values
      end

    fields = if s["change"], do: [s["change"]]
    subject = s["subject"] || ""
    subjects = s["subjects"] || []

    bulk =
      for id <- subjects,
          pre = Resolver.preconditions(r, a, id),
          map_size(pre) > 0,
          into: %{},
          do: {id, pre}

    pre = if subject == "", do: %{}, else: Resolver.preconditions(r, a, subject, fields) || %{}

    %Submit{
      path: r.page.path,
      position: r.page.position,
      action: a.id,
      subject: subject,
      subjects: subjects,
      field: s["field"] || "",
      target: s["target"] || "",
      values: values,
      stack: Enum.take(stack, -Nav.max_stack()),
      preconditions: pre,
      subject_preconditions: bulk
    }
  end
end
