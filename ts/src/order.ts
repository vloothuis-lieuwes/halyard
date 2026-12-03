import type { Block, Frame, Outcome, Submit } from "./types.js";

/** The answer to an earlier queued submit of the same client (spec 7.3). */
export interface OwnAnswer {
  submit: Submit;
  /** The `touches` of the submit's action. */
  touches: readonly string[];
  outcome: Outcome;
}

/**
 * The block with this id in a frame: in `page.blocks`, `patch.blocks`,
 * `edit.blocks` or the `block` of an `insert` op. A later entry wins, as
 * when the frame is applied.
 */
export function frameBlock(frame: Frame | undefined, id: string): Block | undefined {
  if (!frame) return undefined;
  const last = (bs: readonly Block[] | undefined): Block | undefined => {
    let found: Block | undefined;
    for (const b of bs ?? []) if (b.id === id) found = b;
    return found;
  };
  if (frame.page) return last(frame.page.blocks);
  if (frame.patch) return last(frame.patch.blocks);
  if (frame.edit) {
    const inserted = (frame.edit.ops ?? []).filter((o) => o.op === "insert" && o.block).map((o) => o.block!);
    return last(frame.edit.blocks) ?? last(inserted);
  }
  return undefined;
}

/**
 * The preconditions of a queued submit just before it is sent (spec 7.3).
 * answers are the own answers received after the read point of the page
 * the submit was made on (spec 7.3, rule 10), in the order received. For
 * each field, the last stored answer on the same path and subject whose
 * `touches` hold the field gives the token, if its frame holds the subject
 * block with one.
 * Otherwise the recorded token stays; a precondition is never dropped.
 */
export function refreshPreconditions(s: Submit, answers: readonly OwnAnswer[]): Record<string, string> | undefined {
  if (!s.preconditions) return undefined;
  const out = { ...s.preconditions };
  if (!s.subject) return out;
  for (const field of Object.keys(out)) {
    let last: OwnAnswer | undefined;
    for (const a of answers) {
      if (a.outcome.outcome === "stored" && a.submit.path === s.path && a.submit.subject === s.subject && a.touches.includes(field)) last = a;
    }
    const token = last && frameBlock(last.outcome.frame, s.subject)?.v?.[field];
    if (typeof token === "string") out[field] = token;
  }
  return out;
}
