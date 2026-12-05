import { formatCaps } from "./caps.js";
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
   * The types the client renders, sent as caps (spec 18). The baseline is
   * implied. Add `EDIT_CAP` when frames go through `applyFrame`, as in
   * `PageSession`, so the server may send edit frames (spec 9.1).
   */
  caps?: readonly string[];
}

/** A non-2xx answer from the server. */
export class ProblemError extends Error {
  readonly status: number;
  readonly problem: Problem;

  /** The Retry-After of the answer in milliseconds, when it had one. */
  readonly retryAfter: number | undefined;

  constructor(status: number, problem: Problem, retryAfter?: number) {
    super(`halyard: ${status} ${problem.code}: ${problem.detail ?? ""}`);
    this.retryAfter = retryAfter;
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
  private readonly caps: string;
  private readonly accessListeners = new Set<() => void>();
  private sentToken: string | undefined | null = null;

  constructor(opts: ClientOptions) {
    if (!opts.base) throw new Error("halyard client: empty base URL");
    this.base = opts.base.replace(/\/+$/, "");
    this.token = opts.token;
    this.fetch = opts.fetch ?? globalThis.fetch.bind(globalThis);
    this.caps = formatCaps(opts.caps ?? []);
  }

  /**
   * Calls fn when what the user may see can have changed: a request answers
   * 401, or the token differs from the one sent before. Held pages are then
   * dropped (spec 10.3). Returns a function that removes fn.
   */
  onAccessChange(fn: () => void): () => void {
    this.accessListeners.add(fn);
    return () => this.accessListeners.delete(fn);
  }

  private accessChanged(): void {
    for (const fn of this.accessListeners) fn();
  }

  private query(params: Record<string, string>): URLSearchParams {
    const q = new URLSearchParams(params);
    if (this.caps) q.set("caps", this.caps);
    return q;
  }

  private headers(accept: string, json = false): Record<string, string> {
    const h: Record<string, string> = { Accept: accept };
    if (json) h["Content-Type"] = "application/json";
    const token = typeof this.token === "function" ? this.token() : this.token;
    if (this.sentToken !== null && this.sentToken !== token) this.accessChanged();
    this.sentToken = token;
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
    if (res.status === 401) this.accessChanged();
    throw new ProblemError(res.status, problem, retryAfter(res.headers.get("Retry-After")));
  }

  private async json<T>(path: string, init: RequestInit = {}): Promise<T> {
    const res = await this.fetch(this.base + path, init);
    if (!res.ok) return this.fail(res);
    return (await res.json()) as T;
  }

  /** Fetches the shell. The caps decide which `regions` it carries (spec 10.2.2). */
  shell(signal?: AbortSignal): Promise<Shell> {
    const q = this.query({}).toString();
    return this.json(q ? `/shell?${q}` : "/shell", { headers: this.headers("application/json"), signal: signal ?? null });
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
    const q = this.query({ path });
    return this.json(`/page?${q}`, { headers: this.headers("application/json"), signal: signal ?? null });
  }

  /**
   * Fetches a page the user has not chosen yet, marked with `prefetch=1`
   * (spec 10.3). Fetch only a path of `Resolver.prefetchPaths`.
   */
  prefetch(path: string, signal?: AbortSignal): Promise<Page> {
    const q = this.query({ path, prefetch: "1" });
    return this.json(`/page?${q}`, { headers: this.headers("application/json"), signal: signal ?? null });
  }

  /** Sends a submit. A refusal is an Outcome, not an error. */
  submit(s: Submit, signal?: AbortSignal): Promise<Outcome> {
    return this.json(`/submit?${this.query({})}`, {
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
    const q = this.query({ path, position });
    try {
      const res = await this.fetch(`${this.base}/stream?${q}`, {
        headers: this.headers("text/event-stream"),
        signal: signal ?? null,
      });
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

/** A Retry-After header, seconds or an HTTP date, in milliseconds. */
function retryAfter(v: string | null): number | undefined {
  if (!v) return undefined;
  if (/^\d+$/.test(v.trim())) return Number(v) * 1000;
  const t = Date.parse(v);
  return Number.isNaN(t) ? undefined : Math.max(0, t - Date.now());
}
