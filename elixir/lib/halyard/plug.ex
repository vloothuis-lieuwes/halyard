if Code.ensure_loaded?(Plug) do
  defmodule Halyard.Plug do
    @moduledoc """
    The HTTP binding (spec 11) as a Plug. Mount it under a base path:

        forward "/halyard", to: Halyard.Plug, init_opts: [provider: MyApp.Pages]

    Options:

    - `:provider` (required): a module that implements `Halyard.Provider`.
    - `:catalog`: the `Halyard.Catalog` served at `/catalog` and
      `/manifests` and used by `:validate`. Default: the baseline only.
    - `:hub`: a hub that wakes streams: the name of a local `Halyard.Hub`,
      or `{adapter, arg}` such as `{Halyard.Hub.PubSub, MyApp.PubSub}`
      for a cluster. Without it, streams send the first frame and then only
      heartbeats.
    - `:heartbeat`: the interval of stream comments in milliseconds.
      Default: 15000.
    - `:max_body`: the most bytes of a submit body. Default: 1 MiB.
    - `:max_upload`: the most bytes of an uploaded file, for a provider
      with `c:Halyard.Provider.upload/5`. Default: 10 MiB. A request whose
      `Content-Length` is over it (plus 1 MiB for the form) is refused
      before the body is read. The plug calls
      `c:Halyard.Provider.authorize_upload/1` before it reads the body. A
      provider with `upload/5` must have it; init/1 raises without it.
    - `:validate`: check every page and frame against the catalog and the
      request's caps. A failure is logged and answered with a generic 500.
      For development and tests. It also makes every type fallback problem
      an error (manifest.md 6.4).
    - `:fallbacks`: code fallbacks, a list of `{from, to, fun}` that replace
      the expressions of declared fallback steps (manifest.md 6.6). `fun`
      gets the `Plug.Conn` and a `Halyard.Fallback.Item`. See
      `Halyard.Fallback`. `init/1` raises when a step is not declared.
    - `:caps_store`: the name of a started `Halyard.Caps.Store` that resolves
      caps tokens and answers `POST {base}/caps` (spec 18.2.2). Default:
      `Halyard.Caps.Store.Default`, which the `:halyard` application starts
      in mode `:open`, so every client works without configuration (spec
      18.2.3). `nil`: the plug stores nothing, as a store in mode
      `:closed`.
    - `:caps_profiles`: pinned profiles of this plug, as lists of names.
      The plug checks them before the store. The empty profile is always
      pinned.

    The plug applies the type fallback (manifest.md 6) to every page the
    provider returns and to the frame of an outcome, and then the caps
    fallback (`Halyard.CapsFallback`). It logs each type fallback problem
    with the item id, the step and a reason, never values.

    The plug reads the submit body itself. Mount it before `Plug.Parsers`,
    or on a path the parsers skip. When a parser has read the body already,
    the plug uses `conn.body_params`.
    """

    @behaviour Plug

    import Plug.Conn
    require Logger

    alias Halyard.{Caps, Catalog, Frame, Frames, Outcome, Page, Problem, Server, Submit, TypeName}

    @bad_caps %Problem{code: "invalid", detail: "Malformed caps."}
    @caps_unknown %Problem{code: "caps-unknown", detail: "Unknown caps token."}
    @max_path Halyard.Query.max_path()
    @long_path %Problem{code: "invalid", detail: "Path too long."}
    @bad_submit %Problem{code: "invalid", detail: "Malformed submit."}
    @bad_type %Problem{code: "invalid", detail: "Submit needs application/json."}
    @not_found %Problem{code: "not_found", detail: "No such page."}
    @forbidden %Problem{code: "forbidden", detail: "You do not have access to this page."}
    @failed %Problem{code: "unavailable", detail: "The server failed."}

    @routes %{
      ["shell"] => {"GET", :shell},
      ["catalog"] => {"GET", :catalog},
      ["manifests"] => {"GET", :manifests},
      ["page"] => {"GET", :page},
      ["submit"] => {"POST", :submit},
      ["stream"] => {"GET", :stream},
      ["upload"] => {"POST", :upload},
      ["caps"] => {"POST", :caps}
    }

    @impl true
    def init(opts) do
      provider =
        Keyword.get(opts, :provider) || raise ArgumentError, "Halyard.Plug: :provider is required"

      unless is_atom(provider) and Code.ensure_loaded?(provider) do
        raise ArgumentError, "Halyard.Plug: provider #{inspect(provider)} is not a module"
      end

      catalog = Keyword.get(opts, :catalog) || Catalog.baseline()
      fallbacks = Keyword.get(opts, :fallbacks, [])
      validate = Keyword.get(opts, :validate, false)

      case Halyard.Fallback.check(catalog, fallbacks) do
        :ok -> :ok
        {:error, msg} -> raise ArgumentError, "Halyard.Plug: " <> msg
      end

      if function_exported?(provider, :upload, 5) and
           not function_exported?(provider, :authorize_upload, 1) do
        raise ArgumentError,
              "Halyard.Plug: #{inspect(provider)} has upload/5 but no authorize_upload/1 (spec 11.1)"
      end

      hub = Keyword.get(opts, :hub)

      unless hub == nil or Halyard.Hub.valid?(hub) do
        raise ArgumentError,
              "Halyard.Plug: :hub must be the name of a Halyard.Hub or {adapter, arg}, got #{inspect(hub)}"
      end

      %{
        provider: provider,
        catalog: catalog,
        hub: hub,
        heartbeat: Keyword.get(opts, :heartbeat, 15_000),
        max_body: Keyword.get(opts, :max_body, 1_048_576),
        max_upload: Keyword.get(opts, :max_upload, 10_485_760),
        uploads: function_exported?(provider, :upload, 5),
        upload_dir: Keyword.get(opts, :upload_dir),
        validate: validate,
        fallback: [code: fallbacks, strict: validate, report: &report_fallback/1],
        caps_store: Keyword.get(opts, :caps_store, Halyard.Caps.Store.Default),
        caps_profiles: Caps.profiles(Keyword.get(opts, :caps_profiles, [])),
        catalog_json: Catalog.catalog_json(catalog),
        manifests_json: Catalog.manifests_json(catalog)
      }
    end

    @impl true
    def call(conn, o) do
      conn = put_resp_header(conn, "cache-control", "no-store")

      case Map.fetch(@routes, conn.path_info) do
        {:ok, {method, route}}
        when method == conn.method or (method == "GET" and conn.method == "HEAD") ->
          handle(route, conn, o)

        {:ok, {method, _}} ->
          conn
          |> put_resp_header("allow", if(method == "GET", do: "GET, HEAD", else: method))
          |> put_resp_content_type("text/plain")
          |> send_resp(405, "Method Not Allowed\n")

        :error ->
          conn |> put_resp_content_type("text/plain") |> send_resp(404, "404 page not found\n")
      end
    end

    @doc """
    Returns the level of a prefetch, `"intent"` or `"visible"`: a page
    request with `prefetch=` in its query (spec 10.3). Nil otherwise. It is a
    hint from the client for logs, metrics, priority and not extending a
    session. It grants nothing: authorize and build the page as without it.
    """
    @spec prefetch(Plug.Conn.t()) :: String.t() | nil
    def prefetch(%Plug.Conn{path_info: path_info} = conn) do
      params = String.split(conn.query_string, "&")

      if List.last(path_info) == "page" do
        Enum.find(["intent", "visible"], &(("prefetch=" <> &1) in params))
      end
    end

    @doc "Returns the `Authorization` header of the request, or an empty string."
    @spec authorization(Plug.Conn.t()) :: String.t()
    def authorization(conn) do
      case get_req_header(conn, "authorization") do
        [v | _] -> v
        [] -> ""
      end
    end

    defp handle(:upload, conn, %{uploads: false}),
      do: conn |> put_resp_content_type("text/plain") |> send_resp(404, "404 page not found\n")

    defp handle(:upload, conn, o) do
      with :ok <- upload_header(conn),
           :ok <- upload_type(conn),
           :ok <- upload_length(conn, o),
           :ok <- call_provider(o, :authorize_upload, [conn]),
           {:ok, conn, f} <- upload_file(conn, o),
           {:ok, id} when is_binary(id) and id != "" <- provide_upload(conn, o, f) do
        json(conn, 200, %{"id" => id})
      else
        {:error, :bad_upload, detail} ->
          json(conn, 400, %Problem{code: "invalid", detail: detail})

        {:error, :too_large} ->
          json(conn, 413, %Problem{code: "invalid", detail: "The file is too large."})

        {:error, :refused} ->
          json(conn, 400, %Problem{code: "invalid", detail: "The file was refused."})

        {:error, :forbidden} ->
          json(conn, 403, %Problem{code: "forbidden", detail: "You may not upload."})

        {:error, :too_many} ->
          json(conn, 429, %Problem{
            code: "unavailable",
            detail: "Too many uploads wait for a submit."
          })

        err ->
          fail(conn, err)
      end
    end

    defp handle(:caps, conn, o) do
      with :ok <- json_type(conn),
           {:ok, names, conn} <- read_caps(conn) do
        json(conn, 200, %{"caps" => post_caps(o, names)})
      else
        {:error, reason, conn} -> fail(conn, {:error, reason})
        err -> fail(conn, err)
      end
    end

    defp handle(:catalog, conn, o), do: raw(conn, o.catalog_json)
    defp handle(:manifests, conn, o), do: raw(conn, o.manifests_json)

    defp handle(:shell, conn, o) do
      with {:ok, q} <- query(conn),
           {:ok, caps} <- caps(q, o),
           {:ok, shell} <- call_provider(o, :shell, [conn]),
           {:ok, shell} <- Halyard.Fallback.shell(o.catalog, caps, shell, fallback(conn, o)),
           shell = Halyard.CapsFallback.shell(shell, caps),
           :ok <- check(o, &Server.check_shell(&1, caps, shell)) do
        json(conn, 200, shell)
      else
        err -> fail(conn, err)
      end
    end

    defp handle(:page, conn, o) do
      with {:ok, q} <- query(conn),
           {:ok, caps} <- caps(q, o),
           {:ok, path} <- path(q),
           {:ok, %Page{} = p} <- build(conn, o, path, caps),
           :ok <- check(o, &(Server.check_page(&1, caps, p) ++ menu_problems(conn, o, p))) do
        json(conn, 200, p)
      else
        err -> fail(conn, err)
      end
    end

    # Every answer after the body is read uses the conn read_body returned.
    # With the conn from before, Bandit thinks the body is unread and reads
    # the next request on a kept-alive connection as the rest of it.
    defp handle(:submit, conn, o) do
      with {:ok, q} <- query(conn),
           {:ok, caps} <- caps(q, o),
           :ok <- json_type(conn) do
        case read_submit(conn, o) do
          {:ok, s, conn} -> submit(conn, o, s, caps)
          {:error, reason, conn} -> fail(conn, {:error, reason})
        end
      else
        err -> fail(conn, err)
      end
    end

    defp handle(:stream, conn, o) do
      with {:ok, q} <- query(conn),
           {:ok, caps} <- caps(q, o),
           {:ok, path} <- path(q),
           position = param(q, "position"),
           {:ok, %Page{} = last} <- first_page(conn, o, path, caps, position),
           :ok <- check(o, &Server.check_page(&1, caps, last)),
           {:ok, topics} <- topics(conn, o, path) do
        # Subscribe inside the try, so a failed subscribe still unsubscribes.
        try do
          case subscribe(o, topics) do
            :ok -> stream(conn, o, path, caps, last, position)
            err -> fail(conn, err)
          end
        after
          stop_stream(o)
        end
      else
        {:reloaded, conn} -> conn
        :static -> send_resp(conn, 204, "")
        err -> fail(conn, err)
      end
    end

    defp submit(conn, o, s, caps) do
      with {:ok, %Outcome{} = out} <- call_provider(o, :submit, [conn, s, caps]),
           :ok <- frame_facts_budget(out.frame),
           {:ok, frame} <- Halyard.Fallback.frame(o.catalog, caps, out.frame, fallback(conn, o)) do
        out = fit_outcome(%{out | frame: frame}, caps)
        out = %{out | notice: Halyard.Notice.of(out) || ""}

        out =
          if out.frame == nil and out.outcome == "stored",
            do: %{out | frame: frame_after(conn, o, s.path, caps)},
            else: out

        if out.outcome == "stored" and o.hub != nil, do: notify(o.hub, out.topics)

        case check(o, &Server.check_frame(&1, caps, out.frame)) do
          :ok -> json(conn, 200, out)
          err -> fail(conn, err)
        end
      else
        err -> fail(conn, err)
      end
    end

    defp first_page(conn, o, path, caps, position) do
      case build(conn, o, path, caps) do
        {:error, :reload} ->
          Logger.debug("halyard stream: reload")
          conn = conn |> put_resp_content_type("text/event-stream", nil) |> send_chunked(200)
          {:reloaded, reload(conn, position)}

        other ->
          other
      end
    end

    defp frame_after(conn, o, path, caps) do
      case build(conn, o, path, caps) do
        {:ok, %Page{} = p} -> %Frame{position: p.position, page: p}
        _ -> %Frame{reload: true}
      end
    end

    defp topics(conn, o, path) do
      topics =
        if function_exported?(o.provider, :topics, 2),
          do: call_provider(o, :topics, [conn, path]),
          else: {:ok, []}

      case topics do
        {:ok, topics} when is_list(topics) -> {:ok, topics}
        {:ok, _} -> {:error, :bad_topics}
        {:error, :static} -> :static
        err -> err
      end
    end

    # The write is stored already, so a failed notify must not fail the submit.
    defp notify(hub, topics) do
      case Halyard.Hub.notify(hub, topics) do
        :ok -> :ok
        err -> Logger.error("halyard notify: #{inspect(err)}")
      end
    rescue
      e -> Logger.error("halyard notify: " <> Exception.message(e))
    end

    defp subscribe(%{hub: nil}, _topics), do: :ok

    defp subscribe(o, topics) do
      Halyard.Hub.subscribe(o.hub, topics)
    rescue
      e -> {:error, {:subscribe, Exception.message(e)}}
    end

    defp stream(conn, o, path, caps, last, position) do
      conn = conn |> put_resp_content_type("text/event-stream", nil) |> send_chunked(200)
      ref = make_ref()
      timer = :timer.send_interval(o.heartbeat, {:halyard_heartbeat, ref})

      try do
        if position == last.position do
          recheck(conn, o, path, caps, last, ref)
        else
          case send_frame(conn, %Frame{position: last.position, page: last}) do
            {:ok, conn} -> recheck(conn, o, path, caps, last, ref)
            {:error, conn} -> conn
          end
        end
      after
        with {:ok, t} <- timer, do: :timer.cancel(t)
        drain({:halyard_heartbeat, ref})
      end
    end

    # Right after subscribing, build the page once more as a wake-up does,
    # so a change made before the subscription is not lost.
    defp recheck(conn, %{hub: nil} = o, path, caps, last, ref),
      do: loop(conn, o, path, caps, last, ref)

    defp recheck(conn, o, path, caps, last, ref), do: wake(conn, o, path, caps, last, ref)

    defp loop(conn, o, path, caps, last, ref) do
      hub = o.hub

      receive do
        {:halyard_heartbeat, ^ref} ->
          case chunk(conn, ": hb\n\n") do
            {:ok, conn} -> loop(conn, o, path, caps, last, ref)
            {:error, _} -> conn
          end

        {Halyard.Hub, ^hub} ->
          drain({Halyard.Hub, hub})
          wake(conn, o, path, caps, last, ref)
      end
    end

    defp wake(conn, o, path, caps, last, ref) do
      case build(conn, o, path, caps) do
        {:error, reason} when reason in [:not_found, :forbidden] ->
          {_, conn} = send_frame(conn, %Frame{position: last.position, gone: gone(reason)})
          conn

        {:error, :reload} ->
          Logger.debug("halyard stream: reload")
          reload(conn, last.position)

        {:ok, %Page{} = next} ->
          cond do
            check(o, &Server.check_page(&1, caps, next)) != :ok ->
              reload(conn, last.position)

            next.position == last.position ->
              loop(conn, o, path, caps, last, ref)

            true ->
              diff =
                if Caps.has?(caps, Halyard.Edits.cap()),
                  do: &Frames.diff_edit/2,
                  else: &Frames.diff/2

              case send_frame(conn, diff.(last, next)) do
                {:ok, conn} -> loop(conn, o, path, caps, next, ref)
                {:error, conn} -> conn
              end
          end

        err ->
          Logger.error("halyard stream: #{inspect(err)}")
          reload(conn, last.position)
      end
    end

    defp reload(conn, position) do
      {_, conn} = send_frame(conn, %Frame{position: position, reload: true})
      conn
    end

    defp send_frame(conn, %Frame{} = f) do
      case chunk(conn, Halyard.SSE.encode(f)) do
        {:ok, conn} -> {:ok, conn}
        {:error, _} -> {:error, conn}
      end
    end

    defp stop_stream(%{hub: nil}), do: :ok

    # A raise here would replace the stream's own result or error.
    defp stop_stream(%{hub: hub}) do
      try do
        Halyard.Hub.unsubscribe(hub)
      rescue
        e -> Logger.error("halyard unsubscribe: " <> Exception.message(e))
      end

      drain({Halyard.Hub, hub})
    end

    defp drain(msg) do
      receive do
        ^msg -> drain(msg)
      after
        0 -> :ok
      end
    end

    # Gets a page from the provider, applies the type fallback
    # (manifest.md 6) and then the caps fallback: it leaves out what the
    # caps do not allow, such as vocabulary action kinds (spec 18.3),
    # navigation (10.1), region types (10.2), bulk actions (6.8) and file inputs
    # (6.5.2). It refuses a page whose facts are over the server budget
    # (spec 17).
    defp build(conn, o, path, caps) do
      with {:ok, %Page{} = p} <- call_provider(o, :page, [conn, path, caps]),
           :ok <- facts_budget(p),
           {:ok, p} <- Halyard.Fallback.page(o.catalog, caps, p, fallback(conn, o)) do
        {:ok, fit_page(p, caps)}
      end
    end

    defp facts_budget(%Page{} = p) do
      case Halyard.Facts.check_budget(p.facts) do
        :ok ->
          :ok

        {:error, e} ->
          Logger.error("halyard server: page #{inspect(p.path)}: " <> Exception.message(e))
          {:error, :facts_budget}
      end
    end

    defp frame_facts_budget(%Frame{page: %Page{} = p}), do: facts_budget(p)
    defp frame_facts_budget(_), do: :ok

    defp fallback(conn, o), do: [{:context, conn} | o.fallback]

    defp report_fallback(%Halyard.Fallback.Problem{} = p) do
      Logger.warning(
        "halyard server: fallback id=#{inspect(p.id)} from=#{inspect(p.from)} " <>
          "to=#{inspect(p.to)} reason=#{p.reason}"
      )
    end

    defp fit_page(p, caps), do: Halyard.CapsFallback.page(Server.trim_actions(p, caps), caps)

    defp fit_outcome(out, caps) do
      out =
        if Caps.has?(caps, Halyard.Nav.cap()), do: out, else: Halyard.Nav.fallback_outcome(out)

      frame =
        case out.frame do
          %Frame{page: %Page{} = p} = f -> %{f | page: Server.trim_actions(p, caps)}
          f -> f
        end

      %{out | frame: Halyard.CapsFallback.frame(frame, caps)}
    end

    defp call_provider(o, fun, args) do
      apply(o.provider, fun, args)
    rescue
      e ->
        Logger.error(
          "halyard server: provider #{fun} raised: " <>
            Exception.format(:error, e, __STACKTRACE__)
        )

        {:error, :raised}
    end

    # The strict check of a page served as the shell's menu page (spec
    # 10.6). A page named as a menu by another page is not known here. It
    # runs inside check/2, so only in strict mode, and builds the shell at
    # most once per request.
    defp menu_problems(conn, o, %Page{} = p) do
      case call_provider(o, :shell, [conn]) do
        {:ok, %Halyard.Shell{} = shell} ->
          with m when is_binary(m) <- Halyard.Menu.menu_of(shell, nil),
               true <- Halyard.Regions.same_page?(m, p.path),
               {:ok, r} <- Halyard.Resolver.new(p) do
            Halyard.Menu.problems(r)
          else
            _ -> []
          end

        _ ->
          Logger.warning("halyard server: strict check: the shell could not be built")
          []
      end
    end

    defp check(%{validate: false}, _f), do: :ok

    defp check(o, f) do
      case f.(o.catalog) do
        [] ->
          :ok

        problems ->
          Logger.error("halyard server: invalid page: " <> Enum.join(problems, "; "))
          {:error, :invalid_page}
      end
    end

    # The query as a list of pairs, as Go's url.ParseQuery reads it: a pair
    # with a semicolon or a bad escape is left out.
    defp query(conn) do
      pairs =
        for part <- String.split(conn.query_string, "&"),
            part != "",
            not String.contains?(part, ";"),
            {:ok, pair} <- [pair(part)],
            do: pair

      {:ok, pairs}
    end

    defp pair(part) do
      {k, v} =
        case String.split(part, "=", parts: 2) do
          [k, v] -> {k, v}
          [k] -> {k, ""}
        end

      {:ok, {URI.decode_www_form(k), URI.decode_www_form(v)}}
    rescue
      ArgumentError -> :error
    end

    defp param(q, key) do
      case List.keyfind(q, key, 0) do
        {_, v} -> v
        nil -> ""
      end
    end

    defp path(q) do
      path = param(q, "path")
      if byte_size(path) > @max_path, do: {:error, :long_path}, else: {:ok, path}
    end

    defp caps(q, o) do
      case for({"caps", v} <- q, do: v) do
        [] -> Caps.parse("")
        [v] -> v |> Caps.parse_value() |> resolve_caps(o)
        _ -> {:error, :bad_caps}
      end
    end

    defp resolve_caps({:ok, {:list, caps}}, _o), do: {:ok, caps}

    defp resolve_caps({:ok, {:token, t}}, o) do
      case Map.fetch(o.caps_profiles, t) do
        {:ok, set} -> {:ok, %Caps{names: set}}
        :error -> lookup_caps(o.caps_store, t)
      end
    end

    defp resolve_caps(err, _o), do: err

    defp lookup_caps(nil, _t), do: {:error, :caps_unknown}

    defp lookup_caps(store, t) do
      case Caps.Store.lookup(store, t) do
        {:ok, caps} -> {:ok, caps}
        :error -> {:error, :caps_unknown}
      end
    end

    defp post_caps(%{caps_store: nil} = o, names), do: Caps.snap(o.caps_profiles, names)

    defp post_caps(o, names) do
      own = Caps.hash(names)

      if Map.has_key?(o.caps_profiles, own),
        do: own,
        else: Caps.Store.post(o.caps_store, names, known_caps(o.catalog, names))
    end

    # The names the catalog or the core defines, so a stored entry holds no
    # names the server ignores anyway.
    defp known_caps(catalog, names) do
      Enum.filter(names, &(TypeName.short?(&1) or Catalog.lookup(catalog, &1) != :error))
    end

    # The body of POST {base}/caps: {"caps": [names]} (spec 18.2.2).
    defp read_caps(%Plug.Conn{body_params: %Plug.Conn.Unfetched{}} = conn) do
      max = Caps.max_post_bytes()

      case read_body(conn, length: max, read_length: max) do
        {:ok, body, conn} ->
          case JSON.decode(body) do
            {:ok, v} -> caps_body(v, conn)
            _ -> {:error, :bad_caps, conn}
          end

        {:more, _, conn} ->
          {:error, :bad_caps, conn}

        {:error, _} ->
          {:error, :bad_caps, conn}
      end
    end

    defp read_caps(%Plug.Conn{body_params: params} = conn), do: caps_body(params, conn)

    defp caps_body(%{"caps" => names}, conn) when is_list(names) do
      with true <- length(names) <= Caps.max_post_names(),
           true <- Enum.all?(names, &is_binary/1),
           {:ok, _caps} <- Caps.new(names) do
        # The hash covers the names as posted; the token stands for the
        # ones the server keeps.
        {:ok, names, conn}
      else
        _ -> {:error, :bad_caps, conn}
      end
    end

    defp caps_body(_, conn), do: {:error, :bad_caps, conn}

    # Only application/json, so a cross-site form cannot post without a
    # CORS preflight.
    defp json_type(conn) do
      with [ct] <- get_req_header(conn, "content-type"),
           {:ok, "application", "json", _} <- Plug.Conn.Utils.content_type(ct) do
        :ok
      else
        _ -> {:error, :bad_type}
      end
    end

    defp read_submit(%Plug.Conn{body_params: %Plug.Conn.Unfetched{}} = conn, o) do
      case read_body(conn, length: o.max_body, read_length: min(o.max_body, 1_000_000)) do
        {:ok, body, conn} -> decode_submit(body, conn)
        {:more, _, conn} -> {:error, :bad_submit, conn}
        {:error, _} -> {:error, :bad_submit, conn}
      end
    end

    defp read_submit(%Plug.Conn{body_params: params} = conn, _o), do: decode_submit(params, conn)

    defp decode_submit(data, conn) do
      case Halyard.decode(Submit, data) do
        {:ok, %Submit{path: path, action: action} = s}
        when path != "" and action != "" and byte_size(path) <= @max_path ->
          {:ok, s, conn}

        _ ->
          {:error, :bad_submit, conn}
      end
    end

    # A browser sends a custom header cross-origin only after a CORS
    # preflight, so a plain form on another site cannot upload (spec 11.1).
    defp upload_header(conn) do
      if get_req_header(conn, Halyard.Upload.header()) == ["1"],
        do: :ok,
        else: {:error, :bad_upload, "Upload needs the Halyard-Upload header."}
    end

    defp upload_type(conn) do
      with [ct] <- get_req_header(conn, "content-type"),
           {:ok, "multipart", "form-data", _} <- Plug.Conn.Utils.content_type(ct) do
        :ok
      else
        _ -> {:error, :bad_upload, "Upload needs multipart/form-data."}
      end
    end

    # A declared length over the limit is refused before any read. A
    # missing length (chunked) is capped while streaming: by the part
    # header length limit and by the :max_upload check on the file part.
    defp upload_length(conn, o) do
      with [v] <- get_req_header(conn, "content-length"),
           {n, ""} <- Integer.parse(v),
           true <- n > o.max_upload + 1_048_576 do
        {:error, :too_large}
      else
        _ -> :ok
      end
    end

    defp provide_upload(conn, o, %{path: path} = f) do
      call_provider(o, :upload, [conn, f.name, f.content_type, path, f.size])
    after
      File.rm(path)
    end

    # The body is streamed: the first part must be the file part, and no
    # part may follow it (spec 11.1). The file goes to a temporary file,
    # cut off at :max_upload. Nothing else is buffered, so a body of many
    # small parts costs one part's headers.
    defp upload_file(%Plug.Conn{body_params: %Plug.Conn.Unfetched{}} = conn, o) do
      with {:ok, headers, conn} <- part_headers(conn),
           {:ok, name} <- file_part(headers) do
        dir = o.upload_dir || System.tmp_dir!()
        path = Path.join(dir, "halyard-upload-" <> Halyard.UploadTokens.new_id())

        case write_part(conn, path, o.max_upload) do
          {:ok, size, conn} ->
            ct =
              case List.keyfind(headers, "content-type", 0) do
                {_, v} -> v
                nil -> ""
              end

            {:ok, conn, %{name: name, content_type: ct, path: path, size: size}}

          err ->
            File.rm(path)
            err
        end
      end
    rescue
      _ in [Plug.BadRequestError, Plug.Conn.InvalidHeaderError] ->
        {:error, :bad_upload, "Malformed upload."}
    end

    # A parser ran before the plug and read the body without the checks
    # above. Refuse, so a misconfiguration does not pass silently.
    defp upload_file(_conn, _o) do
      Logger.error(
        "Halyard.Plug: the upload body was already parsed; mount the plug before Plug.Parsers"
      )

      {:error, :body_read}
    end

    @part_headers [length: 65_536, read_length: 65_536]

    defp part_headers(conn) do
      case read_part_headers(conn, @part_headers) do
        {:ok, headers, conn} -> {:ok, headers, conn}
        {:done, _conn} -> {:error, :bad_upload, "Upload needs a file part."}
        {:error, :too_large, _conn} -> {:error, :bad_upload, "Malformed upload."}
      end
    end

    defp file_part(headers) do
      with {_, disposition} <- List.keyfind(headers, "content-disposition", 0),
           [_, params] <- :binary.split(disposition, ";"),
           %{"name" => "file"} = params <- Plug.Conn.Utils.params(params),
           name when is_binary(name) and name != "" <- file_name(params) do
        {:ok, name}
      else
        _ -> {:error, :bad_upload, "Upload needs a file part."}
      end
    end

    defp file_name(%{"filename*" => "utf-8''" <> name}), do: URI.decode(name)
    defp file_name(%{"filename" => name}), do: name
    defp file_name(_), do: nil

    defp write_part(conn, path, max) do
      File.open(path, [:write, :binary, :exclusive], fn file ->
        copy_part(conn, file, 0, max)
      end)
      |> case do
        {:ok, result} -> result
        {:error, reason} -> {:error, {:upload_file, reason}}
      end
    end

    defp copy_part(conn, file, size, max) do
      {more?, data, conn} =
        case read_part_body(conn, length: 1_048_576, read_length: 1_048_576) do
          {:more, data, conn} -> {true, data, conn}
          {:ok, data, conn} -> {false, data, conn}
          {:done, _conn} -> raise Plug.BadRequestError
        end

      size = size + byte_size(data)

      if size > max do
        {:error, :too_large}
      else
        :ok = IO.binwrite(file, data)
        if more?, do: copy_part(conn, file, size, max), else: last_part(conn, size)
      end
    end

    defp last_part(conn, size) do
      case read_part_headers(conn, @part_headers) do
        {:done, conn} -> {:ok, size, conn}
        _ -> {:error, :bad_upload, "Upload takes one file part only."}
      end
    end

    defp gone(:not_found), do: @not_found
    defp gone(:forbidden), do: @forbidden

    defp fail(conn, {:error, :bad_caps}), do: json(conn, 400, @bad_caps)
    defp fail(conn, {:error, :caps_unknown}), do: json(conn, 409, @caps_unknown)
    defp fail(conn, {:error, :bad_submit}), do: json(conn, 400, @bad_submit)
    defp fail(conn, {:error, :long_path}), do: json(conn, 400, @long_path)
    defp fail(conn, {:error, :bad_type}), do: json(conn, 415, @bad_type)
    defp fail(conn, {:error, :not_found}), do: json(conn, 404, @not_found)
    defp fail(conn, {:error, :forbidden}), do: json(conn, 403, @forbidden)

    defp fail(conn, {:error, reason})
         when reason in [:raised, :invalid_page, :fallback, :facts_budget],
         do: json(conn, 500, @failed)

    defp fail(conn, err) do
      Logger.error("halyard server: #{inspect(err)}")
      json(conn, 500, @failed)
    end

    defp json(conn, status, v) do
      conn
      |> put_resp_content_type("application/json")
      |> send_resp(status, [JSON.encode!(v), "\n"])
    end

    defp raw(conn, body) do
      conn |> put_resp_content_type("application/json") |> send_resp(200, body)
    end
  end
end
