/** Core version this package implements. */
export const VERSION = "1.0";

/** Display properties. The core reads `title`, `text` and `fields`. */
export type Props = Record<string, unknown>;

/** Vocabulary data the core does not interpret. */
export type Facets = Record<string, unknown>;

/** A vocabulary and its version. */
export interface Use {
  name: string;
  version: string;
}

/** One entry of `props.fields`. */
export interface Field {
  field?: string;
  label: string;
  value: string;
}

/** One screen's content (spec 2). */
export interface Page {
  halyard: string;
  path: string;
  title: string;
  subject?: string;
  position: string;
  uses?: Use[];
  lens?: string;
  facets?: Facets;
  blocks: Block[];
  markup?: Markup[];
  links?: Link[];
  actions?: Action[];
  classes?: Record<string, Class>;
  warnings?: Problem[];
}

/** One item on a page (spec 3). */
export interface Block {
  id: string;
  type: string;
  props?: Props;
  facets?: Facets;
  class?: string;
  v?: Record<string, string>;
}

/** A stand-off annotation over a range of blocks (spec 4). */
export interface Markup {
  id: string;
  kind: string;
  parent?: string;
  start?: string;
  end?: string;
  at?: string;
  axis?: "row" | "column" | (string & {});
  props?: Props;
}

/** A typed edge between two blocks (spec 5). */
export interface Link {
  id: string;
  kind: string;
  from: string;
  to: string;
  props?: Props;
}

/** Scope levels (spec 6.2). */
export type Level = "page" | "markup" | "block" | "field" | "gesture";

/** Core gestures (spec 6.4). */
export type Gesture = "drop" | "drag";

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

/** Something the user may do (spec 6.1). */
export interface Action {
  id: string;
  label: string;
  help?: string;
  weight?: "main" | "other" | "decline" | (string & {});
  scope: Scope;
  key?: string;
  form?: Input[];
  touches?: string[];
  optimistic?: "move" | "set" | (string & {});
  to?: string;
  submit?: boolean;
  facets?: Facets;
}

/** One form input (spec 6.5). */
export interface Input {
  name: string;
  label: string;
  type: "text" | "longtext" | "choice" | "multichoice" | "date" | "number" | "boolean" | (string & {});
  required?: boolean;
  value?: unknown;
  choices?: Choice[];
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
}

/** Brings a page up to date (spec 9). Exactly one of page, patch, reload and gone is set. */
export interface Frame {
  position: string;
  base?: string;
  page?: Page;
  patch?: Patch;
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

/** What a client loads first (spec 10). */
export interface Shell {
  halyard: string;
  title: string;
  home?: string;
  nav: NavItem[];
}

/** One navigation entry. */
export interface NavItem {
  label: string;
  path: string;
  group?: string;
}

/** Returns a deep copy of a JSON value. */
export function clone<T>(v: T): T {
  return JSON.parse(JSON.stringify(v)) as T;
}

/** Returns `props.title`, or "" when it is not a string. */
export function propTitle(p: Props | undefined): string {
  return typeof p?.["title"] === "string" ? p["title"] : "";
}

/** Returns `props.text`, or "" when it is not a string. */
export function propText(p: Props | undefined): string {
  return typeof p?.["text"] === "string" ? p["text"] : "";
}

/** Returns `props.fields`, skipping malformed entries. */
export function propFields(p: Props | undefined): Field[] {
  const raw = p?.["fields"];
  if (!Array.isArray(raw)) return [];
  const str = (v: unknown): string => (typeof v === "string" ? v : "");
  return raw
    .filter((r): r is Record<string, unknown> => typeof r === "object" && r !== null && !Array.isArray(r))
    .map((r) => ({ field: str(r["field"]), label: str(r["label"]), value: str(r["value"]) }));
}
