defmodule Halyard.Decoration do
  @moduledoc "A presentation effect on a block or markup (spec 20). A client may always ignore one."
  use Halyard.Wire,
    fields: [name: {"name", :string, :always}, props: {"props", :props, :omitempty}]

  @type t :: %__MODULE__{name: String.t(), props: map()}
end

defmodule Halyard.Block do
  @moduledoc "One item on a page (spec 3)."
  use Halyard.Wire,
    fields: [
      id: {"id", :string, :always},
      type: {"type", :string, :always},
      label: {"label", :string, :omitempty},
      match: {"match", :any, :omitempty},
      props: {"props", :props, :omitempty},
      class: {"class", :string, :omitempty},
      v: {"v", {:map, :string}, :omitempty},
      decor: {"decor", {:list, {:value, Halyard.Decoration}}, :omitempty},
      # Passages of the block's text (spec 3.1), kept as sent. Read them
      # with `Halyard.Marks.marks/1`.
      marks: {"marks", :any, :omitempty}
    ]

  @type t :: %__MODULE__{
          id: String.t(),
          type: String.t(),
          label: String.t(),
          match: term(),
          props: map(),
          class: String.t(),
          v: %{optional(String.t()) => String.t()},
          decor: [Halyard.Decoration.t()],
          marks: term()
        }

  @doc "Returns the label, or the id when the label is empty."
  @spec name(t()) :: String.t()
  def name(%__MODULE__{label: "", id: id}), do: id
  def name(%__MODULE__{label: label}), do: label
end

defmodule Halyard.Markup do
  @moduledoc "A stand-off annotation over a range of blocks (spec 4)."
  use Halyard.Wire,
    fields: [
      id: {"id", :string, :always},
      kind: {"kind", :string, :always},
      label: {"label", :string, :omitempty},
      match: {"match", :any, :omitempty},
      parent: {"parent", :string, :omitempty},
      start: {"start", :string, :omitempty},
      end: {"end", :string, :omitempty},
      at: {"at", :string, :omitempty},
      props: {"props", :props, :omitempty},
      v: {"v", {:map, :string}, :omitempty},
      decor: {"decor", {:list, {:value, Halyard.Decoration}}, :omitempty}
    ]

  @type t :: %__MODULE__{
          id: String.t(),
          kind: String.t(),
          label: String.t(),
          match: term(),
          parent: String.t(),
          start: String.t(),
          end: String.t(),
          at: String.t(),
          props: map(),
          v: %{optional(String.t()) => String.t()},
          decor: [Halyard.Decoration.t()]
        }

  @doc "Reports whether the markup covers no block."
  @spec empty?(t()) :: boolean()
  def empty?(%__MODULE__{start: "", end: ""}), do: true
  def empty?(%__MODULE__{}), do: false

  @doc "Returns the label, or the id when the label is empty."
  @spec name(t()) :: String.t()
  def name(%__MODULE__{label: "", id: id}), do: id
  def name(%__MODULE__{label: label}), do: label

  @doc "Reports whether the markup is layout: it has no label (spec 4)."
  @spec layout?(t()) :: boolean()
  def layout?(%__MODULE__{label: label}), do: label in ["", nil]
end

defmodule Halyard.Link do
  @moduledoc "A typed edge between two blocks (spec 5)."
  use Halyard.Wire,
    fields: [
      id: {"id", :string, :always},
      kind: {"kind", :string, :always},
      label: {"label", :string, :omitempty},
      from: {"from", :string, :always},
      to: {"to", :string, :always},
      props: {"props", :props, :omitempty}
    ]

  @type t :: %__MODULE__{
          id: String.t(),
          kind: String.t(),
          label: String.t(),
          from: String.t(),
          to: String.t(),
          props: map()
        }

  @doc "Returns the label, or the name part of the kind when the label is empty."
  @spec name(t()) :: String.t()
  def name(%__MODULE__{label: "", kind: kind}) do
    case Halyard.TypeName.parse(kind) do
      {:ok, {_vocab, name, _major}} -> name
      :error -> kind
    end
  end

  def name(%__MODULE__{label: label}), do: label
