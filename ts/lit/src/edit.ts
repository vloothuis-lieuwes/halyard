/**
 * Local edits of a page for the inspector's edit mode.
 * An edit set belongs to one {@link PageSession}. It changes the label,
 * type or kind, props and decorations of blocks and markup, and the
 * page's lens, and nothing else. The session shows the edited page
 * through {@link PageSession.setOverlay}, and sends no submit while it does.
 * No DOM here.
 */
import { validate, type Block, type Markup, type Page, type PageSession } from "@sourcehaven/halyard";

/** What an edit changes: `type` (block type or markup kind), `label`, `decor`, or `props.<key>`. */
export type Member = string;

/** Stands for a member that is not set. */
const ABSENT: unique symbol = Symbol("absent");
type Value = unknown | typeof ABSENT;

/** One member of an item edit: the value to show and the base value when the edit began. */
interface MemberEdit {
  value: Value;
  base: Value;
}

/** A local change to one block or markup entry. */
export interface ItemEdit {
  kind: "block" | "markup";
  members: Map<Member, MemberEdit>;
}

/** The edits of one page session. */
export interface EditSet {
  items: Map<string, ItemEdit>;
  /** The page's lens: a name, or null for none. Absent: unchanged. */
  lens?: { value: string | null; base: string | null };
}

/** One changed member, for the panel and for copying. */
export interface MemberDiff {
  member: Member;
  /** Absent when the base item has no such member. */
  before?: unknown;
  /** Absent when the edit removes the member. */
  after?: unknown;
  /** The server changed this member since the edit began. */
  conflict?: true;
}

/** The most JSON characters one value of an edit may have. */
export const MAX_EDIT_JSON = 256 * 1024;
/** The deepest nesting one value of an edit may have. */
export const MAX_EDIT_DEPTH = 64;

const sets = new WeakMap<PageSession, EditSet>();
/** Sessions whose live updates go on while they show edits. By default a session with edits holds its stream frames. */
const live = new WeakSet<PageSession>();

/** Whether session holds its live updates while it shows edits (the default). */
export function pausesLive(session: PageSession): boolean {
  return !live.has(session);
}

/** Sets whether session holds its live updates while it shows edits. Turning it off applies the held updates. */
export function setPauseLive(session: PageSession, on: boolean): void {
  if (on) live.delete(session);
  else live.add(session);
  void session.hold(on && !!editsOf(session));
}
const watched = new WeakSet<PageSession>();

/** The edit set of session, or null when it has none. */
export function editsOf(session: PageSession): EditSet | null {
  const s = sets.get(session);
  return s && (s.items.size || s.lens) ? s : null;
}

/** The number of edited items and the lens edit of session. */
export function editCount(session: PageSession): number {
  const s = editsOf(session);
  return s ? s.items.size + (s.lens ? 1 : 0) : 0;
}

/** The item id on page with its kind, or null. */
function itemOf(page: Page | null, id: string): { kind: "block" | "markup"; item: Block | Markup } | null {
  const b = page?.blocks.find((x) => x.id === id);
  if (b) return { kind: "block", item: b };
  const m = page?.markup?.find((x) => x.id === id);
  return m ? { kind: "markup", item: m } : null;
}

/** The value of member of item, or ABSENT. */
function read(item: Block | Markup, kind: "block" | "markup", member: Member): Value {
  const o = item as unknown as Record<string, unknown>;
  if (member === "type") return kind === "block" ? (item as Block).type : (item as Markup).kind;
  if (member === "label" || member === "decor") return o[member] === undefined ? ABSENT : o[member];
  if (member.startsWith("props.")) {
    const props = item.props ?? {};
    const k = member.slice(6);
    return Object.hasOwn(props, k) ? props[k] : ABSENT;
  }
  throw new Error(`halyard: ${member} cannot be edited`);
}

function same(a: Value, b: Value): boolean {
  if (a === ABSENT || b === ABSENT) return a === b;
  return JSON.stringify(a) === JSON.stringify(b);
}

function isDecorList(v: unknown): boolean {
  return Array.isArray(v) && v.every((d) => d !== null && typeof d === "object" && !Array.isArray(d) && typeof (d as { name?: unknown }).name === "string");
}

