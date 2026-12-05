import { describe, expect, it } from "vitest";
import { cleanNotice, maxNotice } from "../src/notice.js";
import { validPath } from "../src/nav.js";

// Pieces random hostile strings are built from: path separators, scheme and
// authority markers, percent escapes, controls, line separators, bidi
// controls and lone surrogates.
const atoms = [
  "/", "//", "\\", "/\\", ":", "@", "?", "#", "%", "%2F", "%5C", "%00", ".", "..", "a", "0", " ",
  "\t", "\n", "\r", "\u0000", "\u001b", "\u007f", "\u0085", "\u009b", "\u2028", "\u2029", "\u200e",
  "\u202e", "\u2066", "\u2069", "\ufeff", "\u00e9", "\u65e5", "\u{1f600}", "\ud800", "\udc00",
  "http:", "https://", "javascript:", "evil.example", "<", ">", "&",
];

/** A seeded generator, so a failure repeats. */
function rng(seed: number): () => number {
  let s = seed >>> 0;
  return () => {
    s = (s + 0x6d2b79f5) >>> 0;
    let t = s;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function hostile(r: () => number, n: number): string {
  let out = "";
  const len = Math.floor(r() * (n + 1));
  for (let i = 0; i < len; i++) out += atoms[Math.floor(r() * atoms.length)];
  return out;
}

const runs = 20000;
const unsafe = /[\u0000-\u001f\u007f-\u009f\u2028\u2029\u200e\u200f\u202a-\u202e\u2066-\u2069]/u;

describe("properties", () => {
  it("a valid path stays on the origin when a browser resolves it", () => {
    const r = rng(1);
    for (let i = 0; i < runs; i++) {
      const p = hostile(r, 8);
      if (!validPath(p)) continue;
      const u = new URL(p, "https://h.example/app/");
      if (u.origin !== "https://h.example") expect.fail(`validPath(${JSON.stringify(p)}) resolves to ${u.href}`);
    }
  });

  it("a cleaned notice is safe, short and stable", () => {
    const r = rng(2);
    for (let i = 0; i < runs; i++) {
      const s = hostile(r, 120);
      const out = cleanNotice(s);
      if (unsafe.test(out)) expect.fail(`cleanNotice(${JSON.stringify(s)}) = ${JSON.stringify(out)}`);
      if (Array.from(out).length > maxNotice) expect.fail(`too long: ${JSON.stringify(s)}`);
      if (cleanNotice(out) !== out) expect.fail(`not idempotent: ${JSON.stringify(s)}`);
    }
  });
});
