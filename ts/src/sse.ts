import type { Frame } from "./types.js";

const EOL = /[\r\n]/g;

/**
 * Parses an event stream into frames by the rules of spec 11. Feed it text
 * with {@link SSEParser.push} in chunks split anywhere; it keeps partial
 * lines and events between calls. An unterminated last event is never
 * returned.
 */
export class SSEParser {
  private buf = "";
  private lastCR = false;
  private event = "";
  private data: string[] = [];

  /** Adds text and returns the frames it completes. Throws on a frame that is not JSON. */
  push(chunk: string): Frame[] {
    const out: Frame[] = [];
    if (chunk === "") return out;
    let start = 0;
    if (this.lastCR) {
      this.lastCR = false;
      if (chunk[0] === "\n") start = 1;
    }
    EOL.lastIndex = start;
    for (let m = EOL.exec(chunk); m; m = EOL.exec(chunk)) {
      const i = m.index;
      this.line(this.buf + chunk.slice(start, i), out);
      this.buf = "";
      start = i + 1;
      if (m[0] === "\r") {
        if (i + 1 === chunk.length) this.lastCR = true;
        else if (chunk[i + 1] === "\n") start = i + 2;
      }
      EOL.lastIndex = start;
    }
    this.buf += chunk.slice(start);
    return out;
  }

  /** Discards a partial line or event, as at the end of a stream. */
  reset(): void {
    this.buf = "";
    this.lastCR = false;
    this.event = "";
    this.data = [];
  }

  private line(line: string, out: Frame[]): void {
    if (line === "") {
      const joined = this.data.join("\n");
      if (this.event === "frame" && this.data.length > 0 && joined !== "") out.push(parseFrame(joined));
      this.event = "";
      this.data = [];
      return;
    }
    if (line.startsWith(":")) return;
    const colon = line.indexOf(":");
    const name = colon < 0 ? line : line.slice(0, colon);
    let value = colon < 0 ? "" : line.slice(colon + 1);
    if (value.startsWith(" ")) value = value.slice(1);
    if (name === "event") this.event = value;
    else if (name === "data") this.data.push(value);
  }
}

function parseFrame(text: string): Frame {
  try {
    return JSON.parse(text) as Frame;
  } catch (e) {
    throw new Error(`halyard: bad frame: ${e instanceof Error ? e.message : String(e)}`, { cause: e });
  }
}

/** Yields the frames of a text/event-stream body (spec 11). Breaking out of the loop cancels the body. */
export async function* readFrames(body: ReadableStream<Uint8Array>): AsyncGenerator<Frame> {
  const decoder = new TextDecoder();
  const parser = new SSEParser();
  const reader = body.getReader();
  let done = false;
  try {
    for (;;) {
      const r = await reader.read();
      if (r.done) {
        done = true;
        yield* parser.push(decoder.decode());
        return;
      }
      yield* parser.push(decoder.decode(r.value, { stream: true }));
    }
  } finally {
    if (!done) await reader.cancel().catch(() => {});
    reader.releaseLock();
  }
}

/**
 * What a client does with the status of a stream request (spec 11):
 * read `frames`; stop streaming without retrying because the page is
 * `static`; treat the page as `gone`; or `retry` after a backoff.
 */
export type StreamAnswer = "frames" | "static" | "gone" | "retry";

/** Returns what a client does with status, the HTTP status of a stream request. */
export function streamStatus(status: number): StreamAnswer {
  if (status === 200) return "frames";
  if (status === 204) return "static";
  if (status === 403 || status === 404 || status === 410) return "gone";
  return "retry";
}
