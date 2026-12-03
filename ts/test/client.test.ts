import { createServer, type IncomingMessage, type ServerResponse } from "node:http";
import type { AddressInfo } from "node:net";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { escape, HalyardClient, parseEvents, ProblemError, type Frame } from "../src/index.js";

const page = { halyard: "1.0", path: "/b", title: "B", position: "a", blocks: [] };
let base = "";
let lastAuth: string | undefined;
let lastBody = "";

function handle(req: IncomingMessage, res: ServerResponse): void {
  lastAuth = req.headers.authorization;
  const url = new URL(req.url ?? "/", "http://x");
  const json = (code: number, v: unknown): void => {
    res.writeHead(code, { "Content-Type": "application/json" });
    res.end(JSON.stringify(v));
  };
  if (url.pathname === "/shell") return json(200, { halyard: "1.0", title: "T", nav: [] });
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

  it("resolves when the stream is aborted", async () => {
    const ac = new AbortController();
    ac.abort();
    await expect(c().stream("/b", "a", () => {}, ac.signal)).resolves.toBeUndefined();
  });
});

describe("parseEvents", () => {
  it("handles CR line ends split across chunks and multi-line data", async () => {
    const chunks = ["event: frame\r", "\ndata: a\rdata:b\r", "\r", "\ndata: c\n\n"];
    const body = new ReadableStream<Uint8Array>({
      start(ctl) {
        for (const ch of chunks) ctl.enqueue(new TextEncoder().encode(ch));
        ctl.close();
      },
    });
    const events = [];
    for await (const e of parseEvents(body)) events.push(e);
    expect(events).toEqual([
      { event: "frame", data: "a\nb" },
      { event: "message", data: "c" },
    ]);
  });
});

describe("escape", () => {
  it("encodes every byte except unreserved characters", () => {
    expect(escape("a b/é~!*'()")).toBe("a%20b%2F%C3%A9~%21%2A%27%28%29");
  });
});