/** Throws when v is larger or deeper than an edit allows. */
export function checkSize(v: unknown): void {
  const text = JSON.stringify(v);
  if (text !== undefined && text.length > MAX_EDIT_JSON) throw new Error(`the value is larger than ${MAX_EDIT_JSON} characters of JSON`);
  const depth = (x: unknown, d: number): void => {
    if (d > MAX_EDIT_DEPTH) throw new Error(`the value is nested deeper than ${MAX_EDIT_DEPTH} levels`);
    if (x && typeof x === "object") for (const y of Object.values(x)) depth(y, d + 1);
  };
  depth(v, 0);
}

/** Parses JSON text for an edit, within the size limits. Throws with a message for the panel. */
export function parseEditJSON(text: string): unknown {
  if (text.length > MAX_EDIT_JSON) throw new Error(`the text is longer than ${MAX_EDIT_JSON} characters`);
  const v: unknown = JSON.parse(text);
  checkSize(v);
  return v;
}

/**
 * Sets member of item id on the page of session to value, or removes it
 * when value is undefined. A value equal to the base value ends the edit of
 * that member. Throws when the item is not on the page or the value is too
 * large.
 */
export function setMember(session: PageSession, id: string, member: Member, value: unknown): void {
  setMembers(session, id, [[member, value]]);
}

/**
 * Sets several members of item id at once, as {@link setMember} does each.
 * It checks every value first, so either all apply or none, and the page
 * redraws once.
 */
export function setMembers(session: PageSession, id: string, changes: readonly (readonly [Member, unknown])[]): void {
  const found = itemOf(session.base, id);
  if (!found) throw new Error(`halyard: ${id} is not on the page`);
  for (const [member, value] of changes) {
    read(found.item, found.kind, member);
    if (member === "type" && (typeof value !== "string" || value === "")) throw new Error("a type is a non-empty string");
    if (member === "label" && value !== undefined && typeof value !== "string") throw new Error("a label is a string");
    if (member === "decor" && value !== undefined && !isDecorList(value)) throw new Error("decor is a list of objects, each with a string name");
    checkSize(value);
  }
  const set = setOf(session);
  let e = set.items.get(id);
  if (e && e.kind !== found.kind) {
    set.items.delete(id);
    e = undefined;
  }
  for (const [member, value] of changes) {
    const v: Value = value === undefined ? ABSENT : structuredClone(value);
    const prior = e?.members.get(member);
    const base = prior ? prior.base : read(found.item, found.kind, member);
    if (same(v, base)) e?.members.delete(member);
    else {
      if (!e) {
        e = { kind: found.kind, members: new Map() };
        set.items.set(id, e);
      }
      e.members.set(member, { value: v, base });
    }
  }
  if (e && !e.members.size) set.items.delete(id);
  sync(session);
}

/** Sets the page's lens: a name, or null for none. The base lens ends the edit. */
export function setLens(session: PageSession, lens: string | null): void {
  const base = session.base?.lens ?? null;
  const set = setOf(session);
  const from = set.lens ? set.lens.base : base;
  if (lens === from) delete set.lens;
  else set.lens = { value: lens, base: from };
  sync(session);
}

/** Removes the edit of item id. */
export function resetItem(session: PageSession, id: string): void {
  sets.get(session)?.items.delete(id);
  sync(session);
}

/** Removes the lens edit. */
export function resetLens(session: PageSession): void {
  const s = sets.get(session);
  if (s) delete s.lens;
  sync(session);
}

/** Removes every edit of session. */
export function resetAll(session: PageSession): void {
  sets.delete(session);
  sync(session);
}

/** The changed members of item id, with conflicts: empty when it has no edit. */
export function diffOf(session: PageSession, id: string): MemberDiff[] {
  const e = editsOf(session)?.items.get(id);
  if (!e) return [];
  const now = itemOf(session.base, id);
  const out: MemberDiff[] = [];
  for (const [member, m] of e.members) {
    const d: MemberDiff = { member };
    if (m.base !== ABSENT) d.before = m.base;
    if (m.value !== ABSENT) d.after = m.value;
    if (now && now.kind === e.kind && !same(read(now.item, now.kind, member), m.base)) d.conflict = true;
    out.push(d);
  }
  return out;
}

