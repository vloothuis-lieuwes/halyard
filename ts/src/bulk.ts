import { isQuote, quoteProblem } from "./marks.js";
import { actionForm, isFormAction, Resolver } from "./resolver.js";
import type { Action, Page, Problem, Submit } from "./types.js";

/** The caps name of a client that offers bulk actions (spec 6.8). */
export const MANY_CAP = "many@1";

/** The most block ids a bulk submit holds (spec 6.8). */
export const MAX_SUBJECTS = 500;

/** Whether a is a bulk action: kind `submit` with `many`, and block level or a drop gesture (spec 6.8). */
export function isBulk(a: Action): boolean {
  // `many` has no effect on a form action (spec 6.8).
  return a.many === true && !isFormAction(a) && a.kind === "submit" && (a.scope.level === "block" || isDrop(a));
}

/** Whether a is a bulk drop (spec 6.4, 6.8). */
export function isBulkDrop(a: Action): boolean {
  return isBulk(a) && isDrop(a);
}

function isDrop(a: Action): boolean {
  return a.scope.level === "gesture" && a.scope.gesture === "drop";
}

/** Whether s matches the grammar of a group key (spec 6.3): 1 to 64 characters from a-z, 0-9, '.', '_' and '-'. */
export function validSelectKey(s: unknown): s is string {
  return typeof s === "string" && /^[a-z0-9._-]{1,64}$/.test(s);
}

/**
 * The group key of block id (spec 6.8), or null when the block is not
 * selectable: no bulk action applies to it. A malformed or absent key reads
 * as "".
 */
export function selectKey(r: Resolver, id: string): string | null {
  if (!r.blockActions(id).some(isBulk)) return null;
  const b = r.page.blocks.find((x) => x.id === id);
  const key = b?.class ? r.page.classes?.[b.class]?.select : undefined;
  return validSelectKey(key) ? key : "";
}

/** A bulk action with its applicable subjects (spec 6.8). */
export interface Applicable {
  action: Action;
  subjects: string[];
}

/**
 * Each bulk action that applies to at least one block in ids, in page order,
 * with the blocks it applies to in the order of ids (spec 6.8). A bulk drop
 * applies to a block with a drop target.
 */
export function bulkActions(r: Resolver, ids: readonly string[]): Applicable[] {
  const out: Applicable[] = [];
  for (const action of r.page.actions ?? []) {
    if (!isBulk(action)) continue;
    const subjects = applicableSubjects(r, action, ids);
    if (subjects.length) out.push({ action, subjects });
  }
  return out;
}

/** The blocks in ids that bulk action a applies to, in the order of ids. For a bulk drop with target, only those that may drop on target. */
export function applicableSubjects(r: Resolver, a: Action, ids: readonly string[], target = ""): string[] {
  return ids.filter((id) => {
    if (isDrop(a)) {
      const ts = r.dropTargets(a.id, id);
      return target ? ts.includes(target) : ts.length > 0;
    }
    return r.blockActions(id).includes(a);
  });
}

/** A drop target with the blocks that may drop on it. */
export interface Zone {
  target: string;
  subjects: string[];
}

/** The drop targets of drop action actionId that at least one block in ids may drop on, in markup order, with those blocks in the order of ids (spec 6.8). */
export function dropZones(r: Resolver, actionId: string, ids: readonly string[]): Zone[] {
  const per = new Map<string, string[]>();
  for (const id of ids)
    for (const t of r.dropTargets(actionId, id)) {
      const l = per.get(t);
      if (l) l.push(id);
      else per.set(t, [id]);
    }
  const out: Zone[] = [];
  for (const m of r.page.markup ?? []) {
    const subjects = per.get(m.id);
    if (subjects) out.push({ target: m.id, subjects });
  }
  return out;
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
 * it breaks the shape rules, then with `unknown_action` when the action is
 * not bulk, when `target` is present iff it is not a bulk drop, or naming
 * the first subject the action does not apply to. Preconditions are not checked.
 * A subject may be a mark (spec 3.1). A quote submit (spec 6.4) with values
 * outside the bounds is refused as `invalid`.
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
    const a = actions.filter((x) => x.id === s.action && isBulk(x)).at(-1);
    if (!a || isBulkDrop(a) !== !!s.target) return unknown(s.subjects[0]);
    for (const id of s.subjects) if (!applicableSubjects(r, a, [id], s.target ?? "").length) return unknown(id);
    return { action: a };
  }
  if (Object.keys(s.subjectPreconditions ?? {}).length) {
    return { problem: { code: "invalid", detail: "Subject preconditions go with subjects." } };
  }
  const subject = s.subject ?? "";
  let candidates: Action[];
  if (s.target) {
    candidates = r.dropTargets(s.action, subject).includes(s.target) ? actions.filter((x) => x.id === s.action).slice(-1) : [];
  } else if (s.field) {
    candidates = r.fieldActions(subject, s.field);
  } else {
    candidates = [...r.blockActions(subject), ...r.markupActions(subject), ...r.markActions(subject)];
    if (subject === "" || subject === page.subject) candidates.push(...r.pageActions());
    // A form action's subject is its form, wherever it is drawn (spec 6.5):
    // only the form's actions match it.
    candidates = candidates.filter((x) => !isFormAction(x));
    candidates.push(...r.formActions(subject));
  }
  const a = candidates.find((x) => x.id === s.action && x.kind === "submit");
  if (!a) return unknown(s.subject);
  if (isQuote(a)) {
    const path = quoteProblem(s.values);
    if (path) return { problem: { code: "invalid", path, ...(s.subject ? { subject: s.subject } : {}), detail: "The quote is not valid." } };
  }
  const bad = checkChange(r, a, s);
  return bad ? { problem: bad } : { action: a };
}

/**
 * Refuses a submit of a form action with a value whose name is not an input
 * of the form, naming the first such name in code-point order (spec 6.5),
 * and a change of an autosave action with no values (spec 6.5.4). A client
 * that does not know `commit` sends the whole form, so several inputs and
 * readonly inputs pass; the data source never writes a readonly input. Null
 * for any other submit.
 */
function checkChange(r: Resolver, a: Action, s: Submit): Problem | null {
  const form = actionForm(a);
  if (!form) return null;
  const subject = s.subject ? { subject: s.subject } : {};
  const names = Object.keys(s.values ?? {}).sort((x, y) => (x < y ? -1 : x > y ? 1 : 0));
  if (names.length === 0 && r.autosaveAction(form)?.id === a.id) return { code: "invalid", ...subject, detail: "A change sends an input." };
  const inputs = r.formInputs(form) ?? [];
  const bad = names.find((n) => !inputs.some((i) => i.props.name === n));
  if (bad === undefined) return null;
  const path = "/values/" + bad.replaceAll("~", "~0").replaceAll("/", "~1");
  return { code: "invalid", path, ...subject, detail: "This form has no such input." };
}

function bulkShape(s: Submit): string {
  const ids = s.subjects ?? [];
  if (ids.length > MAX_SUBJECTS) return "Too many subjects.";
  if (s.subject || s.field || Object.keys(s.preconditions ?? {}).length > 0)
    return "Subjects go without subject, field and preconditions.";
  const seen = new Set<string>();
  for (const id of ids) {
    if (typeof id !== "string" || id === "" || seen.has(id)) return "Subjects must be distinct block ids.";
    seen.add(id);
  }
  for (const id of Object.keys(s.subjectPreconditions ?? {}))
    if (!seen.has(id)) return "Subject preconditions name a subject that is not sent.";
  return "";
}