end

defmodule Halyard.Scope do
  @moduledoc """
  Where an action applies (spec 6.2). `target` is nil, an id, or a selector
  map with string keys.
  """
  use Halyard.Wire,
    fields: [
      level: {"level", :string, :always},
      target: {"target", :target, :omitempty},
      field: {"field", :string, :omitempty},
      gesture: {"gesture", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          level: String.t(),
          target: nil | String.t() | map(),
          field: String.t(),
          gesture: String.t()
        }
end

defmodule Halyard.Action do
  @moduledoc """
  Something the user may do (spec 6.1). `kind` says what it does: a core
  kind (`"open"`, `"submit"`, `"dismiss"`) or a vocabulary kind, a type
  name such as `"demo.permission@1"` (spec 6.1.1). Members that do not belong
  to the kind are ignored.

  For readers of libraries v0.1, the encoder also writes `"submit": true`
  on an action of kind `"submit"`. The decoder ignores `submit`.
  """
  use Halyard.Wire,
    fields: [
      id: {"id", :string, :always},
      kind: {"kind", :string, :omitempty},
      submit: {"submit", :bool, {:derived, :legacy_submit}},
      label: {"label", :string, :always},
      help: {"help", :string, :omitempty},
      weight: {"weight", :string, :omitempty},
      scope: {"scope", {:value, Halyard.Scope}, :always},
      key: {"key", :string, :omitempty},
      confirm: {"confirm", :string, :omitempty},
      touches: {"touches", {:list, :string}, :omitempty},
      optimistic: {"optimistic", :string, :omitempty},
      order: {"order", :string, :omitempty},
      commit: {"commit", :string, :omitempty},
      to: {"to", :string, :omitempty},
      intent: {"intent", :string, :omitempty},
      until: {"until", :string, :omitempty},
      region: {"region", :string, :omitempty},
      prefetch: {"prefetch", :any, :omitempty},
      many: {"many", :bool, :omitempty},
      props: {"props", :props, :omitempty}
    ]

  @type t :: %__MODULE__{
          id: String.t(),
          kind: String.t(),
          label: String.t(),
          help: String.t(),
          weight: String.t(),
          scope: Halyard.Scope.t(),
          key: String.t(),
          confirm: String.t(),
          touches: [String.t()],
          optimistic: String.t(),
          order: String.t(),
          commit: String.t(),
          to: String.t(),
          intent: String.t(),
          until: String.t(),
          region: String.t(),
          prefetch: term(),
          many: boolean(),
          props: map()
        }

  @core_kinds ["open", "submit", "dismiss"]

  @doc "The core kinds (spec 6.1.1)."
  @spec core_kinds() :: [String.t()]
  def core_kinds, do: @core_kinds

  @doc "Reports whether `kind` is a vocabulary kind: a value that contains `@` (spec 6.1.1)."
  @spec vocabulary_kind?(term()) :: boolean()
  def vocabulary_kind?(kind), do: Halyard.TypeName.valid?(kind)

  @doc false
  def legacy_submit(%__MODULE__{kind: kind}), do: kind == "submit"
end

defmodule Halyard.Class do
  @moduledoc "A shared set of capabilities (spec 6.3)."
  use Halyard.Wire,
    fields: [
      actions: {"actions", {:list, :string}, :omitempty},
      edit: {"edit", {:list, :string}, :omitempty},
      drop: {"drop", {:list, :string}, :omitempty},
      # The group key for bulk selection (spec 6.3, 6.8).
      select: {"select", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          actions: [String.t()],
          edit: [String.t()],
          drop: [String.t()],
          select: String.t()
        }
end

defmodule Halyard.Problem do
  @moduledoc "A refusal or a warning (spec 8)."
  use Halyard.Wire,
    fields: [
      code: {"code", :string, :always},
      path: {"path", :string, :omitempty},
      subject: {"subject", :string, :omitempty},
      detail: {"detail", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          code: String.t(),
          path: String.t(),
          subject: String.t(),
          detail: String.t()
        }
end

defmodule Halyard.Choice do
  @moduledoc """
  A value with its label. An outcome's `choice` names the item a create
  page made, for the relation input that opened it (spec 6.5.2).
  """
  use Halyard.Wire,
    fields: [
      value: {"value", :string, :always},
      label: {"label", :string, :omitempty}
    ]

  @type t :: %__MODULE__{value: String.t(), label: String.t()}
end

defmodule Halyard.Region do
  @moduledoc """
  One region entry (spec 10.2.1): a place beside the screen where the
  client shows live pages. `id` is unique in its list and actions name it;
  `type` is a region type name; `path` is the page the region shows when
  its region stack is empty.
  """
  use Halyard.Wire,
    fields: [
      id: {"id", :string, :always},
      type: {"type", :string, :always},
      path: {"path", :string, :omitempty},
      props: {"props", :props, :omitempty}
    ]

  @type t :: %__MODULE__{id: String.t(), type: String.t(), path: String.t(), props: map()}
end

defmodule Halyard.Page do
  @moduledoc "One screen's content (spec 2)."
  use Halyard.Wire,
    fields: [
      halyard: {"halyard", :string, :always},
      path: {"path", :string, :always},
      title: {"title", :string, :always},
      subject: {"subject", :string, :omitempty},
      position: {"position", :string, :always},
      lens: {"lens", :string, :omitempty},
      props: {"props", :props, :omitempty},
      blocks: {"blocks", {:list, {:value, Halyard.Block}}, :always},
      markup: {"markup", {:list, {:value, Halyard.Markup}}, :omitempty},
      links: {"links", {:list, {:value, Halyard.Link}}, :omitempty},
      actions: {"actions", {:list, {:value, Halyard.Action}}, :omitempty},
      classes: {"classes", {:map, {:value, Halyard.Class}}, :omitempty},
      warnings: {"warnings", {:list, {:value, Halyard.Problem}}, :omitempty},
      facts: {"facts", {:entries, Halyard.Fact}, :omitempty},
      regions: {"regions", {:nil_list, {:value, Halyard.Region}}, :omitnil}
    ]

  @typedoc """
  `regions` is nil when the page declares none, so the shell's apply; an
  empty list means the screen has no regions (spec 10.2.1).

  `facts` are short facts about the page, shown with its title (spec 2.2).
  An entry read from JSON that is not a well-formed fact is kept as sent;
  `Halyard.Facts.facts/1` gives the facts a client keeps.
  """
  @type t :: %__MODULE__{
          halyard: String.t(),
          path: String.t(),
          title: String.t(),
          subject: String.t(),
          position: String.t(),
          lens: String.t(),
          props: map(),
          blocks: [Halyard.Block.t()],
          markup: [Halyard.Markup.t()],
          links: [Halyard.Link.t()],
          actions: [Halyard.Action.t()],
          classes: %{optional(String.t()) => Halyard.Class.t()},
          warnings: [Halyard.Problem.t()],
          facts: [Halyard.Fact.t() | term()],
          regions: [Halyard.Region.t()] | nil
        }
end

defmodule Halyard.Patch do
  @moduledoc "In-place changes of a frame (spec 9)."
  use Halyard.Wire,
    fields: [
      blocks: {"blocks", {:list, {:value, Halyard.Block}}, :omitempty},
      markup: {"markup", {:list, {:value, Halyard.Markup}}, :omitempty},
      classes: {"classes", {:map, {:value, Halyard.Class}}, :omitempty}
    ]

  @type t :: %__MODULE__{
          blocks: [Halyard.Block.t()],
          markup: [Halyard.Markup.t()],
          classes: %{optional(String.t()) => Halyard.Class.t()}
        }
end

defmodule Halyard.Op do
  @moduledoc "One tree operation of an edit (spec 9.1). Empty `into` is the root; empty `after` the first place."
  use Halyard.Wire,
    fields: [
      op: {"op", :string, :always},
      id: {"id", :string, :omitempty},
      block: {"block", {:struct, Halyard.Block}, :omitempty},
      markup: {"markup", {:struct, Halyard.Markup}, :omitempty},
      into: {"into", :string, :omitempty},
      after: {"after", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          op: String.t(),
          id: String.t(),
          block: Halyard.Block.t() | nil,
          markup: Halyard.Markup.t() | nil,
          into: String.t(),
          after: String.t()
        }
end

defmodule Halyard.Edit do
  @moduledoc "Structural changes of a frame (spec 9.1): ops on the tree, then replacements as in a patch."
  use Halyard.Wire,
    fields: [
      ops: {"ops", {:list, {:value, Halyard.Op}}, :omitempty},
      blocks: {"blocks", {:list, {:value, Halyard.Block}}, :omitempty},
      markup: {"markup", {:list, {:value, Halyard.Markup}}, :omitempty},
      classes: {"classes", {:map, {:value, Halyard.Class}}, :omitempty}
    ]

  @type t :: %__MODULE__{
          ops: [Halyard.Op.t()],
          blocks: [Halyard.Block.t()],
          markup: [Halyard.Markup.t()],
          classes: %{optional(String.t()) => Halyard.Class.t()}
        }
end

defmodule Halyard.Frame do
  @moduledoc """
  Brings a page up to date (spec 9). Exactly one of page, patch, edit, reload
  and gone is set. `edit` is a `Halyard.Edit`, or the JSON value as received:
  it is decoded when applied, so a malformed edit reloads (spec 9.1).
  """
  use Halyard.Wire,
    fields: [
      position: {"position", :string, :always},
      base: {"base", :string, :omitempty},
      page: {"page", {:struct, Halyard.Page}, :omitempty},
      patch: {"patch", {:struct, Halyard.Patch}, :omitempty},
      edit: {"edit", :any, :omitempty},
      reload: {"reload", :bool, :omitempty},
      gone: {"gone", {:struct, Halyard.Problem}, :omitempty}
    ]

  @type t :: %__MODULE__{
          position: String.t(),
          base: String.t(),
          page: Halyard.Page.t() | nil,
          patch: Halyard.Patch.t() | nil,
          edit: Halyard.Edit.t() | term() | nil,
          reload: boolean(),
          gone: Halyard.Problem.t() | nil
        }
end

defmodule Halyard.Submit do
  @moduledoc "A request to perform an action (spec 7)."
  use Halyard.Wire,
    fields: [
      path: {"path", :string, :always},
      position: {"position", :string, :always},
      action: {"action", :string, :always},
      subject: {"subject", :string, :omitempty},
      target: {"target", :string, :omitempty},
      field: {"field", :string, :omitempty},
      values: {"values", :props, :omitempty},
      preconditions: {"preconditions", {:map, :string}, :omitempty},
      # A hint (spec 10.1), kept raw so a bad stack never fails the submit.
      # Read it with `Halyard.Nav.screens/1`.
      stack: {"stack", :raw, :omitempty},
      # The block ids of a bulk submit, instead of subject (spec 6.8).
      subjects: {"subjects", {:list, :string}, :omitempty},
      # For each subject of a bulk submit, its preconditions (spec 6.8).
      subject_preconditions: {"subjectPreconditions", {:map, {:map, :string}}, :omitempty}
    ]

  @type t :: %__MODULE__{
          path: String.t(),
          position: String.t(),
          action: String.t(),
          subject: String.t(),
          target: String.t(),
          field: String.t(),
          values: map(),
          preconditions: %{optional(String.t()) => String.t()},
          stack: term(),
          subjects: [String.t()],
          subject_preconditions: %{optional(String.t()) => %{optional(String.t()) => String.t()}}
        }
end

defmodule Halyard.Outcome do
  @moduledoc """
  The answer to a submit (spec 7.2). `outcome` is `"stored"` or `"refused"`.

  `notice` says what a stored write did, for announcement and logs (spec
  7.2). `Halyard.Plug` drops it from refused outcomes and cleans it
  (`Halyard.Notice`).

  `topics` is for the server only and is never encoded. After a stored
  outcome `Halyard.Plug` notifies `Halyard.Hub` with these topics. Name
  every topic whose pages the submit may change, including list or
  collection topics: a stream reads its topics once, when it opens. A
  superset is safe; a missing topic leaves pages stale. An empty list
  wakes every stream.
  """
  use Halyard.Wire,
    local: [topics: []],
    fields: [
      outcome: {"outcome", :string, :always},
      refused: {"refused", {:list, {:value, Halyard.Problem}}, :omitempty},
      warnings: {"warnings", {:list, {:value, Halyard.Problem}}, :omitempty},
      frame: {"frame", {:struct, Halyard.Frame}, :omitempty},
      to: {"to", :string, :omitempty},
      focus: {"focus", :string, :omitempty},
      choice: {"choice", {:struct, Halyard.Choice}, :omitempty},
      intent: {"intent", :string, :omitempty},
      dismiss: {"dismiss", :bool, :omitempty},
      until: {"until", :string, :omitempty},
      notice: {"notice", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          outcome: String.t(),
          refused: [Halyard.Problem.t()],
          warnings: [Halyard.Problem.t()],
          frame: Halyard.Frame.t() | nil,
          to: String.t(),
          focus: String.t(),
          choice: Halyard.Choice.t() | nil,
          intent: String.t(),
          dismiss: boolean(),
          until: String.t(),
          notice: String.t(),
          topics: [String.t()]
        }

  @doc """
  Returns a refused outcome that asks the user for input (spec 7.2): one
  problem of code `needs_input` and `to`, the path of a page with a form.
  The client opens `to` with intent `task`. Nothing was stored.
  """
  @spec needs_input(String.t(), String.t()) :: t()
  def needs_input(to, detail \\ "More input is needed."),
    do: %__MODULE__{
      outcome: "refused",
      refused: [%Halyard.Problem{code: "needs_input", detail: detail}],
      to: to,
      intent: "task"
    }

  @doc """
  Returns the stored outcome of a create page opened from a relation input
  (spec 6.5.2): it dismisses the create page and names the new item, so the
  input that opened it takes `value`, shown as `label`.
  """
  @spec created(String.t(), String.t()) :: t()
  def created(value, label),
    do: %__MODULE__{
      outcome: "stored",
      dismiss: true,
      choice: %Halyard.Choice{value: value, label: label}
    }
end

defmodule Halyard.NavItem do
  @moduledoc "One navigation entry of the shell."
  use Halyard.Wire,
    fields: [
      label: {"label", :string, :always},
      path: {"path", :string, :always},
      group: {"group", :string, :omitempty},
      prefetch: {"prefetch", :any, :omitempty},
      key: {"key", :string, :omitempty},
      region: {"region", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          label: String.t(),
          path: String.t(),
          group: String.t(),
          prefetch: term(),
          key: String.t(),
          region: String.t()
        }
end

defmodule Halyard.Shell do
  @moduledoc "What a client loads first (spec 10)."
  use Halyard.Wire,
    fields: [
      halyard: {"halyard", :string, :always},
      title: {"title", :string, :always},
      home: {"home", :string, :omitempty},
      nav: {"nav", {:list, {:value, Halyard.NavItem}}, :always},
      regions: {"regions", {:list, {:value, Halyard.Region}}, :omitempty},
      lang: {"lang", :string, :omitempty},
      time_zone: {"timeZone", :string, :omitempty},
      search: {"search", :string, :omitempty}
    ]

  @typedoc """
  `lang` is the user's interface language (BCP 47) and `time_zone` their
  IANA time zone (spec 10). The server decides both. `search` is the path
  of a page that finds items by text (spec 10.5).
  """
  @type t :: %__MODULE__{
          halyard: String.t(),
          title: String.t(),
          home: String.t(),
          nav: [Halyard.NavItem.t()],
          regions: [Halyard.Region.t()],
          lang: String.t(),
          time_zone: String.t(),
          search: String.t()
        }
end
