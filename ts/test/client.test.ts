import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { capsHash, escape, HalyardClient, ProblemError, readFrames, SSEParser, type Frame } from "../src/index.js";

const page = { halyard: "2.0", path: "/b", title: "B", position: "a", blocks: [] };
let base = "";
let lastAuth: string | undefined;
let lastBody = "";
const seenCaps: (string | null)[] = [];
/** Caps tokens the test server knows. Null: it takes any caps. */
let knownCaps: Set<string> | null = null;
const posted: unknown[] = [];

function handle(req: IncomingMessage, res: ServerResponse): void {
  lastAuth = req.headers.authorization;
  const url = new URL(req.url ?? "/", "http://x");
  const json = (code: number, v: unknown): void => {
    res.writeHead(code, { "Content-Type": "application/json" });
    res.end(JSON.stringify(v));
  };
  if (url.pathname === "/caps" && req.method === "POST") {
    let body = "";
    req.on("data", (d: Buffer) => (body += d.toString()));
    req.on("end", () => {
      posted.push(JSON.parse(body));
      knownCaps?.add("s:short");
      json(200, { caps: "s:short" });
    });
    return;
  }
  const caps = url.searchParams.get("caps");
  seenCaps.push(caps);
  if (caps && knownCaps && !knownCaps.has(caps)) return json(409, { code: "caps-unknown" });
  if (url.pathname === "/catalog") return json(200, { types: [{ kind: "block", name: "halyard.entry@1" }] });
  if (url.pathname === "/manifests") return json(200, { manifests: [{ halyardManifest: 1, vocabulary: "halyard" }] });
  if (url.pathname === "/shell") return json(200, { halyard: "2.0", title: "T", nav: [] });
  if (url.pathname === "/page") {
    if (url.searchParams.get("path") !== "/b c") return json(404, { code: "not_found", detail: "No such page." });
    return json(200, page);
  }
  if (url.pathname === "/submit") {
    let body = "";
    req.on("data", (d: Buffer) => (body += d.toString()));
    req.on("end", () => {
      lastBody = body;
      json(200, { outcome: "refused", refused: [{ code: "unknown_action" }] });
    });
    return;
  }
  if (url.pathname === "/stream" && url.searchParams.get("path") === "/gone") {
    res.writeHead(200, { "Content-Type": "text/event-stream" });
    res.write(`event: frame\ndata: {"position": "p2", "gone": {"code": "forbidden"}}\n\n`);
    res.write(`event: frame\ndata: {"position": "p3", "reload": true}\n\n`);
    setTimeout(() => res.end(), 50);
    return;
  }
  if (url.pathname === "/stream" && url.searchParams.get("path") === "/static") {
    res.writeHead(204);
    res.end();
    return;
  }
  if (url.pathname === "/stream" && url.searchParams.get("path") === "/missing") return json(404, { code: "not_found" });
  if (url.pathname === "/stream") {
    res.writeHead(200, { "Content-Type": "text/event-stream" });
    const frame = JSON.stringify({ position: url.searchParams.get("position"), reload: true });
    res.write(": hb\n\n");
    res.write(`event: frame\ndata: ${frame.slice(0, 5)}`);
    setTimeout(() => res.end(`${frame.slice(5)}\r\n\r\nevent: other\ndata: x\n\n`), 10);
  }
}

const server = createServer(handle);

