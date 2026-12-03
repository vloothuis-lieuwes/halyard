defmodule Halyard.Manifest.Expr do
  @moduledoc """
  A fallback expression (manifest.md 6.2). Exactly one of `value`, `from`,
  `template`, `each` and `object` is set. `value` and `else` are
  `:absent` when not given; JSON `null` is a value. The other members are
  nil when not given.
  """

  alias Halyard.DecodeError

  defstruct value: :absent,
            from: nil,
            map: nil,
            else: :absent,
            template: nil,
            each: nil,
            to: nil,
            object: nil

  @type t :: %__MODULE__{
          value: term(),
          from: String.t() | nil,
          map: map() | nil,
          else: term(),
          template: String.t() | nil,
          each: String.t() | nil,
          to: t() | nil,
          object: %{optional(String.t()) => t() | nil} | nil
        }

  @members ~w(value from map else template each to object)

  @doc "Reads an expression from a decoded JSON object. Unknown members are errors."
  @spec from_map(term()) :: {:ok, t()} | {:error, DecodeError.t()}
  def from_map(v) when is_map(v) and not is_struct(v) do
    with :ok <- Halyard.Manifest.Fallback.known(v, @members),
         {:ok, from} <- string(v, "from"),
         {:ok, map} <- raw_map(v, "map"),
         {:ok, template} <- string(v, "template"),
         {:ok, each} <- string(v, "each"),
         {:ok, to} <- sub(v, "to"),
         {:ok, object} <- object(v) do
      {:ok,
       %__MODULE__{
         value: Map.get(v, "value", :absent),
         from: from,
         map: map,
         else: Map.get(v, "else", :absent),
         template: template,
         each: each,
         to: to,
         object: object
       }}
    end
  end

  def from_map(_), do: {:error, %DecodeError{path: ""}}

  defp string(v, name) do
    case Map.get(v, name) do
      nil -> {:ok, nil}
      s when is_binary(s) -> {:ok, s}
      _ -> {:error, %DecodeError{path: "/" <> name}}
    end
  end

  defp raw_map(v, name) do
    case Map.get(v, name) do
      nil -> {:ok, nil}
      m when is_map(m) and not is_struct(m) -> {:ok, m}
      _ -> {:error, %DecodeError{path: "/" <> name}}
    end
  end

  defp sub(v, name) do
    case Map.get(v, name) do
      nil -> {:ok, nil}
      x -> x |> from_map() |> Halyard.Manifest.Fallback.prefix("/" <> name)
    end
  end

  defp object(v) do
    case Map.get(v, "object") do
      nil ->
        {:ok, nil}

      m when is_map(m) and not is_struct(m) ->
        Halyard.Manifest.Fallback.expr_map(m) |> Halyard.Manifest.Fallback.prefix("/object")

      _ ->
        {:error, %DecodeError{path: "/object"}}
    end
  end

  @doc "Returns the expression as JSON values."
  @spec to_map(t()) :: map()
  def to_map(%__MODULE__{} = e), do: Map.new(pairs(e))

  @doc false
  def pairs(%__MODULE__{} = e) do
    [
      {"value", e.value, e.value != :absent},
      {"from", e.from, e.from != nil},
      {"map", e.map, e.map != nil},
      {"else", e.else, e.else != :absent},
      {"template", e.template, e.template != nil},
      {"each", e.each, e.each != nil},
      {"to", e.to && to_map(e.to), e.to != nil},
      {"object", e.object && Map.new(e.object, fn {k, x} -> {k, x && to_map(x)} end),
       e.object != nil}
    ]
    |> for_out()
  end

  defp for_out(list), do: for({k, v, true} <- list, do: {k, v})

  defimpl JSON.Encoder do
    def encode(e, encoder), do: Halyard.Manifest.Fallback.encode_pairs(@for.pairs(e), encoder)
  end

  @doc """
  Evaluates the expression against `input` (manifest.md 6.2). Returns
  `{:ok, value}`, or `:none` when it gives nothing.
  """
  @spec eval(t(), term()) :: {:ok, term()} | :none
  def eval(%__MODULE__{value: v}, _input) when v != :absent, do: {:ok, v}

  def eval(%__MODULE__{from: p, map: nil}, input) when is_binary(p), do: resolve(input, p)

  def eval(%__MODULE__{from: p} = e, input) when is_binary(p) do
    with {:ok, s} when is_binary(s) <- resolve(input, p),
         {:ok, x} <- Map.fetch(e.map, s) do
      {:ok, x}
    else
      _ -> if e.else != :absent, do: {:ok, e.else}, else: :none
    end
  end

  def eval(%__MODULE__{template: t}, input) when is_binary(t) do
    {_, s} = template(t, input)
    {:ok, s}
  end

  def eval(%__MODULE__{each: p, to: to}, input) when is_binary(p) do
    case resolve(input, p) do
      {:ok, items} when is_list(items) and to != nil ->
        {:ok, for(x <- items, {:ok, y} <- [eval(to, x)], do: y)}

      _ ->
        :none
    end
  end

  def eval(%__MODULE__{object: o}, input) when is_map(o) do
    {:ok, for({k, e} <- o, e != nil, {:ok, x} <- [eval(e, input)], into: %{}, do: {k, x})}
  end

  def eval(%__MODULE__{}, _input), do: :none

  @doc """
  Returns the value at JSON pointer `ptr` (RFC 6901) in `v`, or `:none`
  when the pointer is malformed or does not resolve. An array index is a
  decimal without leading zeros; `-` never resolves.
  """
  @spec resolve(term(), String.t()) :: {:ok, term()} | :none
  def resolve(v, ""), do: {:ok, v}

  def resolve(v, "/" <> rest) do
    rest
    |> String.split("/")
    |> Enum.reduce_while({:ok, v}, fn tok, {:ok, v} ->
      with {:ok, tok} <- unescape(tok),
           {:ok, x} <- step(v, tok) do
        {:cont, {:ok, x}}
      else
        _ -> {:halt, :none}
      end
    end)
  end

  def resolve(_v, _ptr), do: :none

  defp step(v, tok) when is_map(v) and not is_struct(v), do: Map.fetch(v, tok)

  defp step(v, tok) when is_list(v) do
    with {:ok, i} <- index(tok),
         true <- i < length(v),
         do: {:ok, Enum.at(v, i)},
         else: (_ -> :error)
  end

  defp step(_v, _tok), do: :error

  defp index(tok) do
    if tok != "" and byte_size(tok) <= 9 and tok =~ ~r/\A[0-9]+\z/ and
         (byte_size(tok) == 1 or not String.starts_with?(tok, "0")),
       do: {:ok, String.to_integer(tok)},
       else: :error
  end

  @doc false
  def unescape(tok), do: unescape(tok, [])

  defp unescape(<<>>, acc), do: {:ok, acc |> Enum.reverse() |> IO.iodata_to_binary()}
  defp unescape(<<"~0", rest::binary>>, acc), do: unescape(rest, [?~ | acc])
  defp unescape(<<"~1", rest::binary>>, acc), do: unescape(rest, [?/ | acc])
  defp unescape(<<"~", _::binary>>, _acc), do: :error
  defp unescape(<<c, rest::binary>>, acc), do: unescape(rest, [c | acc])

  @doc "Reports whether `p` is a well-formed JSON pointer (manifest.md 6.2)."
  @spec pointer?(String.t()) :: boolean()
  def pointer?(""), do: true

  def pointer?("/" <> rest),
    do: rest |> String.split("/") |> Enum.all?(&(unescape(&1) != :error))

  def pointer?(_), do: false

  @doc """
  Fills template `t` from `input` (manifest.md 6.2). Returns `{:ok, text}`,
  or `{:error, partial}` when `t` has an unmatched brace.
  """
  @spec template(String.t(), term()) :: {:ok | :error, String.t()}
  def template(t, input), do: fill(t, input, [])

  defp fill(<<>>, _input, acc), do: {:ok, IO.iodata_to_binary(acc)}
  defp fill(<<"{{", rest::binary>>, input, acc), do: fill(rest, input, [acc, ?{])
  defp fill(<<"}}", rest::binary>>, input, acc), do: fill(rest, input, [acc, ?}])

  defp fill(<<"{", rest::binary>>, input, acc) do
    case :binary.split(rest, "}") do
      [ptr, rest] ->
        v =
          case resolve(input, ptr) do
            {:ok, v} -> v
            :none -> nil
          end

        fill(rest, input, [acc, text(v)])

      [_] ->
        {:error, IO.iodata_to_binary(acc)}
    end
  end

  defp fill(<<"}", _::binary>>, _input, acc), do: {:error, IO.iodata_to_binary(acc)}
  defp fill(<<c, rest::binary>>, input, acc), do: fill(rest, input, [acc, c])

  @doc """
  Checks template `t` without filling it. Returns the problems in order:
  `{:pointer, p}` for each bad pointer, then `:unclosed` or `:lone` for
  the first unmatched brace.
  """
  @spec check_template(String.t()) :: [{:pointer, String.t()} | :unclosed | :lone]
  def check_template(t), do: check(t, [])

  defp check(<<>>, acc), do: Enum.reverse(acc)
  defp check(<<"{{", rest::binary>>, acc), do: check(rest, acc)
  defp check(<<"}}", rest::binary>>, acc), do: check(rest, acc)

  defp check(<<"{", rest::binary>>, acc) do
    case :binary.split(rest, "}") do
      [ptr, rest] -> check(rest, if(pointer?(ptr), do: acc, else: [{:pointer, ptr} | acc]))
      [_] -> Enum.reverse([:unclosed | acc])
    end
  end

  defp check(<<"}", _::binary>>, acc), do: Enum.reverse([:lone | acc])
  defp check(<<_, rest::binary>>, acc), do: check(rest, acc)

  @doc """
  The text of `v` in a template: a string as is, a number as ECMAScript
  Number::toString writes it, a boolean as `true` or `false`, and anything
  else as the empty string.
  """
  @spec text(term()) :: String.t()
  def text(v) when is_binary(v), do: v
  def text(true), do: "true"
  def text(false), do: "false"

  # An integer at or above 1e21 is written in exponent form, as a JSON
  # number of that size is in Go and ECMAScript.
  def text(v) when is_integer(v) and abs(v) < 1_000_000_000_000_000_000_000,
    do: Integer.to_string(v)

  def text(v) when is_integer(v), do: number(v * 1.0)
  def text(v) when is_float(v), do: number(v)
  def text(_), do: ""

  defp number(f) when f == 0, do: "0"
  defp number(f) when f < 0, do: "-" <> number(-f)

  defp number(f) do
    {digits, n} = f |> :erlang.float_to_binary([:short]) |> digits()
    k = byte_size(digits)

    cond do
      k <= n and n <= 21 ->
        digits <> String.duplicate("0", n - k)

      0 < n and n <= 21 ->
        binary_part(digits, 0, n) <> "." <> binary_part(digits, n, k - n)

      -6 < n and n <= 0 ->
        "0." <> String.duplicate("0", -n) <> digits

      true ->
        e = n - 1
        sign = if e < 0, do: "-", else: "+"
        <<d, rest::binary>> = digits
        mantissa = if rest == "", do: <<d>>, else: <<d, ?., rest::binary>>
        mantissa <> "e" <> sign <> Integer.to_string(abs(e))
    end
  end

  # The shortest digits of a positive float without leading or trailing
  # zeros, and n such that the value is 0.digits * 10^n.
  defp digits(s) do
    {mantissa, exp} =
      case String.split(s, "e") do
        [m, e] -> {m, String.to_integer(e)}
        [m] -> {m, 0}
      end

    [int, frac] = String.split(mantissa, ".")
    all = int <> frac
    n = byte_size(int) + exp
    trimmed = String.trim_leading(all, "0")
    n = n - (byte_size(all) - byte_size(trimmed))
    {String.trim_trailing(trimmed, "0"), n}
  end
