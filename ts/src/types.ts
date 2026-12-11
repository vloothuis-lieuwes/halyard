import { parseTypeName } from "./typename.js";

/** Core version this package implements. */
export const VERSION = "2.1";

/** The data of a type, as its manifest declares. The core reads no key inside it. */
export type Props = Record<string, unknown>;

/** One screen's content (spec 2). */
export interface Page {
  halyard: string;
  path: string;
  title: string;
  subject?: string;
  position: string;
  lens?: string;
  props?: Props;
  blocks: Block[];
  markup?: Markup[];
  links?: Link[];
  actions?: Action[];
  classes?: Record<string, Class>;
  warnings?: Problem[];
  /** Short facts about the page, shown with the title (spec 2.2). Read them with `pageFacts`. */
  facts?: Fact[];
  /** The regions of this screen (spec 10.2). Absent: the shell's. Empty: none. */
  regions?: Region[];
  /** The path of this screen's menu page (spec 10.6). Absent: the shell's. Ignored on a region or menu page. */
  menu?: string;
  /** Decorations of the page, drawn with its title where it heads the screen (spec 20.4). */
  decor?: Decoration[];
}

/** The state a value is in, for emphasis (spec 17). An unknown tone reads as `neutral`. */
export type Tone = "neutral" | "info" | "active" | "waiting" | "success" | "warning" | "danger";

/** The values of the enum tone, in manifest order (spec 17). */
export const TONES: readonly Tone[] = ["neutral", "info", "active", "waiting", "success", "warning", "danger"];

/**
 * One short fact about a page, shown with its title (spec 2.2, 17): a
 * `halyard.field` without `field`, plus `tone` and `action`. As sent; read
 * the facts a client shows with `pageFacts`.
 */
export interface Fact {
  label: string;
  /** States the fact on its own. Never empty. */
  value: string;
  kind?: string;
  raw?: string;
  currency?: string;
  /** Absent: `neutral`. */
  tone?: Tone | (string & {});
  /** The id of a page action of scope level `page` that the fact runs. Absent or "": none. */
  action?: string;
}

/** One region entry (spec 10.2.1): a place beside the screen where the client shows live pages. */
export interface Region {
  /** Unique in the list; matches `[a-z][a-z0-9-]*`. Actions name it. */
  id: string;
  /** A region type name, sent only when the caps hold it. */
  type: string;
  /** The page the region shows when its region stack is empty. */
  path?: string;
  props?: Props;
}

/** One item on a page (spec 3). */
export interface Block {
  id: string;
  type: string;
  label?: string;
  /** Pairs the item with the same thing on another page (spec 4.5). Only a string is a key. */
  match?: unknown;
  props?: Props;
  class?: string;
  v?: Record<string, string>;
  decor?: Decoration[];
  /** Passages of the block's text (spec 3.1). Read them with `marks`. */
  marks?: unknown;
}

/** A stand-off annotation over a range of blocks (spec 4). */
export interface Markup {
  id: string;
  kind: string;
  label?: string;
  /** Pairs the item with the same thing on another page (spec 4.5). Only a string is a key. */
  match?: unknown;
  parent?: string;
  start?: string;
  end?: string;
  at?: string;
  props?: Props;
  /** Version tokens per field, for the preconditions of a form action (spec 4, 6.5). */
  v?: Record<string, string>;
  decor?: Decoration[];
}

/** A presentation effect on a block or markup (spec 20). A client may always ignore one. */
export interface Decoration {
  name: string;
  props?: Props;
}

/** A typed edge between two blocks (spec 5). */
export interface Link {
  id: string;
  kind: string;
  label?: string;
  from: string;
  to: string;
  props?: Props;
}

/** Scope levels (spec 6.2). */
export type Level = "page" | "markup" | "block" | "field" | "mark" | "gesture";

/** Core gestures (spec 6.4). */
export type Gesture = "drop" | "drag" | "quote";

/** A selector: every member must match (spec 6.2). */
export type Selector = Record<string, unknown>;

/** One id or a selector. */
export type Target = string | Selector;

/** Where an action applies (spec 6.2). */
export interface Scope {
  level: Level | (string & {});
  target?: Target | null;
  field?: string;
  gesture?: Gesture | (string & {});
}

/**
 * What an action does (spec 6.1.1): a core word (`open`, `submit`,
 * `dismiss`) or a vocabulary kind, a type name such as `permission@1`.
 */
export type ActionKind = "open" | "submit" | "dismiss" | (string & {});

/** The core action kinds (spec 6.1.1). */
export const CORE_KINDS: readonly string[] = ["open", "submit", "dismiss"];

/**
 * Something the user may do (spec 6.1). Members other than the shared ones
 * belong to kinds; a client ignores a member on the wrong kind.
 */
