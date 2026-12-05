import { capsHash, formatCaps, isCapsToken } from "./caps.js";
import type { Manifest, TypeRef } from "./manifest.js";
import { readFrames, streamStatus } from "./sse.js";
import type { Frame, Outcome, Page, Problem, Shell, Submit } from "./types.js";
import { UPLOAD_HEADER, UPLOAD_PART } from "./upload.js";

/** Options for {@link HalyardClient}. */
export interface ClientOptions {
  /** Base URL of the server. */
  base: string;
  /** Sent as a bearer token on every request when set. A function is called for every request, so a refreshed token needs no new client. */
  token?: string | (() => string | undefined);
  /** The fetch to use. Default: the global fetch. */
  fetch?: typeof fetch;
  /**
   * The types the client renders (spec 18). The baseline is implied. Add
   * `EDIT_CAP` when frames go through `applyFrame`, as in `PageSession`, so
   * the server may send edit frames (spec 9.1). The client sends their caps
   * hash and posts the list when the server does not know it (spec 18.2.2).
   */
  caps?: readonly string[];
  /** A caps token from an earlier run, sent instead of the caps hash. Default: the caps hash. */
  capsToken?: string;
  /** Called when the server gives a new caps token, so the caller may store it. */
  onCapsToken?: (token: string) => void;
}

/** The Problem code of a caps token the server does not know (spec 18.2.2). */
export const CAPS_UNKNOWN = "caps-unknown";

/** A non-2xx answer from the server. */
export class ProblemError extends Error {
  readonly status: number;
  readonly problem: Problem;

  constructor(status: number, problem: Problem) {
    super(`halyard: ${status} ${problem.code}: ${problem.detail ?? ""}`);
    this.name = "ProblemError";
    this.status = status;
    this.problem = problem;
  }
}

/** Talks to a Halyard server over the HTTP binding (spec 11). */
export class HalyardClient {
  private readonly base: string;
  private readonly token: string | (() => string | undefined) | undefined;
  private readonly fetch: typeof fetch;
  private readonly capsNames: readonly string[];
  private readonly onCapsToken: ((token: string) => void) | undefined;
  private capsToken: string;
  private posting: Promise<void> | null = null;

  constructor(opts: ClientOptions) {
    if (!opts.base) throw new Error("halyard client: empty base URL");
    this.base = opts.base.replace(/\/+$/, "");
    this.token = opts.token;
    this.fetch = opts.fetch ?? globalThis.fetch.bind(globalThis);
    const list = formatCaps(opts.caps ?? []);
    this.capsNames = list ? list.split(",") : [];
    this.capsToken = this.capsNames.length === 0 ? "" : opts.capsToken && isCapsToken(opts.capsToken) ? opts.capsToken : capsHash(this.capsNames);
    this.onCapsToken = opts.onCapsToken;
  }

  /** The caps token the client sends: empty when it renders the baseline only. */
  get caps(): string {
    return this.capsToken;
  }

  private query(params: Record<string, string>): URLSearchParams {
    const q = new URLSearchParams(params);
    if (this.capsToken) q.set("caps", this.capsToken);
    return q;
  }

  /**
   * Posts the caps list and keeps the token the server answers (spec
   * 18.2.2). Concurrent callers share one POST.
   */
  private postCaps(signal?: AbortSignal): Promise<void> {
    this.posting ??= (async () => {
      try {
        const res = await this.fetch(`${this.base}/caps`, {
          method: "POST",
          headers: this.headers("application/json", true),
          body: JSON.stringify({ caps: this.capsNames }),
          signal: signal ?? null,
        });
        if (!res.ok) return await this.fail(res);
        const t = ((await res.json()) as { caps?: unknown }).caps;
        if (typeof t !== "string" || !isCapsToken(t)) throw new Error("halyard client: caps answer has no token");
        this.capsToken = t;
        this.onCapsToken?.(t);
      } finally {
        this.posting = null;
      }
    })();
    return this.posting;
  }

  /**
   * Sends the request make builds. On 409 with `caps-unknown` it posts the
   * caps and sends the request once more with the new token (spec 18.2.2).
   * Any other answer is returned as is.
   */
  private async send(make: () => [string, RequestInit], signal?: AbortSignal): Promise<Response> {
    const [url, init] = make();
    const res = await this.fetch(url, init);
    if (res.status !== 409 || this.capsNames.length === 0) return res;
    let problem: Problem;
    try {
      problem = (await res.json()) as Problem;
    } catch {
      throw new ProblemError(409, { code: "unavailable", detail: res.statusText });
    }
    if (problem?.code !== CAPS_UNKNOWN) throw new ProblemError(409, problem);
    await this.postCaps(signal);
    const [url2, init2] = make();
    return this.fetch(url2, init2);
  }