beforeAll(async () => {
  await new Promise<void>((r) => server.listen(0, "127.0.0.1", r));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}/`;
});

afterAll(() => new Promise<void>((r) => server.close(() => r())));

describe("HalyardClient", () => {
  const c = (): HalyardClient => new HalyardClient({ base, token: "tok" });

  it("fetches shell and page with a bearer token", async () => {
    expect((await c().shell()).title).toBe("T");
    expect(await c().page("/b c")).toEqual(page);
    expect(lastAuth).toBe("Bearer tok");
  });

  it("sends caps on page, submit and stream", async () => {
    const names = ["demo.card@1", "demo.board@1", "demo.card@1"];
    const hash = capsHash(names);
    const cc = new HalyardClient({ base, caps: names });
    seenCaps.length = 0;
    await cc.page("/b c");
    await cc.submit({ path: "/b", position: "a", action: "x" });
    await cc.stream("/gone", "p1", () => {});
    expect(seenCaps).toEqual([hash, hash, hash]);
    seenCaps.length = 0;
    await c().page("/b c");
    expect(seenCaps).toEqual([null]);
  });

  it("posts its caps on caps-unknown and keeps the new token", async () => {
    knownCaps = new Set();
    posted.length = 0;
    seenCaps.length = 0;
    const tokens: string[] = [];
    try {
      const cc = new HalyardClient({ base, caps: ["demo.card@1", "nav@1"], onCapsToken: (t) => tokens.push(t) });
      await cc.page("/b c");
      await cc.submit({ path: "/b", position: "a", action: "x" });
      await cc.stream("/gone", "p1", () => {});
      expect(posted).toEqual([{ caps: ["demo.card@1", "nav@1"] }]);
      expect(seenCaps).toEqual([capsHash(["demo.card@1", "nav@1"]), "s:short", "s:short", "s:short"]);
      expect(tokens).toEqual(["s:short"]);
      expect(cc.caps).toBe("s:short");
    } finally {
      knownCaps = null;
    }
  });

  it("fetches the catalog and the manifests", async () => {
    expect(await c().catalog()).toEqual([{ kind: "block", name: "halyard.entry@1" }]);
    expect((await c().manifests())[0]!.vocabulary).toBe("halyard");
  });

  it("throws a ProblemError on 404", async () => {
    const err = await c().page("/nope").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ProblemError);
    expect((err as ProblemError).status).toBe(404);
    expect((err as ProblemError).problem.code).toBe("not_found");
  });

  it("returns a refusal as an outcome", async () => {
    const out = await c().submit({ path: "/b", position: "a", action: "x" });
    expect(out.outcome).toBe("refused");
    expect(JSON.parse(lastBody)).toEqual({ path: "/b", position: "a", action: "x" });
  });

  it("streams frames across chunk boundaries", async () => {
    const frames: Frame[] = [];
    await c().stream("/b", "p 1", (f) => void frames.push(f));
    expect(frames).toEqual([{ position: "p 1", reload: true }]);
  });

  it("stops after a gone frame and reports opening", async () => {
    const frames: Frame[] = [];
    let opened = 0;
    await c().stream("/gone", "p1", (f) => void frames.push(f), undefined, () => opened++);
    expect(frames).toEqual([{ position: "p2", gone: { code: "forbidden" } }]);
    expect(opened).toBe(1);
  });

  it("reports a 204 stream as static without frames", async () => {
    const frames: Frame[] = [];
    let opened = 0;
    const end = await c().stream("/static", "p1", (f) => void frames.push(f), undefined, () => opened++);
    expect(end).toBe("static");
    expect(frames).toEqual([]);
    expect(opened).toBe(0);
  });

  it("throws a ProblemError when the stream is refused", async () => {
    const err = await c().stream("/missing", "a", () => {}).catch((e: unknown) => e);
    expect((err as ProblemError).status).toBe(404);
  });

  it("resolves when the stream is aborted", async () => {
    const ac = new AbortController();
    ac.abort();
    await expect(c().stream("/b", "a", () => {}, ac.signal)).resolves.toBeUndefined();
  });
});

describe("SSE", () => {
  const body = (chunks: string[]): ReadableStream<Uint8Array> =>
    new ReadableStream<Uint8Array>({
      start(ctl) {
        for (const ch of chunks) ctl.enqueue(new TextEncoder().encode(ch));
        ctl.close();
      },
    });

  it("reads frames across chunk and UTF-8 boundaries", async () => {
    const bytes = new TextEncoder().encode('event: frame\r\ndata: {"position": "\u00e9", "reload": true}\r\n\r\nevent: frame\ndata: {}');
    const at = bytes.indexOf(0xc3) + 1;
    const stream = new ReadableStream<Uint8Array>({
      start(ctl) {
        ctl.enqueue(bytes.slice(0, at));
        ctl.enqueue(bytes.slice(at));
        ctl.close();
      },
    });
    const frames: Frame[] = [];
    for await (const f of readFrames(stream)) frames.push(f);
    expect(frames).toEqual([{ position: "\u00e9", reload: true }]);
  });

  it("cancels the body when the reader stops early", async () => {
    let cancelled = false;
    const stream = new ReadableStream<Uint8Array>({
      start(ctl) {
        ctl.enqueue(new TextEncoder().encode('event: frame\ndata: {"position": "a", "reload": true}\n\n'));
      },
      cancel() {
        cancelled = true;
      },
    });
    for await (const f of readFrames(stream)) if (f.reload) break;
    expect(cancelled).toBe(true);
  });

  it("treats a line without a colon as a field with an empty value", () => {
    const p = new SSEParser();
    expect(p.push("event: frame\ndata\n\n")).toEqual([]);
    expect(p.push("event\nevent: frame\ndata: {\"position\": \"a\"}\n")).toEqual([]);
    expect(p.push("\n")).toEqual([{ position: "a" }]);
  });

  it("keeps a lone CR at a chunk end and drops a LF that follows", () => {
    const p = new SSEParser();
    expect(p.push('event: frame\rdata: {"position": "a"}\r')).toEqual([]);
    expect(p.push("\n")).toEqual([]);
    expect(p.push("\r\n")).toEqual([{ position: "a" }]);
  });

  it("discards an unterminated event on reset", () => {
    const p = new SSEParser();
    p.push('event: frame\ndata: {"position": "a"}\n');
    p.reset();
    expect(p.push("\n")).toEqual([]);
  });

  it("throws on a frame that is not JSON", () => {
    expect(() => new SSEParser().push("event: frame\ndata: {\n\n")).toThrow("halyard: bad frame");
  });

  it("is used by the client", async () => {
    const frames: Frame[] = [];
    await new HalyardClient({ base, fetch: async () => new Response(body(["event: frame\rdata: {\"position\": \"z\"}\r", "\n\r\n"])) }).stream("/x", "a", (f) => void frames.push(f));
    expect(frames).toEqual([{ position: "z" }]);
  });

  it("is not lost when the body is empty", async () => {
    const frames: Frame[] = [];
    for await (const f of readFrames(body([]))) frames.push(f);
    expect(frames).toEqual([]);
  });
});

describe("escape", () => {
  it("encodes every byte except unreserved characters", () => {
    expect(escape("a b/é~!*'()")).toBe("a%20b%2F%C3%A9~%21%2A%27%28%29");
  });
});