export interface Action {
  id: string;
  /** Required on the wire. A client does not offer an action whose kind it does not run. */
  kind: ActionKind;
  label: string;
  help?: string;
  weight?: "main" | "other" | "decline" | "danger" | (string & {});
  scope: Scope;
  /** A keyboard hint. Does not apply to vocabulary kinds (spec 6.1.4). */
  key?: string;
  /** Kind submit: a question asked before sending (spec 6.1.5). */
  confirm?: string;
  /** Kind `submit`. */
  touches?: string[];
  /** Kind `submit`. */
  optimistic?: "move" | "set" | (string & {});
  /** Kind `submit`: how the client sends this action's submits (spec 7.3): `queue` (default) or `any`. */
  order?: "queue" | "any" | (string & {});
  /** Kind `submit` with `form`: `change` sends each kept change on its own, with no button (spec 6.5.4). Absent or any other value: a button. */
  commit?: "change" | (string & {});
  /** Kinds `open` (required) and `dismiss`. Takes placeholders (spec 6.6). */
  to?: string;
  /** Kinds `open` and `dismiss`: how to open `to` (spec 10.1). Absent or unknown: `drill`. */
  intent?: Intent;
  /** Kind `dismiss`: the path to go back to. Takes placeholders (spec 6.6). */
  until?: string;
  /** Kind `open`: the id of a region to open `to` in (spec 10.2.3). */
  region?: string;
  /** Kind `open`: the client may fetch the filled `to` early (spec 10.3). Absent: no prefetch. */
  prefetch?: PrefetchLevel;
  /**
   * Kinds `submit` and `open`: the id of a form on the same page whose
   * inputs the action sends (spec 6.5). With it, the action is a form action
   * and its subject is that form, wherever its scope draws it.
   */
  form?: string;
  /** A bulk action: may be submitted with `subjects` (spec 6.8). Sent only when the caps hold `many@1`. */
  many?: boolean;
  props?: Props;
}

/** How to open a path (spec 10.1). */
export type Intent = "drill" | "task" | "replace" | (string & {});

/** One entry of a client's stack of screens (spec 10.1). Absent intent: `drill`. */
export interface Screen {
  path: string;
  intent?: Intent;
}

/** One option of a choice input. */
export interface Choice {
  value: string;
  label: string;
}

/** A shared set of capabilities (spec 6.3). */
export interface Class {
  actions?: string[];
  edit?: string[];
  drop?: string[];
  /** The group key for bulk selection (spec 6.3, 6.8). */
  select?: string;
}

/** A refusal or a warning (spec 8). */
export interface Problem {
  code: string;
  path?: string;
  subject?: string;
  detail?: string;
}

/** A request to perform an action (spec 7). */
export interface Submit {
  path: string;
  position: string;
  action: string;
  subject?: string;
  target?: string;
  field?: string;
  values?: Record<string, unknown>;
  preconditions?: Record<string, string>;
  /** The client's stack, oldest first; the last entry is this screen (spec 10.1). */
  stack?: Screen[];
  /** The block ids of a bulk submit, instead of `subject` (spec 6.8). */
  subjects?: string[];
  /** For each subject of a bulk submit, its preconditions (spec 6.8). */
  subjectPreconditions?: Record<string, Record<string, string>>;
}

/** The answer to a submit (spec 7.2). */
export interface Outcome {
  outcome: "stored" | "refused";
  refused?: Problem[];
  warnings?: Problem[];
  frame?: Frame;
  to?: string;
  /** A block or markup id to select after applying `frame`. */
  focus?: string;
  /** The item a create page made, for the relation input that opened it (spec 6.5.2). */
  choice?: Choice;
  /** How to open `to` (spec 10.1). */
  intent?: Intent;
  /** Dismiss the screen the submit came from (spec 10.1). */
  dismiss?: boolean;
  /** With `dismiss`: the path to go back to. */
  until?: string;
  /** What a stored write did, for announcement and logs (spec 7.2). Clean it with {@link cleanNotice} before use. */
  notice?: string;
}

/** Brings a page up to date (spec 9). Exactly one of page, patch, edit, reload and gone is set. */
export interface Frame {
  position: string;
  base?: string;
  page?: Page;
  patch?: Patch;
  /** Structural changes (spec 9.1). Sent only when the caps hold `edit@1`. */
  edit?: Edit;
  reload?: boolean;
  /** The page is no longer available; the client shows this and does not reconnect. */
  gone?: Problem;
}

/** In-place changes (spec 9). */
export interface Patch {
  blocks?: Block[];
  markup?: Markup[];
  classes?: Record<string, Class>;
}

/** Structural changes (spec 9.1): ops on the tree, then replacements as in a patch. */
export interface Edit {
  ops?: Op[];
  blocks?: Block[];
  markup?: Markup[];
  classes?: Record<string, Class>;
}

/** One tree operation of an edit (spec 9.1). Absent `into` is the root; absent `after` is the first place. */
export interface Op {
  op: "insert" | "remove" | "move" | (string & {});
  id?: string;
  block?: Block;
  markup?: Markup;
  into?: string;
  after?: string;
}

/** What a client loads first (spec 10). */
export interface Shell {
  halyard: string;
  title: string;
  home?: string;
  /** The path of the menu page (spec 10.6). */
  menu?: string;
  /** The regions of screens whose page declares none (spec 10.2). */
  regions?: Region[];
  /** The language of the user's interface, as a BCP 47 tag such as `nl` (spec 10). */
  lang?: string;
  /** The user's time zone, as an IANA name such as `Europe/Amsterdam` (spec 10). */
  timeZone?: string;
  /** The path of a page that finds items by text (spec 10.5). */
  search?: string;
}

/** Returns a deep copy of a JSON value. */
export function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T;
}

/** Returns the label of a block or markup, or its id when the label is empty. */
export function nameOf(x: { id: string; label?: string }): string {
  return x.label || x.id;
}

/** Reports whether markup is layout: it has no label (spec 4). */
export function isLayout(m: { label?: string }): boolean {
  return !m.label;
}

/** Returns the label of a link, or the name part of its kind when the label is empty. */
export function linkName(l: Link): string {
  return l.label || (parseTypeName(l.kind)?.name ?? l.kind);
}

/** How early a client may fetch a path (spec 10.3). Any other value on the wire means no prefetch. */
export type PrefetchLevel = "intent" | "visible";