end

defmodule Halyard.Manifest.Fallback do
  @moduledoc """
  One entry of a type's `fallback` list (manifest.md 6.1): the target type,
  an optional label expression and the target props as expressions.
  """

  alias Halyard.DecodeError
  alias Halyard.Manifest.Expr

  defstruct to: "", label: nil, props: %{}, doc: ""

  @type t :: %__MODULE__{
          to: String.t(),
          label: Expr.t() | nil,
          props: %{optional(String.t()) => Expr.t() | nil},
          doc: String.t()
        }

  @members ~w(to label props doc)

  @doc "Reads an entry from a decoded JSON object. Unknown members are errors."
  @spec from_map(term()) :: {:ok, t()} | {:error, DecodeError.t()}
  def from_map(v) when is_map(v) and not is_struct(v) do
    with :ok <- known(v, @members),
         {:ok, to} <- string(v, "to"),
         {:ok, doc} <- string(v, "doc"),
         {:ok, label} <- label(v),
         {:ok, props} <- props(v) do
      {:ok, %__MODULE__{to: to, label: label, props: props, doc: doc}}
    end
  end

  def from_map(_), do: {:error, %DecodeError{path: ""}}

  defp string(v, name) do
    case Map.get(v, name) do
      nil -> {:ok, ""}
      s when is_binary(s) -> {:ok, s}
      _ -> {:error, %DecodeError{path: "/" <> name}}
    end
  end

  defp label(v) do
    case Map.get(v, "label") do
      nil -> {:ok, nil}
      x -> x |> Expr.from_map() |> prefix("/label")
    end
  end

  defp props(v) do
    case Map.get(v, "props") do
      nil -> {:ok, %{}}
      m when is_map(m) and not is_struct(m) -> m |> expr_map() |> prefix("/props")
      _ -> {:error, %DecodeError{path: "/props"}}
    end
  end

  @doc false
  def known(v, members) do
    case v |> Map.keys() |> Enum.sort() |> Enum.find(&(&1 not in members)) do
      nil -> :ok
      name -> {:error, %DecodeError{path: "/" <> Halyard.Wire.escape(to_string(name))}}
    end
  end

  @doc false
  def expr_map(m) do
    m
    |> Enum.sort_by(&elem(&1, 0))
    |> Enum.reduce_while({:ok, %{}}, fn
      {k, nil}, {:ok, acc} ->
        {:cont, {:ok, Map.put(acc, k, nil)}}

      {k, x}, {:ok, acc} ->
        case x |> Expr.from_map() |> prefix("/" <> Halyard.Wire.escape(k)) do
          {:ok, e} -> {:cont, {:ok, Map.put(acc, k, e)}}
          err -> {:halt, err}
        end
    end)
  end

  @doc false
  def prefix({:error, %DecodeError{path: p}}, at), do: {:error, %DecodeError{path: at <> p}}
  def prefix(ok, _at), do: ok

  @doc "Returns the entry as JSON values, leaving out empty optional members."
  @spec to_map(t()) :: map()
  def to_map(%__MODULE__{} = f) do
    f
    |> pairs()
    |> Map.new(fn
      {"label", e} -> {"label", Expr.to_map(e)}
      {"props", ps} -> {"props", Map.new(ps, fn {k, e} -> {k, e && Expr.to_map(e)} end)}
      pair -> pair
    end)
  end

  @doc false
  def pairs(%__MODULE__{} = f) do
    for {k, v, keep} <- [
          {"to", f.to, true},
          {"label", f.label, f.label != nil},
          {"props", f.props, f.props != %{}},
          {"doc", f.doc, f.doc != ""}
        ],
        keep,
        do: {k, v}
  end

  @doc false
  # Writes the members in the given order, as Go writes struct fields.
  def encode_pairs(pairs, encoder) do
    members = for {k, v} <- pairs, do: [encoder.(k, encoder), ?:, encoder.(v, encoder)]
    [?{, Enum.intersperse(members, ?,), ?}]
  end

  defimpl JSON.Encoder do
    def encode(f, encoder), do: Halyard.Manifest.Fallback.encode_pairs(@for.pairs(f), encoder)
  end

  @doc """
  Evaluates an entry's expressions on an item (manifest.md 6.3 steps 2
  and 4). `input` is `%{"label" => effective label, "props" => decoded
  props}`. Returns the label and the raw props, or `:error` when the label
  expression gives a value that is not a string. A label expression that
  gives nothing keeps the input label.
  """
  @spec eval_step(t(), map()) :: {:ok, String.t(), map()} | :error
  def eval_step(%__MODULE__{} = f, input) do
    props =
      for {m, e} <- f.props, e != nil, {:ok, v} <- [Expr.eval(e, input)], into: %{}, do: {m, v}

    label = Map.get(input, "label", "")

    case f.label && Expr.eval(f.label, input) do
      {:ok, l} when is_binary(l) -> {:ok, l, props}
      {:ok, _} -> :error
      _ -> {:ok, label, props}
    end
  end
end
