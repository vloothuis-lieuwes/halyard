defmodule Halyard.Manifest.Member do
  @moduledoc """
  One prop of a type or one member of a struct (manifest.md 2.4). `default`
  is `:absent` when the manifest gives none. `values` is nil when absent.
  """
  use Halyard.Wire,
    strict: true,
    fields: [
      type: {"type", :string, :always},
      role: {"role", :string, :omitempty},
      default: {"default", :raw, :omitempty},
      values: {"values", {:nil_list, :string}, :omitempty},
      doc: {"doc", :string, :omitempty}
    ]

  @type t :: %__MODULE__{
          type: String.t(),
          role: String.t(),
          default: term(),
          values: [String.t()] | nil,
          doc: String.t()
        }

  @doc "Reports whether the member is core: required, without a default."
  @spec core?(t()) :: boolean()
  def core?(%__MODULE__{role: role}), do: role == "core"
end

defmodule Halyard.Manifest.Struct do
  @moduledoc "A named record type (manifest.md 2.3)."
  use Halyard.Wire,
    strict: true,
    fields: [
      doc: {"doc", :string, :omitempty},
      members: {"members", {:map, {:struct, Halyard.Manifest.Member}}, :omitempty},
      reserved: {"reserved", {:list, :string}, :omitempty}
    ]

  @type t :: %__MODULE__{
          doc: String.t(),
          members: %{optional(String.t()) => Halyard.Manifest.Member.t() | nil},
          reserved: [String.t()]
        }
end

defmodule Halyard.Manifest.Type do
  @moduledoc """
  A block type, markup kind, link kind, lens, decoration, action kind or
  region type (manifest.md 2.2).
  `applies_to` is for decorations only; nil means every block and markup.
  `fallback` is for block types, markup kinds, link kinds and region types only
  (manifest.md 6); nil when absent.
  """
  use Halyard.Wire,
    strict: true,
    fields: [
      doc: {"doc", :string, :omitempty},
      props: {"props", {:map, {:struct, Halyard.Manifest.Member}}, :omitempty},
      reserved: {"reserved", {:list, :string}, :omitempty},
      blocks: {"blocks", {:list, :string}, :omitempty},
      markup: {"markup", {:list, :string}, :omitempty},
      links: {"links", {:list, :string}, :omitempty},
      applies_to: {"appliesTo", {:nil_list, :string}, :omitempty},
      fallback: {"fallback", {:nil_list, {:struct, Halyard.Manifest.Fallback}}, :omitempty}
    ]

  @type t :: %__MODULE__{
          doc: String.t(),
          props: %{optional(String.t()) => Halyard.Manifest.Member.t() | nil},
          reserved: [String.t()],
          blocks: [String.t()],
          markup: [String.t()],
          links: [String.t()],
          applies_to: [String.t()] | nil,
          fallback: [Halyard.Manifest.Fallback.t() | nil] | nil
        }

  @doc "Reports whether decoration `t` applies to an item of kind `kind` (`:block` or `:markup`) and type `typ`."
  @spec applies?(t(), Halyard.Manifest.kind(), String.t()) :: boolean()
  def applies?(%__MODULE__{}, kind, _typ) when kind not in [:block, :markup], do: false
  def applies?(%__MODULE__{applies_to: nil}, _kind, _typ), do: true

  def applies?(%__MODULE__{applies_to: targets}, kind, typ) do
    c = Halyard.TypeName.canonical(typ)
    k = Atom.to_string(kind)
    Enum.any?(targets, &(&1 == k or Halyard.TypeName.canonical(&1) == c))
  end
end

defmodule Halyard.Manifest.Problem do
  @moduledoc "One finding of tolerant decoding (manifest.md 4.1). `path` is a JSON pointer into the props."
  use Halyard.Wire, fields: [path: {"path", :string, :always}, code: {"code", :string, :always}]
  @type t :: %__MODULE__{path: String.t(), code: String.t()}
end

defmodule Halyard.Manifest.Result do
  @moduledoc """
  The outcome of decoding props (manifest.md 4.1). `value` has every
  declared member, with defaults for missing or bad optional members.
  `ok` is false when a core member is missing or bad.
  """
  defstruct value: %{}, problems: [], ok: true

  @type t :: %__MODULE__{value: map(), problems: [Halyard.Manifest.Problem.t()], ok: boolean()}

  defimpl JSON.Encoder do
    def encode(r, encoder),
      do: encoder.(%{"value" => r.value, "problems" => r.problems, "ok" => r.ok}, encoder)
  end
end

