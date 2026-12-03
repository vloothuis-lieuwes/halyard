import type { Frame, Outcome, Page, Problem, Shell, Submit } from "./types.js";

/** Options for {@link HalyardClient}. */
export interface ClientOptions {
  /** Base URL of the server. */
  base: string;
  /** Sent as a bearer token on every request when set. */
  token?: string;
  /** The fetch to use. Default: the global fetch. */
  fetch?: typeof fetch;
}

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
  private readonly token: string | undefined;
  private readonly fetch: typeof fetch;

  constructor(opts: ClientOptions) {
    if (!opts.base) throw new Error("halyard client: empty base URL");
    this.base = opts.base.replace(/\/+$/, "");
    this.token = opts.token;
    this.fetch = opts.fetch ?? globalThis.fetch.bind(globalThis);
  }

  private headers(accept: string, json = false): Record<string, string> {
    const h: Record<string, string> = { Accept: accept };
    if (json) h["Content-Type"] = "application/json";
    if (this.token) h["Authorization"] = `Bearer ${this.token}`;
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

  private async json<T>(path: string, init: RequestInit = {}): Promise<T> {
    const res = await this.fetch(this.base + path, init);
    if (!res.ok) return this.fail(res);
    return (await res.json()) as T;
  }

  /** Fetches the shell. */
  shell(signal?: AbortSignal): Promise<Shell> {
    return this.json("/shell", { headers: this.headers("application/json"), signal: signal ?? null });
  }

  /** Fetches a page. Throws {@link ProblemError} on 404. */
  page(path: string, signal?: AbortSignal): Promise<Page> {
    const q = new URLSearchParams({ path });
    return this.json(`/page?${q}`, { headers: this.headers("application/json"), signal: signal ?? null });
  }

  /** Sends a submit. A refusal is an Outcome, not an error. */
  submit(s: Submit, signal?: AbortSignal): Promise<Outcome> {
    return this.json("/submit", {
      method: "POST",
      headers: this.headers("application/json", true),
      body: JSON.stringify(s),
      signal: signal ?? null,
    });
  }

  /** Calls onFrame for each frame of path until the stream closes or signal aborts. Resolves on abort. */
  async stream(
    path: string,
    position: string,
    onFrame: (f: Frame) => void | Promise<void>,
    signal?: AbortSignal,
  ): Promise<void> {
    const q = new URLSearchParams({ path, position });
    try {
      const res = await this.fetch(`${this.base}/stream?${q}`, {
        headers: this.headers("text/event-stream"),
        signal: signal ?? null,
      });
      if (!res.ok) return await this.fail(res);
      if (!res.body) throw new Error("halyard client: stream has no body");
      for await (const ev of parseEvents(res.body)) {
        if (ev.event === "frame" && ev.data !== "") await onFrame(JSON.parse(ev.data) as Frame);
      }
    } catch (e) {
      if (signal?.aborted) return;
      throw e;
    }
  }
}

/** One server-sent event. */
export interface ServerEvent {
  event: string;
  data: string;
}

/** Parses a text/event-stream body into events. */
export async function* parseEvents(body: ReadableStream<Uint8Array>): AsyncGenerator<ServerEvent> {
  const decoder = new TextDecoder();
  const reader = body.getReader();
  let buf = "";
  let event = "";
  let data: string[] = [];
  const field = (line: string, name: string): string | null => {
    if (!line.startsWith(name + ":")) return null;
    const v = line.slice(name.length + 1);
    return v.startsWith(" ") ? v.slice(1) : v;
  };
  try {
    for (;;) {
      const { done, value } = await reader.read();
      buf += done ? decoder.decode() : decoder.decode(value, { stream: true });
      const hold = !done && buf.endsWith("\r") ? "\r" : "";
      const lines = (hold ? buf.slice(0, -1) : buf).split(/\r\n|\r|\n/);
      buf = done ? "" : (lines.pop() ?? "") + hold;
      for (const line of lines) {
        if (line === "") {
          if (data.length) yield { event: event || "message", data: data.join("\n") };
          event = "";
          data = [];
          continue;
        }
        const ev = field(line, "event");
        if (ev !== null) event = ev;
        const d = field(line, "data");
        if (d !== null) data.push(d);
      }
      if (done) return;
    }
  } finally {
    reader.releaseLock();
  }
}
