defmodule Halyard.Fact do
  @moduledoc """
  One short fact about a page, shown with its title (spec 2.2, 17): a
  `halyard.field` without `field`, plus `tone` and `action`.

  `value` states the fact on its own and is never empty. `tone` is one of
  `Halyard.Facts.tones/0`; empty means `neutral`. `action` is the id of a
  page action of scope level `page` that the fact runs; empty means none.
  """
  use Halyard.Wire,
    fields: [
      label: {"label", :string, :always},
      value: {"value", :string, :always},
      kind: {"kind", :string, :omitempty},
      raw: {"raw", :string, :omitempty},
      currency: {"currency", :string, :omitempty},
      tone: {"tone", :string, :omitempty},
      action: {"action", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          label: String.t(),
          value: String.t(),
          kind: String.t(),
          raw: String.t(),
          currency: String.t(),
          tone: String.t(),
          action: String.t()
        }

  @members ~w(label value kind raw currency tone action)

  @optional ~w(kind raw currency tone action)

  @doc """
  Reads one entry of a page's `facts`. It never fails: an entry that is not
  an object, lacks `label` or `value`, or has a member that is not a string
  is returned as sent, so that it is written back unchanged and
  `Halyard.Facts.facts/1` reports and drops it (spec 19). So is an entry
  with an optional member set to `""`, which the struct would leave out on
  writing, so that `Halyard.Facts.facts/1` decodes it as sent, such as an
  empty `tone`.
  """
  @spec read(term()) :: t() | term()
  def read(%{"label" => l, "value" => v} = m) when is_binary(l) and is_binary(v) do
    if Enum.all?(@members, &(not Map.has_key?(m, &1) or is_binary(m[&1]))) and
         not Enum.any?(@optional, &(m[&1] == "")) do
      {:ok, f} = from_map(m)
      f
    else
      m
    end
  end

  def read(other), do: other
end

defmodule Halyard.FactsBudgetError do
  @moduledoc """
  A page has more facts, or longer ones, than a server may send (spec 17).
  The server refuses to send such a page.
  """
  defexception [:count, :text]

  @type t :: %__MODULE__{count: non_neg_integer(), text: non_neg_integer()}

  @impl true
  def message(%{count: n}) when n > 4,
    do: "halyard: page facts over budget: #{n} facts, at most 4"

  def message(%{text: n}),
    do: "halyard: page facts over budget: #{n} code points, at most 120"
end

defmodule Halyard.Facts do
  @moduledoc """
  Page facts (spec 2.2, 17, 19): the server budget, and the facts a client
  keeps and shows.
  """

  alias Halyard.{Fact, FactsBudgetError, Page}
  alias Halyard.Manifest.{Decoder, Problem}

  @budget 4
  @budget_text 120
  @max 8
  @max_text 256
  @tones ~w(neutral info active waiting success warning danger)

  @doc "The most facts a server sends."
  def budget, do: @budget
  @doc "The most code points of label and value, summed over all facts, a server sends."
  def budget_text, do: @budget_text
  @doc "The most facts a client keeps."
  def max, do: @max
  @doc "The most code points a client keeps of one label or value."
  def max_text, do: @max_text
  @doc "The values of the enum `tone` (spec 17). An unknown tone reads as `neutral`."
  def tones, do: @tones

  @doc """
  Checks facts against the server budget (spec 17): at most #{@budget}
  facts and at most #{@budget_text} code points of label and value summed.
  A page builder refuses a page over it.
  """
  @spec check_budget([Fact.t() | term()]) :: :ok | {:error, FactsBudgetError.t()}
  def check_budget(facts) when is_list(facts) do
    n = length(facts)
    text = text(facts)

    if n > @budget or text > @budget_text,
      do: {:error, %FactsBudgetError{count: n, text: text}},
      else: :ok
  end

  @doc "The number of code points of label and value summed over facts."
  @spec text([Fact.t() | term()]) :: non_neg_integer()
  def text(facts), do: Enum.reduce(facts, 0, &(&2 + entry_text(&1)))

  defp entry_text(%Fact{label: l, value: v}), do: cps(l) + cps(v)

  defp entry_text(%{} = m) do
    for k <- ["label", "value"], is_binary(m[k]), reduce: 0, do: (n -> n + cps(m[k]))
  end

  defp entry_text(_), do: 0

  defp cps(s), do: s |> String.to_charlist() |> length()

  @doc """
  Returns the facts a client shows for `p`, in order, and the problems it
  reports (spec 2.2, 19), sorted by path, then code.

  A client keeps the first #{@max} entries. It decodes each against the
  baseline struct `fact` and drops one that does not decode or whose
  cleaned value is empty or whitespace only. An unknown tone reads as `neutral`. An action that names no
  action of `p` with scope level `page` reads as empty. Labels and values
  have control and bidi characters replaced with spaces and are cut to
  #{@max_text} code points. Kept facts over the server budget are shown
  and reported with code `budget`; the budget counts kept facts only.
  """
  @spec facts(Page.t()) :: {[Fact.t()], [Problem.t()]}
  def facts(%Page{facts: []}), do: {[], []}

  def facts(%Page{facts: entries} = p) do
    page_actions = for a <- p.actions, a.scope.level == "page", into: MapSet.new(), do: a.id
    {:ok, s, _, owner} = Halyard.Manifest.struct_owner(Halyard.Baseline.manifest(), "fact")

    {kept, probs} =
      if length(entries) > @max,
        do: {Enum.take(entries, @max), [problem("/facts", "cut")]},
        else: {entries, []}

    {out, probs, text} =
      kept
      |> Enum.with_index()
      |> Enum.reduce({[], probs, 0}, fn {e, i}, {out, probs, text} ->
        base = "/facts/#{i}"
        r = Decoder.decode_struct(owner, s.members, e)
        probs = Enum.reduce(r.problems, probs, &[problem(base <> &1.path, &1.code) | &2])
        v = r.value

        f =
          struct(
            Fact,
            for(
              k <- ~w(label value kind raw currency tone action)a,
              do: {k, v[Atom.to_string(k)] || ""}
            )
          )

        cond do
          not r.ok ->
            {out, probs, text}

          blank?(f.value) ->
            {out, [problem(base <> "/value", "value") | probs], text}

          true ->
            text = text + entry_text(f)

            {f, probs} =
              if f.action != "" and not MapSet.member?(page_actions, f.action),
                do: {%{f | action: ""}, [problem(base <> "/action", "value") | probs]},
                else: {f, probs}

            {label, cut_l} = Halyard.Notice.clean_text(f.label, @max_text)
            {value, cut_v} = Halyard.Notice.clean_text(f.value, @max_text)
            probs = if cut_l, do: [problem(base <> "/label", "cut") | probs], else: probs
            probs = if cut_v, do: [problem(base <> "/value", "cut") | probs], else: probs
            {[%{f | label: label, value: value} | out], probs, text}
        end
      end)

    probs =
      if length(out) > @budget or text > @budget_text,
        do: [problem("/facts", "budget") | probs],
        else: probs

    {Enum.reverse(out), probs |> Enum.reverse() |> Enum.sort_by(&{&1.path, &1.code})}
  end

  defp problem(path, code), do: %Problem{path: path, code: code}

  # Unicode White_Space.
  @white_space [0x9, 0xA, 0xB, 0xC, 0xD, 0x20, 0x85, 0xA0, 0x1680] ++
                 Enum.to_list(0x2000..0x200A) ++ [0x2028, 0x2029, 0x202F, 0x205F, 0x3000]

  # Whether the value, cleaned for display, is empty or whitespace only.
  defp blank?(value) do
    {clean, _} = Halyard.Notice.clean_text(value, @max_text)
    clean |> String.to_charlist() |> Enum.all?(&(&1 in @white_space))
  end
end
