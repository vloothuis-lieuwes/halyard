/** The largest response body, and the largest stream event, in bytes. */
export const MAX_BODY = 8 << 20;

/** Thrown when a response body or stream event is larger than {@link MAX_BODY}. */
export class TooLarge extends Error {
  constructor() {
    super("halyard: response too large");
    this.name = "TooLarge";
  }
}

/**
 * Resolves base against the document and checks it: `https`, or `http` to a
 * loopback host, unless allowInsecure. Returns the URL without a trailing
 * slash, or throws.
 */
export function checkBase(base: string, allowInsecure = false, from = globalThis.location?.href): string {
  const u = new URL(base, from);
  if (u.protocol !== "https:" && u.protocol !== "http:") throw new Error("halyard: the server URL must use https");
  if (u.protocol === "http:" && !allowInsecure && !loopback(u.hostname)) {
    throw new Error("halyard: the server URL must use https");
  }
  u.hash = "";
  u.search = "";
  return u.href.replace(/\/+$/, "");
}

/** Reports whether host names this machine. */
export function loopback(host: string): boolean {
  const h = host.replace(/^\[|\]$/g, "").toLowerCase();
  return h === "localhost" || h.endsWith(".localhost") || h === "::1" || /^127\.\d+\.\d+\.\d+$/.test(h);
}

/**
 * Returns a fetch that follows no redirect, so credentials never go to
 * another host, and that fails a response body over {@link MAX_BODY} bytes,
 * or a stream event over that size. Without inner, it uses the global fetch
 * and sends no cookies: authentication is the bearer token. An app with a
 * cookie session passes its own fetch, which then decides about cookies;
 * its server must check the origin of every state-changing request.
 */
export function boundedFetch(inner?: typeof fetch, maxBody = MAX_BODY): typeof fetch {
  const f = inner ?? globalThis.fetch.bind(globalThis);
  const cookies = inner ? {} : { credentials: "omit" as const };
  return async (input, init) => {
    const res = await f(input, { ...init, ...cookies, redirect: "error", cache: "no-store" });
    if (maxBody === Infinity) return res;
    // A null-body status cannot carry a body, so such a response is passed on as is.
    if (!res.body || res.status === 204 || res.status === 205 || res.status === 304) return res;
    const length = Number(res.headers.get("Content-Length") ?? "0");
    if (length > maxBody) {
      await res.body.cancel().catch(() => {});
      throw new TooLarge();
    }
    const events = (res.headers.get("Content-Type") ?? "").startsWith("text/event-stream");
    const body = res.body.pipeThrough(events ? eventLimit(maxBody) : totalLimit(maxBody));
    return new Response(body, { status: res.status, statusText: res.statusText, headers: res.headers });
  };
}

function totalLimit(max: number): TransformStream<Uint8Array, Uint8Array> {
  let n = 0;
  return new TransformStream({
    transform(chunk, ctl) {
      n += chunk.byteLength;
      if (n > max) ctl.error(new TooLarge());
      else ctl.enqueue(chunk);
    },
  });
}

/** Limits the bytes between two blank lines of an event stream. */
function eventLimit(max: number): TransformStream<Uint8Array, Uint8Array> {
  let n = 0;
  let newline = false;
  let cr = false;
  return new TransformStream({
    transform(chunk, ctl) {
      for (const b of chunk) {
        if (b === 0x0a && cr) {
          cr = false;
          continue;
        }
        cr = b === 0x0d;
        if (b === 0x0a || b === 0x0d) {
          if (newline) n = 0;
          newline = true;
          continue;
        }
        newline = false;
        if (++n > max) {
          ctl.error(new TooLarge());
          return;
        }
      }
      ctl.enqueue(chunk);
    },
  });
}
