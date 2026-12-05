import type { Block, Frame, Markup, Outcome, Submit } from "./types.js";

/** The answer to an earlier queued submit of the same client (spec 7.3). */
export interface OwnAnswer {
  submit: Submit;
  /** The `touches` of the submit's action. */
  touches: readonly string[];
  outcome: Outcome;
}

/**
 * The block with this id in a frame, or else the markup with this id (the
 * subject of a form action, spec 6.5): in `page`, `patch`, `edit` or the
 * `block` or `markup` of an `insert` op. A later entry wins, as when the
 * frame is applied.
 */
export function frameBlock(frame: Frame | undefined, id: string): Block | Markup | undefined {
  if (!frame) return undefined;
  const last = <T extends { id: string }>(bs: readonly T[] | undefined): T | undefined => {
    let found: T | undefined;
    for (const b of bs ?? []) if (b.id === id) found = b;
    return found;
  };
  if (frame.page) return last(frame.page.blocks) ?? last(frame.page.markup);
  if (frame.patch) return last(frame.patch.blocks) ?? last(frame.patch.markup);
  if (frame.edit) {
    const ops = (frame.edit.ops ?? []).filter((o) => o.op === "insert");
    return (
      last(frame.edit.blocks) ??
      last(ops.filter((o) => o.block).map((o) => o.block!)) ??
      last(frame.edit.markup) ??
      last(ops.filter((o) => o.markup).map((o) => o.markup!))
    );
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
  if (!s.subject) return { ...s.preconditions };
  return refreshSubject(s.path, s.subject, s.preconditions, answers);
}

/**
 * {@link refreshPreconditions} for each subject of a bulk submit (spec 7.3,
 * rule 10). An earlier answer is on a subject when its `subject` is that
 * block or its `subjects` hold it.
 */
export function refreshSubjectPreconditions(
  s: Submit,
  answers: readonly OwnAnswer[],
): Record<string, Record<string, string>> | undefined {
  if (!s.subjectPreconditions) return undefined;
  const out: Record<string, Record<string, string>> = {};
  for (const [id, pre] of Object.entries(s.subjectPreconditions)) out[id] = refreshSubject(s.path, id, pre, answers);
  return out;
}

function refreshSubject(
  path: string,
  subject: string,
  pre: Record<string, string>,
  answers: readonly OwnAnswer[],
): Record<string, string> {
  const out = { ...pre };
  for (const field of Object.keys(out)) {
    let last: OwnAnswer | undefined;
    for (const a of answers) {
      const on = a.submit.subject === subject || (a.submit.subjects?.includes(subject) ?? false);
      if (a.outcome.outcome === "stored" && a.submit.path === path && on && a.touches.includes(field)) last = a;
    }
    const token = last && frameBlock(last.outcome.frame, subject)?.v?.[field];
    if (typeof token === "string") out[field] = token;
  }
  return out;
}