defmodule Halyard.Manifest do
  @moduledoc """
  Vocabulary manifests (`spec/manifest.md`): parsing and validation, and
  tolerant decoding of props.
  """
  use Halyard.Wire,
    strict: true,
    fields: [
      halyard_manifest: {"halyardManifest", :int, :always},
      vocabulary: {"vocabulary", :string, :always},
      doc: {"doc", :string, :omitempty},
      structs: {"structs", {:map, {:struct, Halyard.Manifest.Struct}}, :omitempty},
      blocks: {"blocks", {:map, {:struct, Halyard.Manifest.Type}}, :omitempty},
      markup: {"markup", {:map, {:struct, Halyard.Manifest.Type}}, :omitempty},
      links: {"links", {:map, {:struct, Halyard.Manifest.Type}}, :omitempty},
      lenses: {"lenses", {:map, {:struct, Halyard.Manifest.Type}}, :omitempty},
      decorations: {"decorations", {:map, {:struct, Halyard.Manifest.Type}}, :omitempty},
      actions: {"actions", {:map, {:struct, Halyard.Manifest.Type}}, :omitempty},
      regions: {"regions", {:map, {:struct, Halyard.Manifest.Type}}, :omitempty}
    ]

  alias Halyard.Manifest.{Decoder, Validator}

  @type kind :: :block | :markup | :link | :lens | :decoration | :action | :region
  @type types :: %{optional(String.t()) => Halyard.Manifest.Type.t() | nil}
  @type t :: %__MODULE__{
          halyard_manifest: integer(),
          vocabulary: String.t(),
          doc: String.t(),
          structs: %{optional(String.t()) => Halyard.Manifest.Struct.t() | nil},
          blocks: types(),
          markup: types(),
          links: types(),
          lenses: types(),
          decorations: types(),
          actions: types(),
          regions: types()
        }

  @kinds [:block, :markup, :link, :lens, :decoration, :action, :region]
  @kind_names Map.new(@kinds, &{Atom.to_string(&1), &1})

  @doc "The manifest format this package reads."
  def format_version, do: 1

  @doc "The name of the baseline vocabulary."
  def baseline_vocabulary, do: "halyard"

  @doc "Every kind, in catalog order."
  @spec kinds() :: [kind()]
  def kinds, do: @kinds

  @doc "Turns a kind name from input into its atom, without creating atoms."
  @spec kind(String.t() | kind()) :: {:ok, kind()} | :error
  def kind(k) when k in @kinds, do: {:ok, k}
  def kind(k) when is_binary(k), do: Map.fetch(@kind_names, k)
  def kind(_), do: :error

  @doc """
  Reads and validates a manifest from JSON text or a decoded map. Unknown
  members are errors. The error message lists every problem, one per line.
  """
  @spec parse(binary() | map()) :: {:ok, t()} | {:error, String.t()}
  def parse(data) when is_binary(data) do
    case JSON.decode(data) do
      {:ok, v} -> parse_value(v)
      {:error, _} -> {:error, "manifest: bad JSON"}
    end
  end

  def parse(map), do: parse_value(map)

  # A decoded JSON string is not decoded again.
  defp parse_value(map) do
    case from_map(map) do
      {:ok, m} ->
        case validate(m) do
          :ok -> {:ok, m}
          err -> err
        end

      {:error, e} ->
        {:error, "manifest: " <> Exception.message(e)}
    end
  end

  @doc "Like `parse/1`, but raises `ArgumentError`. For generated code."
  @spec parse!(binary() | map()) :: t()
  def parse!(data) do
    case parse(data) do
      {:ok, m} -> m
      {:error, msg} -> raise ArgumentError, msg
    end
  end

  @doc false
  # The validation problems with hints, for Halyard.Vocabulary.
  def problems(%__MODULE__{} = m), do: Validator.problems(m)

  @doc "Checks the rules of manifest.md section 2."
  @spec validate(t()) :: :ok | {:error, String.t()}
  def validate(%__MODULE__{} = m) do
    case Validator.errors(m) do
      [] -> :ok
      errs -> {:error, Enum.join(errs, "\n")}
    end
  end

  @doc "Returns the types of one kind."
  @spec types_of(t(), kind()) :: types()
  def types_of(m, :block), do: m.blocks
  def types_of(m, :markup), do: m.markup
  def types_of(m, :link), do: m.links
  def types_of(m, :lens), do: m.lenses
  def types_of(m, :decoration), do: m.decorations
  def types_of(m, :action), do: m.actions
  def types_of(m, :region), do: m.regions

  @doc "Returns the type of kind `kind` named `name`, in any type-name form."
  @spec type(t(), kind(), String.t()) :: {:ok, Halyard.Manifest.Type.t()} | :error
  def type(m, kind, name) do
    case Map.fetch(types_of(m, kind), Halyard.TypeName.canonical(name)) do
      {:ok, %Halyard.Manifest.Type{} = t} -> {:ok, t}
      _ -> :error
    end
  end

  @doc "Returns every type of the manifest in catalog order, as `{kind, name}`."
  @spec names(t()) :: [{kind(), String.t()}]
  def names(m) do
    for k <- @kinds, name <- m |> types_of(k) |> Map.keys() |> Enum.sort(), do: {k, name}
  end

  @doc """
  Returns the struct a struct base names and its qualified name
  `vocabulary.name`. `halyard.<name>` names a struct of the baseline.
  """
  @spec struct_def(t(), String.t()) :: {:ok, Halyard.Manifest.Struct.t(), String.t()} | :error
  def struct_def(m, base) do
    {src, name} =
      case base do
        "halyard." <> rest when m.vocabulary != "halyard" -> {Halyard.Baseline.manifest(), rest}
        "halyard." <> rest -> {m, rest}
        _ -> {m, base}
      end

    case Map.fetch(src.structs, name) do
      {:ok, %Halyard.Manifest.Struct{} = s} -> {:ok, s, src.vocabulary <> "." <> name}
      _ -> :error
    end
  end

  @doc """
  Decodes props against the type of kind `kind` named `name` (manifest.md 4).
  Returns `:error` when the manifest has no such type.
  """
  @spec decode(t(), kind(), String.t(), term()) :: {:ok, Halyard.Manifest.Result.t()} | :error
  def decode(m, kind, name, props) do
    with {:ok, t} <- type(m, kind, name) do
      {:ok, Decoder.decode(m, t.props, props)}
    end
  end
end
