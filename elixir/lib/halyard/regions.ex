defmodule Halyard.Regions do
  @moduledoc """
  Regions (spec 10.2): places beside the screen where the client shows
  live pages. Each region has a region stack: the paths opened in it,
  oldest first, without the region's own `path`. An empty stack shows the
  region's path, or nothing.

  Region stacks are maps from a region id to a list of paths.
  """

  alias Halyard.{Action, Nav, Page, Region, Shell}

  @max 32

  @doc "The most region entries a list holds (spec 10.2.1)."
  @spec max() :: pos_integer()
  def max, do: @max

  @doc "Reports whether `id` matches `[a-z][a-z0-9-]*`."
  @spec valid_id?(term()) :: boolean()
  def valid_id?(id) when is_binary(id), do: String.match?(id, ~r/\A[a-z][a-z0-9-]*\z/)
  def valid_id?(_), do: false

  @doc """
  Returns the region entries of a screen whose page is `page` (spec
  10.2.1): the page's regions, else the shell's. It drops an entry with a
  bad or repeated id, no type or a bad path, and keeps at most 32. It does
  not decode props. `page` and `shell` may be nil.
  """
  @spec regions_of(Page.t() | nil, Shell.t() | nil) :: [Region.t()]
  def regions_of(page, shell) do
    list =
      case {page, shell} do
        {%Page{regions: rs}, _} when is_list(rs) -> rs
        {_, %Shell{regions: rs}} -> rs
        _ -> []
      end

    list
    |> Enum.reduce({[], MapSet.new()}, fn r, {out, seen} ->
      if length(out) < @max and valid_id?(r.id) and not MapSet.member?(seen, r.id) and
           r.type != "" and (r.path == "" or Nav.valid_path?(r.path)),
         do: {[r | out], MapSet.put(seen, r.id)},
         else: {out, seen}
    end)
    |> elem(0)
    |> Enum.reverse()
  end

  @doc """
  Lists what is wrong with a list of region entries, for a strict check
  (spec 10.2.1). The lines hold no values.
  """
  @spec problems([Region.t()] | nil) :: [String.t()]
  def problems(nil), do: []

  def problems(rs) do
    many = if length(rs) > @max, do: ["regions: more than 32 entries"], else: []

    {lines, _} =
      Enum.flat_map_reduce(rs, MapSet.new(), fn r, seen ->
        id =
          cond do
            not valid_id?(r.id) -> ["regions: an id breaks the grammar"]
            MapSet.member?(seen, r.id) -> ["regions: an id is repeated"]
            true -> []
          end

        type = if r.type == "", do: ["regions: an entry has no type"], else: []

        path =
          if r.path != "" and not Nav.valid_path?(r.path),
            do: ["regions: a path breaks the path rules"],
            else: []

        {id ++ type ++ path, MapSet.put(seen, r.id)}
      end)

    many ++ lines
  end

  @doc """
  Applies the user's activation of an action of kind `open` (spec
  10.2.3). `regions` are the current screen's entries; `from` is the
  region id of the page the action is on, or nil for the screen. Returns
  `{:ok, stacks}` with the stacks of every region in `regions`, or
  `:screen` when the client opens `to` as a screen by intent instead
  (spec 10.1). A bad `to` leaves the stacks unchanged.
  """
  @spec open([Region.t()], map(), String.t() | nil, Action.t() | nil) :: {:ok, map()} | :screen
  def open(regions, stacks, from, action) do
    with %Action{region: id, to: to} when id != "" <- action,
         true <- Enum.any?(regions, &(&1.id == id)) do
      stacks = stacks || %{}
      out = Map.new(regions, &{&1.id, Map.get(stacks, &1.id) || []})

      cond do
        not Nav.valid_path?(to) -> {:ok, out}
        from == id -> {:ok, Map.update!(out, id, &(&1 ++ [to]))}
        true -> {:ok, Map.put(out, id, [to])}
      end
    else
      _ -> :screen
    end
  end

  @doc """
  Applies the user's activation of shell nav entry `entry` (spec 10.2.3,
  nav entries). `regions` are the current screen's entries; `task?` is
  true when the current entry of the screen stack is a task. Returns
  `{:ok, stacks}`, or `:screen` when the client resets the screen stack to
  the entry's path instead.
  """
  @spec nav_open([Region.t()], map(), Halyard.NavItem.t(), boolean()) :: {:ok, map()} | :screen
  def nav_open(_regions, _stacks, _entry, true), do: :screen
  def nav_open(_regions, _stacks, %Halyard.NavItem{region: r}, _) when r in [nil, ""], do: :screen

  def nav_open(regions, stacks, %Halyard.NavItem{} = e, false) do
    open(regions, stacks, nil, %Action{
      id: "",
      kind: "open",
      label: e.label,
      to: e.path,
      region: e.region
    })
  end

  @doc """
  Lists the nav entries of `shell` whose `region` breaks the id grammar or
  names no region of the shell, for a strict check (spec 10.2.3). Check
  the shell before the caps fallback removes regions. The lines hold no
  values.
  """
  @spec nav_problems(Halyard.Shell.t()) :: [String.t()]
  def nav_problems(%Halyard.Shell{nav: nav, regions: rs}) do
    ids = MapSet.new(rs || [], & &1.id)

    Enum.flat_map(nav || [], fn n ->
      cond do
        n.region in [nil, ""] -> []
        not valid_id?(n.region) -> ["nav: a region id breaks the grammar"]
        not MapSet.member?(ids, n.region) -> ["nav: a region names no region of the shell"]
        true -> []
      end
    end)
  end

  @doc """
  Applies navigation `nav` from a page in a region whose type has
  navigation rule `rule` (`"push"` or `"reset"`, spec 10.2.5). Returns the
  new screen stack and whether the region's top page closes. A dismiss
  closes it; `until` has no effect. A `to` opens by intent under `"push"`, or as a task for intent `"task"`;
  otherwise it replaces the stack with one drill entry. A bad `to`
  ignores the whole navigation.
  """
  @spec navigate(String.t() | nil, [map()], map()) :: {[map()], boolean()}
  def navigate(rule, stack, nav) do
    to = Map.get(nav, "to") || ""

    cond do
      to != "" and not Nav.valid_path?(to) ->
        {stack, false}

      true ->
        stack =
          cond do
            to == "" ->
              stack

            rule == "push" or nav["intent"] == "task" ->
              Nav.navigate(stack, %{"to" => to, "intent" => nav["intent"]}, "")

            true ->
              [%{"path" => to}]
          end

        {stack, Map.get(nav, "dismiss") == true}
    end
  end

  @doc """
  Returns the stacks of the entries of `next` when the screen changes
  from the entries `before` (spec 10.2.4): a region with the same id,
  type and path keeps its stack; every other starts empty.
  """
  @spec keep([Region.t()], [Region.t()], map()) :: map()
  def keep(before, next, stacks) do
    old = Map.new(before, &{&1.id, &1})
    stacks = stacks || %{}

    Map.new(next, fn r ->
      case Map.get(old, r.id) do
        %Region{type: t, path: p} when t == r.type and p == r.path ->
          {r.id, Map.get(stacks, r.id) || []}

        _ ->
          {r.id, []}
      end
    end)
  end
end