  private headers(accept: string, json = false): Record<string, string> {
    const h: Record<string, string> = { Accept: accept };
    if (json) h["Content-Type"] = "application/json";
    const token = typeof this.token === "function" ? this.token() : this.token;
    if (token) h["Authorization"] = `Bearer ${token}`;
    return h;
  }

  private async fail(res: Response): Promise<never> {
    let problem: Problem = { code: "unavailable" };
    try {
      problem = (await res.json()) as Problem;
    } catch {
      problem = { code: "unavailable", detail: res.statusText };
    }
    throw new ProblemError(res.status, problem);
  }

  private async json<T>(path: string | (() => string), init: RequestInit = {}): Promise<T> {
    const url = (): string => this.base + (typeof path === "string" ? path : path());
    const res = await this.send(() => [url(), init], init.signal ?? undefined);
    if (!res.ok) return this.fail(res);
    return (await res.json()) as T;
  }

  /** Fetches the shell. The caps decide which `regions` it carries (spec 10.2.2). */
  shell(signal?: AbortSignal): Promise<Shell> {
    return this.json(() => {
      const q = this.query({}).toString();
      return q ? `/shell?${q}` : "/shell";
    }, { headers: this.headers("application/json"), signal: signal ?? null });
  }

  /**
   * Uploads one file for a `file` input (spec 11.1) and returns its upload
   * id, the value to submit. Sends the `Halyard-Upload: 1` header, so a
   * browser makes a CORS preflight. Throws {@link ProblemError} when the
   * server refuses, for example 413 for a file that is too large.
   */
  async upload(file: Blob, name?: string, signal?: AbortSignal): Promise<string> {
    const body = new FormData();
    if (name === undefined) body.append(UPLOAD_PART, file);
    else body.append(UPLOAD_PART, file, name);
    const headers = this.headers("application/json");
    headers[UPLOAD_HEADER] = "1";
    const res = await this.fetch(`${this.base}/upload`, { method: "POST", headers, body, signal: signal ?? null });
    if (!res.ok) return this.fail(res);
    const up = (await res.json()) as { id?: unknown };
    if (typeof up.id !== "string" || up.id === "") throw new Error("halyard client: upload answer has no id");
    return up.id;
  }

  /** Fetches the catalog: every type the server knows (spec 18.1). */
  async catalog(signal?: AbortSignal): Promise<TypeRef[]> {
    const c = await this.json<{ types: TypeRef[] }>("/catalog", { headers: this.headers("application/json"), signal: signal ?? null });
    return c.types;
  }

  /** Fetches the manifests the server uses, the baseline first. */
  async manifests(signal?: AbortSignal): Promise<Manifest[]> {
    const m = await this.json<{ manifests: Manifest[] }>("/manifests", { headers: this.headers("application/json"), signal: signal ?? null });
    return m.manifests;
  }

  /** Fetches a page. Throws {@link ProblemError} on 404. */
  page(path: string, signal?: AbortSignal): Promise<Page> {
    return this.json(() => `/page?${this.query({ path })}`, { headers: this.headers("application/json"), signal: signal ?? null });
  }

  /** Sends a submit. A refusal is an Outcome, not an error. */
  submit(s: Submit, signal?: AbortSignal): Promise<Outcome> {
    return this.json(() => `/submit?${this.query({})}`, {
      method: "POST",
      headers: this.headers("application/json", true),
      body: JSON.stringify(s),
      signal: signal ?? null,
    });
  }

  /**
   * Calls onFrame for each frame of path until the stream closes, a `gone`
   * frame arrives (spec 9) or signal aborts. onOpen runs once the server has
   * accepted the stream. Resolves on abort. Resolves to `"static"` when the
   * server answers 204: the page has no live updates, so do not reconnect.
   */
  async stream(
    path: string,
    position: string,
    onFrame: (f: Frame) => void | Promise<void>,
    signal?: AbortSignal,
    onOpen?: () => void,
  ): Promise<"static" | void> {
    try {
      const res = await this.send(
        () => [`${this.base}/stream?${this.query({ path, position })}`, { headers: this.headers("text/event-stream"), signal: signal ?? null }],
        signal,
      );
      const answer = streamStatus(res.status);
      if (answer === "static") {
        await res.body?.cancel();
        return "static";
      }
      if (answer !== "frames") return await this.fail(res);
      if (!res.body) throw new Error("halyard client: stream has no body");
      onOpen?.();
      for await (const f of readFrames(res.body)) {
        await onFrame(f);
        if (f.gone) return;
      }
    } catch (e) {
      if (signal?.aborted) return;
      throw e;
    }
  }
}