/** The lens edit as a diff, or null. */
export function lensDiff(session: PageSession): MemberDiff | null {
  const l = editsOf(session)?.lens;
  if (!l) return null;
  const d: MemberDiff = { member: "lens" };
  if (l.base !== null) d.before = l.base;
  if (l.value !== null) d.after = l.value;
  if ((session.base?.lens ?? null) !== l.base) d.conflict = true;
  return d;
}

/** The ids of the items of session whose edit the server changed under it. */
export function conflicts(session: PageSession): string[] {
  const s = editsOf(session);
  return s ? [...s.items.keys()].filter((id) => diffOf(session, id).some((d) => d.conflict)) : [];
}

/**
 * Applies edits to page, as a new page; page is not changed. Edits of
 * items that are not on page with the same kind are left out. Only the
 * label, type or kind, props and decorations of items and the page's lens
 * change.
 */
export function apply(page: Page, edits: EditSet): Page {
  const out: Page = { ...page };
  const edit = <T extends Block | Markup>(kind: "block" | "markup", item: T): T => {
    const e = edits.items.get(item.id);
    if (!e || e.kind !== kind) return item;
    const c = { ...item, props: { ...(item.props ?? {}) } } as T & Record<string, unknown>;
    const props = c.props as Record<string, unknown>;
    for (const [member, m] of e.members) {
      if (member === "type") c[kind === "block" ? "type" : "kind"] = m.value;
      else if (member === "label" || member === "decor") {
        if (m.value === ABSENT) delete c[member];
        else (c as Record<string, unknown>)[member] = structuredClone(m.value);
      } else if (member.startsWith("props.")) {
        const k = member.slice(6);
        if (m.value === ABSENT) delete props[k];
        else props[k] = structuredClone(m.value);
      }
    }
    if (item.props === undefined && !Object.keys(props).length) delete c.props;
    return c;
  };
  if (edits.items.size) {
    out.blocks = page.blocks.map((b) => edit("block", b));
    if (page.markup) out.markup = page.markup.map((m) => edit("markup", m));
  }
  if (edits.lens) {
    if (edits.lens.value === null) delete out.lens;
    else out.lens = edits.lens.value;
  }
  return out;
}

function setOf(session: PageSession): EditSet {
  let s = sets.get(session);
  if (!s) {
    s = { items: new Map() };
    sets.set(session, s);
  }
  return s;
}

/** Drops the edits of items the base page no longer has, or has with another kind. */
function prune(session: PageSession): boolean {
  const s = sets.get(session);
  if (!s) return false;
  let dropped = false;
  for (const [id, e] of s.items) {
    if (itemOf(session.base, id)?.kind !== e.kind) {
      s.items.delete(id);
      dropped = true;
    }
  }
  return dropped;
}

/** Sets or clears the session's overlay to match its edit set. */
function sync(session: PageSession): void {
  prune(session);
  const s = editsOf(session);
  if (!s) {
    sets.delete(session);
    if (session.overlaid) session.setOverlay(null);
    // The page catches up with what the server sent while it showed edits.
    void session.hold(false);
    return;
  }
  // Updates wait while the page shows edits, so the page does not change under them.
  if (pausesLive(session)) void session.hold(true);
  session.setOverlay((base) => {
    const shown = apply(base, s);
    // apply changes no id, tree member or action, so this guard should never fire; it keeps a broken edit off the screen.
    if (validate(shown) && !validate(base)) {
      console.warn("halyard inspector: an edit made the page invalid; it is not shown");
      return base;
    }
    return shown;
  });
  if (!watched.has(session)) {
    watched.add(session);
    // A frame may remove an edited item: its edit goes, after the frame is shown.
    session.subscribe(() => {
      if (sets.has(session)) queueMicrotask(() => prune(session) && sync(session));
    });
  }
}

/** The item id as the base page has it, for diffs and copying; null when it is not on the page. */
export function baseItem(session: PageSession, id: string): Block | Markup | null {
  return itemOf(session.base, id)?.item ?? null;
}

/** The item id as shown, with the edits. */
export function shownItem(session: PageSession, id: string): Block | Markup | null {
  return itemOf(session.page, id)?.item ?? null;
}

/** The confirmed page with the edits applied, without pending optimistic changes, for copying. */
export function editedConfirmed(session: PageSession): Page | null {
  const confirmed = session.read()?.page ?? null;
  const s = editsOf(session);
  return confirmed && s ? apply(confirmed, s) : confirmed;
}
