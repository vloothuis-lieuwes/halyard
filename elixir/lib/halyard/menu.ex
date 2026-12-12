defmodule Halyard.Menu do
  @moduledoc """
  The menu page (spec 10.6): the menu of a screen, the entries of a menu
  page, its main entries and keys (10.4), and what a client does when the
  user chooses an entry.
  """

  alias Halyard.{Action, Block, Nav, Page, Region, Regions, Resolver, Shell}

  @max_main 3

  defmodule Entry do
    @moduledoc """
    One entry of a menu page (spec 10.6): the block `id`, its `label`
    (a block without one is no entry, spec 3), the filled `to` of the entry action as `path`, and
    the entry `action`, whose region, intent, key, weight and prefetch
    apply to the entry.
    """
    defstruct [:id, :label, :path, :action]

    @type t :: %__MODULE__{
            id: String.t(),
            label: String.t(),
            path: String.t(),
            action: Halyard.Action.t()
          }
  end

  @doc "The most main entries a client honours."
  @spec max_main() :: pos_integer()
  def max_main, do: @max_main

  @doc """
  Returns the menu of a screen: the page's `menu`, else the shell's. A
  `menu` that breaks the path rules of 10.1 counts as absent. Returns nil
  when the screen has no menu. Pass only the page of a screen: a `menu` on
  a region page or a menu page is ignored.
  """
  @spec menu_of(Shell.t() | nil, Page.t() | nil) :: String.t() | nil
  def menu_of(shell, page) do
    Enum.find([page && page.menu, shell && shell.menu], &(is_binary(&1) and Nav.valid_path?(&1)))
  end

  @doc """
  Returns the entries of a menu page, in block order. The entry action of
  a block is its first offered action of kind `open` and scope level
  `block` (block actions are never query forms). A block whose entry
  action has a filled `to` that breaks the path rules is no entry; it does
  not fall back to a later action.
  """
  @spec entries(Resolver.t()) :: [Entry.t()]
  def entries(%Resolver{} = r) do
    for %Block{} = b <- r.page.blocks,
        a = entry_action(r, b),
        a != nil,
        {:ok, path} <- [Resolver.fill(r, a, b.id, "")],
        Nav.valid_path?(path),
        label = Block.name(b),
        label != nil,
        do: %Entry{id: b.id, label: label, path: path, action: a}
  end

  defp entry_action(r, b),
    do:
      r
      |> Resolver.block_actions(b.id)
      |> Enum.find(&(&1.kind == "open" and &1.scope.level == "block"))

  @doc """
  Returns the main entries a client honours: entries whose entry action
  has weight `main`, no `region` and an intent other than `task`, in block
  order, each with a path no earlier main entry has, at most `max_main/0`.
  """
  @spec main_entries(Resolver.t()) :: [Entry.t()]
  def main_entries(%Resolver{} = r), do: main(entries(r), @max_main)

  defp main(entries, limit) do
    entries
    |> Enum.filter(&main?/1)
    |> Enum.uniq_by(& &1.path)
    |> Enum.take(limit)
  end

  defp main?(%Entry{action: a}),
    do: a.weight == "main" and a.region in [nil, ""] and a.intent != "task"

  @doc "Whether `k` is a valid key: one character from a-z or 0-9 (spec 10.4)."
  @spec valid_key?(term()) :: boolean()
  def valid_key?(<<c>>) when c in ?a..?z or c in ?0..?9, do: true
  def valid_key?(_), do: false

  @doc """
  Returns the usable keys of a menu page, from key to entry path (spec
  10.4). A key that is not valid, or that an earlier entry carries, is
  ignored.
  """
  @spec keys(Resolver.t()) :: %{String.t() => String.t()}
  def keys(%Resolver{} = r) do
    Enum.reduce(entries(r), %{}, fn %Entry{action: a, path: p}, acc ->
      if valid_key?(a.key), do: Map.put_new(acc, a.key, p), else: acc
    end)
  end

  @doc """
  Lists what is wrong with a page served as a menu page, for a strict
  check: more than `max_main/0` main entries, counted before the limit
  and before repeated paths are removed. The lines hold no values.
  """
  @spec problems(Resolver.t()) :: [String.t()]
  def problems(%Resolver{} = r) do
    unnamed =
      for %Block{} = b <- r.page.blocks,
          Block.name(b) == nil,
          a = entry_action(r, b),
          a != nil,
          {:ok, path} <- [Resolver.fill(r, a, b.id, "")],
          Nav.valid_path?(path),
          do: "menu: an entry has no label"

    unnamed ++ if too_many_main?(r), do: ["menu: more than 3 main entries"], else: []
  end

  @doc "Reports whether a menu page has more than `max_main/0` main entries, as `problems/1` counts them."
  @spec too_many_main?(Resolver.t()) :: boolean()
  def too_many_main?(%Resolver{} = r),
    do:
      r |> entries() |> Stream.filter(&main?/1) |> Enum.take(@max_main + 1) |> length() >
        @max_main

  @doc """
  Returns the entry a client marks as current for the screen at `path`
  (spec 10.6): the first entry whose path, without its query, equals
  `path` without its query; else the first entry with the longest path
  that, followed by `/`, is a prefix of it. An entry whose entry action
  has `region` is never current. Returns nil when no entry is current.
  """
  @spec current_entry(Resolver.t(), String.t()) :: Entry.t() | nil
  def current_entry(%Resolver{} = r, path) do
    anchor = before_query(path)
    es = r |> entries() |> Enum.filter(&(&1.action.region in [nil, ""]))

    Enum.find(es, &(before_query(&1.path) == anchor)) ||
      es
      |> Enum.filter(&String.starts_with?(anchor, before_query(&1.path) <> "/"))
      |> Enum.reduce(nil, fn e, best ->
        if best == nil or byte_size(before_query(e.path)) > byte_size(before_query(best.path)),
          do: e,
          else: best
      end)
  end

  defp before_query(p), do: p |> String.split("?", parts: 2) |> hd()

  @doc """
  Applies the user's choice of menu entry `entry` (spec 10.6, "Choosing an
  entry"). `regions` are the current screen's regions and `stacks` their
  region stacks; `task?` is true when the current entry of the screen
  stack is a task. Returns `{:ok, stacks}` when the entry opens in a
  region, `:task` when the client opens the path as a task on the screen
  stack, and `:screen` when it resets the screen stack to the path.
  """
  @spec open([Region.t()], map() | nil, Entry.t(), boolean()) :: {:ok, map()} | :task | :screen
  def open(regions, stacks, %Entry{action: %Action{} = a, path: path}, task?) do
    in_region =
      if task? or a.region in [nil, ""],
        do: :screen,
        else: Regions.open(regions || [], stacks, nil, %Action{a | kind: "open", to: path})

    case in_region do
      {:ok, _} = ok -> ok
      :screen when a.intent == "task" -> :task
      :screen -> :screen
    end
  end

  @doc """
  Returns the screen stack after the user chooses `entry` when it does not
  open in a region (spec 10.6): an entry action with intent `task` pushes
  the path as a task; any other resets the stack to the path alone.
  """
  @spec stack([map()], Entry.t()) :: [map()]
  def stack(stack, %Entry{action: %Action{intent: "task"}, path: path}),
    do: Nav.navigate(stack, %{"to" => path, "intent" => "task"}, "")

  def stack(_stack, %Entry{path: path}), do: [%{"path" => path}]
end
