import type { Outcome } from "./types.js";

/** The longest notice in characters (spec 7.2). */
export const maxNotice = 256;

// C0 and C1 controls, line and paragraph separators, and bidi controls.
const unsafe = /[\u0000-\u001f\u007f-\u009f\u2028\u2029\u200e\u200f\u202a-\u202e\u2066-\u2069]/gu;

/**
 * Prepares an outcome's notice for display, announcement or a log (spec 7.3
 * rule 19): control and bidi characters become spaces, and the text is cut
 * to {@link maxNotice} characters.
 */
export function cleanNotice(s: string): string {
  return Array.from(s.replace(unsafe, " ")).slice(0, maxNotice).join("");
}

/** The cleaned notice of a stored outcome, or "" for a refused outcome or none. */
export function noticeOf(o: Outcome | undefined): string {
  if (!o || o.outcome !== "stored" || typeof o.notice !== "string") return "";
  return cleanNotice(o.notice);
}
