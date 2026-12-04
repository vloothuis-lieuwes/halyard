import { Resolver } from "./resolver.js";
import type { Action, Page, Problem, Submit } from "./types.js";

/** The caps name of a client that offers bulk actions (spec 6.8). */
export const MANY_CAP = "many@1";

/** The most block ids a bulk submit holds (spec 6.8). */
export const MAX_SUBJECTS = 500;

/** Whether a is a bulk action: block level, submit and many (spec 6.8). */
export function isBulk(a: Action): boolean {
  return a.many === true && a.kind === "submit" && a.scope.level === "block";
}

/** The bulk actions that apply to every block in ids, in page order (spec 6.8). Empty for no ids. */
export function bulkActions(r: Resolver, ids: readonly string[]): Action[] {
  if (ids.length === 0) return [];
  const rest = ids.slice(1).map((id) => r.blockActions(id));
  return r.blockActions(ids[0]!).filter((a) => isBulk(a) && rest.every((l) => l.includes(a)));
}

/** The result of {@link check}: the action, or the refusal. */
export type CheckResult = { action: Action; problem?: undefined } | { action?: undefined; problem: Problem };

const unknown = (subject: string | undefined): CheckResult => ({
  problem: { code: "unknown_action", ...(subject ? { subject } : {}), detail: "This action is not available." },
});

/**
 * Re-resolves a submit against the page as the server now builds it (spec
 * 7.1, rules 1 and 2), for a server written in TypeScript. A submit with
 * `subjects` is a bulk submit (spec 6.8): it is refused with `invalid` when
 * it breaks the shape rules, and with `unknown_action` naming the first
 * subject the bulk action does not apply to. Preconditions are not checked.
 */
export function check(page: Page, s: Submit): CheckResult {
  let r: Resolver;
  try {
    r = new Resolver(page);
  } catch {
    return { problem: { code: "invalid", detail: "The page is invalid." } };
  }
  const actions = page.actions ?? [];
  if (s.subjects?.length) {
    const bad = bulkShape(s);
    if (bad) return { problem: { code: "invalid", detail: bad } };
    const a = actions.find((x) => x.id === s.action && isBulk(x));
    for (const id of s.subjects) if (!a || !r.blockActions(id).some((x) => x.id === a.id)) return unknown(id);
    return { action: a! };
  }
  const subject = s.subject ?? "";
  let candidates: Action[];
  if (s.target) {
    candidates = r.dropTargets(s.action, subject).includes(s.target) ? actions.filter((x) => x.id === s.action).slice(-1) : [];
  } else if (s.field) {
    candidates = r.fieldActions(subject, s.field);
  } else {
    candidates = [...r.blockActions(subject), ...r.markupActions(subject)];
    if (subject === "" || subject === page.subject) candidates.push(...r.pageActions());
  }
  const a = candidates.find((x) => x.id === s.action && x.kind === "submit");
  return a ? { action: a } : unknown(s.subject);
}

function bulkShape(s: Submit): string {
  const ids = s.subjects ?? [];
  if (ids.length > MAX_SUBJECTS) return "Too many subjects.";
  if (s.subject || s.target || s.field || Object.keys(s.preconditions ?? {}).length > 0)
    return "Subjects go without subject, target, field and preconditions.";
  const seen = new Set<string>();
  for (const id of ids) {
    if (typeof id !== "string" || id === "" || seen.has(id)) return "Subjects must be distinct block ids.";
    seen.add(id);
  }
  return "";
}
