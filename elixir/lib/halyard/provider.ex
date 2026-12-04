defmodule Halyard.Provider do
  @moduledoc """
  The behaviour an application implements to serve pages with
  `Halyard.Plug`.

  Each callback gets the `Plug.Conn` of the request, so it can read the
  user's token (see `Halyard.Plug.authorization/1`). `caps` are the types
  the client renders (spec 18): a page may hold only those and the
  baseline. Authorize before mapping to types; caps never change which data
  the user sees.

  A callback returns `{:ok, value}` or `{:error, reason}`. The reason
  `:not_found` answers 404 and `:forbidden` answers 403; on a stream both
  send a gone frame. Any other reason, and a raise, answers a generic 500
  and is logged.

  Two reasons apply to streams only. `:static` from `c:topics/2` says the
  page has nothing live: the stream answers 204 No Content. `:reload` from
  `c:page/3` while a stream builds the page sends a reload frame and ends
  the stream; it is logged at debug level, not as a failure.
  """

  @type conn :: Plug.Conn.t()
  @type error :: {:error, :not_found | :forbidden | :static | :reload | term()}

  @doc "Returns the shell."
  @callback shell(conn()) :: {:ok, Halyard.Shell.t()} | error()

  @doc "Returns the page at `path` for the user of the request."
  @callback page(conn(), path :: String.t(), caps :: Halyard.Caps.t()) ::
              {:ok, Halyard.Page.t()} | error()

  @doc """
  Performs a submit. Re-check it with `Halyard.Server.check/2` against
  the page as the server now builds it. A stored outcome without a frame gets
  a page frame of the page after the submit. A refused outcome without a
  frame is sent without one. A stored outcome notifies the hub with its
  `topics`, or wakes every stream when they are empty.
  """
  @callback submit(conn(), Halyard.Submit.t(), caps :: Halyard.Caps.t()) ::
              {:ok, Halyard.Outcome.t()} | error()

  @doc """
  Returns the hub topics of a stream for `path`. The stream is woken only
  by notifications naming one of them, or naming none. Without this
  callback, or with no topics, every notification wakes it. Return
  `{:error, :static}` for a page with nothing live. Keep the list short.
  Topics may travel to other nodes through the hub, so they must not hold
  secrets or personal data.
  """
  @callback topics(conn(), path :: String.t()) :: {:ok, [String.t()]} | error()

  @doc """
  Stores one uploaded file for a `file` input (spec 11.1) and returns its
  upload id. With this callback, `Halyard.Plug` serves `POST /upload`: it
  checks the `Halyard-Upload: 1` header, the media type, the
  `Content-Length` and `c:authorize_upload/1` first, then streams the one
  file part to a temporary file at `path`, removed when this callback
  returns. A provider with this callback must also have
  `c:authorize_upload/1`; `Halyard.Plug.init/1` raises otherwise.
  The id must be random with at least 128 bits, bound to the user and
  expire when no submit used it within an hour; `Halyard.UploadTokens`
  does all three. `name` and `content_type` come from the client and are
  not to be trusted. Return `{:error, :forbidden}` (403), `:too_large`
  (413), `:too_many` (429) or `:refused` (400) to refuse. When it refuses
  after it stored the file, it deletes the file.
  """
  @callback upload(
              conn(),
              name :: String.t(),
              content_type :: String.t(),
              path :: Path.t(),
              size :: non_neg_integer()
            ) :: {:ok, String.t()} | error()

  @doc """
  Authorizes an upload before any of the request body is read (spec 11.1,
  15). `Halyard.Plug` calls it after the header, media type and
  `Content-Length` checks and before it parses the body, so a user who may
  not upload cannot make the server parse and store a large body. Do not
  read the body. Return `{:error, :forbidden}` (403) or
  `{:error, :too_many}` (429), for example after
  `Halyard.UploadTokens.room/2`. Required with `c:upload/5`.
  """
  @callback authorize_upload(conn()) :: :ok | error()

  @optional_callbacks topics: 2, upload: 5, authorize_upload: 1
end
