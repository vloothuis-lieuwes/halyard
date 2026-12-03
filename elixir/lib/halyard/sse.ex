defmodule Halyard.SSE do
  @moduledoc """
  The event stream of spec 11. `new/0` and `feed/2` parse frames from
  chunks as they arrive. Lines may end in CR, LF or CRLF, also when a
  chunk ends between CR and LF. `encode/1` writes one frame event.
  """

  alias Halyard.Frame

  defstruct line: "", last_cr: false, event: "", data: []

  @opaque t :: %__MODULE__{}

  @doc "Returns a parser at the start of a stream."
  @spec new() :: t()
  def new, do: %__MODULE__{}

  @doc """
  Feeds a chunk. Returns the frames it completes and the parser for the
  next chunk, or `{:error, reason}` for a frame that is not valid JSON.
  An unterminated last event is never returned.
  """
  @spec feed(t(), binary()) :: {:ok, [Frame.t()], t()} | {:error, term()}
  def feed(%__MODULE__{} = s, chunk) when is_binary(chunk), do: bytes(chunk, s, [])

  defp bytes(<<>>, s, acc), do: {:ok, Enum.reverse(acc), s}

  defp bytes(<<?\n, rest::binary>>, %{last_cr: true} = s, acc),
    do: bytes(rest, %{s | last_cr: false}, acc)

  defp bytes(<<c, rest::binary>>, s, acc) when c in [?\r, ?\n] do
    case line(%{s | line: "", last_cr: c == ?\r}, s.line, acc) do
      {:ok, s, acc} -> bytes(rest, s, acc)
      err -> err
    end
  end

  defp bytes(rest, s, acc) do
    {text, rest} = split_line(rest)
    bytes(rest, %{s | line: s.line <> text, last_cr: false}, acc)
  end

  defp split_line(bin) do
    case :binary.match(bin, ["\r", "\n"]) do
      {i, _} -> {binary_part(bin, 0, i), binary_part(bin, i, byte_size(bin) - i)}
      :nomatch -> {bin, ""}
    end
  end

  defp line(s, "", acc) do
    s2 = %{s | event: "", data: []}

    with "frame" <- s.event,
         [_ | _] <- s.data,
         joined when joined != "" <- s.data |> Enum.reverse() |> Enum.join("\n") do
      case Halyard.decode(Frame, joined) do
        {:ok, f} -> {:ok, s2, [f | acc]}
        {:error, e} -> {:error, {:bad_frame, e}}
      end
    else
      _ -> {:ok, s2, acc}
    end
  end

  defp line(s, ":" <> _, acc), do: {:ok, s, acc}

  defp line(s, l, acc) do
    {name, value} =
      case String.split(l, ":", parts: 2) do
        [name, " " <> value] -> {name, value}
        [name, value] -> {name, value}
        [name] -> {name, ""}
      end

    case name do
      "event" -> {:ok, %{s | event: value}, acc}
      "data" -> {:ok, %{s | data: [value | s.data]}, acc}
      _ -> {:ok, s, acc}
    end
  end

  @typedoc "What a client does with the status of a stream request."
  @type answer :: :frames | :static | :gone | :retry

  @doc """
  Returns what a client does with `status`, the HTTP status of a stream
  request (spec 11): read frames on 200; on 204 stop streaming without
  retrying, because the page has no live updates; on 403, 404 or 410 treat
  the page as gone; otherwise retry after a backoff.
  """
  @spec stream_status(integer()) :: answer()
  def stream_status(200), do: :frames
  def stream_status(204), do: :static
  def stream_status(status) when status in [403, 404, 410], do: :gone
  def stream_status(_status), do: :retry

  @doc "Returns one frame as an event."
  @spec encode(Frame.t()) :: iodata()
  def encode(%Frame{} = f), do: ["event: frame\ndata: ", JSON.encode!(f), "\n\n"]
end
