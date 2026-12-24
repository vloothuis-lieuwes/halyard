import type { FormActionPresentation, FormPresentation } from "./presentation.js";
import {
  baseline,
  Catalog,
  decorFor,
  type Decorated,
  type SuggestChoice,
  type SuggestEntry,
  type SuggestQuery,
  EDIT_CAP,
  NAV_CAP,
  parseTypeName,
  type Action,
  type Block,
  type DecodeResult,
  type Kind,
  type Link,
  type Manifest,
  type Mark,
  type Markup,
  type OptimisticKind,
  type Page,
  type Outcome,
  type Performance,
  type Problem,
  type Props,
  type QuoteValues,
  type RegionRule,
  type Resolver,
  type TreeNode,
} from "@sourcehaven/halyard";
import { appInputType, BASELINE_ENTRY, BASELINE_FORM, BASELINE_INPUT, BASELINE_RELATED, BASELINE_SECTION, BASELINE_VOCABULARY } from "@sourcehaven/halyard";
import type { TemplateResult } from "lit";
import type { DirectiveResult } from "lit/directive.js";
import type { OpenMode } from "./context.js";
import type { FileTransport } from "./files.js";

/** What a renderer returns: a Lit template, a string, or nothing. */
export type View = TemplateResult | string | typeof import("lit").nothing;

/** Decodes the props of one type, as `halyard gen -ts` writes. */
export type Decode<P> = (props: unknown) => DecodeResult<P>;

/**
 * What a registered input control gets (spec 6.5): a control for an app
 * input type, or one that replaces the core control of `text`, `longtext`
 * with a format, `date` or `multichoice` (see {@link Renderers.input}).
 */
export interface InputControl {
  /** Palette token for a decorated option, when the client supplies one. */
  choiceColor?(value: string): string | null;
  /** The id for the control's focusable element, so the label names it and core can focus it. */
  id: string;
  /** The id of the label element. A control whose focusable element is not an `<input>` or `<textarea>`, and every `multichoice` control, sets `aria-labelledby` to it. */
  labelId: string;
  /** The value of `data-hy-input-part` for a part of the control drawn outside its template. */
  part: string;
  /** The input block's label. */
  label: string;
  /** The decoded props of the input block. */
  props: baseline.InputV1;
  /**
   * The text to show: the draft, or the server value. It changes when the
   * draft is dropped (Escape), cleared after a save, or the page changes.
   * Replace the editor's content only when it differs from the text you
   * last passed to {@link set}, so the caret and undo history survive.
   */
  value: string;
  /**
   * For `multichoice`: the chosen values, the draft or the server's, in the
   * order given. Like {@link value}, it changes when the draft is dropped,
   * cleared after a save, or the page changes. Empty for other types.
   */
  values: readonly string[];
  /**
   * True for a read-only input of an app type (spec 6.5): show the value and
   * let the user change nothing. {@link set}, {@link setValues},
   * {@link keep} and {@link enter} then do nothing. A read-only input of a
   * core type keeps the core display, so its control never sees true.
   */
  readonly: boolean;
  /**
   * Records the draft. Call it only for changes the user made, never when
   * the editor loads or reformats the text: a call with the shown text and
   * no draft does nothing. Call it before {@link keep}, {@link enter} or
   * focus leaving, so the last edit is in the draft.
   *
   * A `date` control passes `YYYY-MM-DD`, empty, or the text the user typed
   * when it is not a date, which the form then refuses to send (spec 6.5).
   * A `multichoice` control calls {@link setValues} instead; there `set`
   * does nothing.
   */
  set(value: string): void;
  /**
   * For `multichoice`: records the chosen choice values as the draft, as
   * {@link set} does for text. The draft keeps choice values only, once
   * each, in choice order. A call with the shown list and no draft does
   * nothing. Other types ignore it.
   */
  setValues(values: readonly string[]): void;
  /** Keeps the input in an autosave form, as a pick does (spec 6.5.4). */
  keep(): void;
  /**
   * What Enter does in a one-line input (spec 6.5.4): keeps the input in an
   * autosave form, else runs the form's main action when it has exactly
   * one. Call it on Enter for
   * `text`, and on Cmd or Ctrl Enter for `longtext`, then prevent the key's
   * default.
   */
  enter(): void;
  /** The suggestions of a Markdown input (spec 6.5.2), or null when it has none. */
  suggest: InputSuggest | null;
  /**
   * The input block's decorations that this client draws (spec 20.3), in
   * order, with props decoded, so a control can draw one its vocabulary
   * defines for its type (spec 6.5).
   */
  decor: readonly Decorated[];
}

/**
 * The suggestions of a Markdown input (spec 6.5.2), for a control that
 * replaces the core one. The control draws the list and inserts the pick.
 */
export interface InputSuggest {
  /** The usable entries, in order (spec 6.5.2). */
  readonly entries: readonly SuggestEntry[];
  /**
   * The query at the caret: `before` is the text from the start of the
   * caret's text block (a paragraph, or the whole text in a plain editor)
   * up to the caret. Null when there is none. `start` counts code points in
   * `before`: replace from there to the caret with the pick's `insert`,
   * parsed as inline Markdown.
   */
  query(before: string): SuggestQuery | null;
  /**
   * The choices for q, after the core pause in typing (none for an empty
   * query). Resolves null when a newer call, or signal, replaced it; else
   * at most 50 choices, `[]` when the fetch failed.
   */
  choices(q: SuggestQuery, signal?: AbortSignal): Promise<SuggestChoice[] | null>;
}

/** Where a registered control applies (see {@link Renderers.input}). */
export interface InputOptions {
  /** For `longtext`: `markdown` or an app format (`x-...`). Absent: plain `longtext`. */
  format?: string;
  /**
   * For `boolean`: the type name of a decoration. The control draws only
   * boolean inputs that carry this decoration and whose decoration this
   * client draws (spec 20.3); every other boolean keeps the core checkbox.
   */
  decor?: string;
}

/**
 * A registered input control. Draw the focusable element with
 * {@link InputControl.id}. A one-line control for text or an app type may
 * use an `<input>`: its bubbling `input` events set the draft. Any other
 * control, and every `date` and `multichoice` control, calls
 * {@link InputControl.set} or {@link InputControl.setValues}, which also
 * applies a form that applies as the user types (spec 6.5.1); it calls {@link InputControl.keep} after a pick
 * or a toggle (spec 6.5.4). Keys the control handles itself, such as Enter
 * or Escape while its own list is open, must call `preventDefault`. Keep
 * every focusable part inside the drawn template, or mark a part drawn
 * elsewhere, such as a list attached to the body, with the attribute
 * `data-hy-input-part` set to {@link InputControl.part}, so moving into it
 * is not leaving the input; return focus to the editor when it closes.
 */
export type InputRenderer = (c: InputControl) => TemplateResult;

/** Options of {@link BlockItem.perform}. */
export interface PerformOptions {
  /** The field of a field action. */
  field?: string;
  /** The markup id of a drop target. */
  target?: string;
  /** The values of a quote submit, such as {@link QuoteValues} (spec 6.4). Without them, the quote twin takes the user's text selection in the block, if any. Other actions ignore them. */
  values?: Record<string, unknown>;
}

/** A mark of a block with the actions that apply to it (spec 3.1). */
export interface MarkItem {
  mark: Mark;
  actions: Action[];
}

/** What renderers may do on a page. The page context implements it; renderers never see the client or token. */
export interface Host {
  blockActions(id: string): Action[];
  markupActions(id: string): Action[];
  fieldActions(id: string, field: string): Action[];
  pageActions(): Action[];
  /** Whether a registered form action presentation hides form action a for the current draft. A renderer that draws form actions leaves such an action out. */
  formActionHidden?(a: Action): boolean;
  /** Group named sections and separate destructive actions in overflow menus. */
  menuItems?(actions: Action[], draw: (action: Action) => View, extra?: View): View;
  /** The kept marks of block id, in mark order, each with its actions (spec 3.1). */
  marks(id: string): MarkItem[];
  /** Activates drawn marks, by id: runs the only action of the only mark, or lets the user pick a mark and an action. */
  openMarks(ids: readonly string[]): void;
  /**
   * The block's `text` drawn with its marks, in an element the user can
   * quote from. Use it where a view shows the text as is.
   */
  markedText(block: Block): View;
  /**
   * A directive for the element that shows block id's displayed text, so the
   * floating quote button works there (spec 6.4). Put `data-hy-text` on the
   * same element. For views that draw the text themselves, such as Markdown.
   */
  quoteTarget(id: string): DirectiveResult;
  /** Sends the quote submit of block id with values, and resolves to its outcome; null when the block has no quote action, the user cancelled, or it failed. */
  quote(id: string, values: QuoteValues): Promise<Outcome | null>;
  perform(action: Action, subject: string | undefined, opts?: PerformOptions): void;
  /** Opens a page path: on top (default), in place of the current screen, or as a new stack. */
  open(path: string, mode?: OpenMode): void;
  /**
   * Opens the path query form action builds on form id from values, as the
   * core form does (spec 6.5.1): a same-page query updates the page in
   * place, also in a region, and `region` opens it in a region (10.2.3).
   * Call it only on the user's input. It does nothing when the action is
   * not a query form action of that form on this page.
   */
  openQuery(action: Action, form: string, values: Record<string, unknown>): void;
  /** The URL of a page path for a real link, or null. Use it only through {@link Host.link}. */
  href(path: string): string | null;
  /** A real link to a page path: a plain click opens it in place, a modified click is left to the browser. Text only when there is no URL. */
  link(path: string, content: View, mode?: OpenMode, cls?: string): View;
  /** The URL a navigation action leads to from subject, or null. */
  actionHref(action: Action, subject: string): string | null;
  /** The resolver of the shown page, for drop targets, fill and query. Null when the page is invalid. */
  resolver(): Resolver | null;
  /** Submits an action and resolves to its outcome. It asks the action's `confirm` question first. Null: the user cancelled, or it could not be sent. */
  submit(action: Action, perf: Performance): Promise<Outcome | null>;
  /** Whether a submit of the action, or for the subject ("" is the page), waits for its outcome. */
  running(actionId: string): boolean;
  busy(subject: string): boolean;
  /** The selected id, or "". Setting it selects a block or markup (vocabulary selection rules). */
  selection(): string;
  select(id: string): void;
  /** The blocks chosen for a bulk action, and the bulk actions of the page (spec 6.8). */
  chosen(): readonly string[];
  choose(id: string, on: boolean): void;
  manyActions(): Action[];
  /** The bar of the bulk choice: the count, the bulk actions that apply to all chosen blocks, and a way to clear. Nothing when none is chosen. */
  bulkBar(): View;
  /** Refusals and warnings of the page, as the list layout draws them. */
  notices(): View;
  /** The path of the current screen, for active menu entries. */
  current(): string;
  /**
   * Whether the app draws a head of the menu above this page: true only for
   * the menu page in the app's sidebar or menu view (spec 10.6). There it
   * shows the app's name. A lens may offer head, while it draws the page,
   * to show in place of the name; when this returns true, the app draws it
   * and the lens leaves it out of the page. The last offer of a draw wins.
   */
  menuHead(head?: MenuHead): boolean;
  /**
   * Where the app draws this page when it is the menu page (spec 10.6):
   * `side` in the sidebar, `top` in the bar at the top of the window,
   * `narrow` in the menu view of a narrow window. Null for any other page.
   */
  menuPlacement(): MenuPlacement | "narrow" | null;
  /** How files move, or null when the app has none. */
  files(): FileTransport | null;
  /** The URL of a server path for an image, or null. */
  asset(path: string): string | null;
  /** Marks form id as having unsaved edits, or not. */
  dirty(id: string, on: boolean): void;
  /** The generic view of a block: label, then every declared prop. */
  generic(block: Block): View;
  /** The view of an input block: label, control, help and message (spec 6.5). */
  input(block: Block): View;
  /** One field line of block id, with its field actions. */
  field(id: string, f: baseline.Field): View;
  /** The row of a block as the list layout draws it, for lenses. */
  row(block: Block): View;
  /**
   * A block drawn with its registered view inside its decorations, without the list row; unsupported when no view draws it. For lenses that place blocks themselves.
   * The client knows the elements it draws as this block, for focus, keys and the inspector, with no attribute from the view.
   */
  block(block: Block): View;
  problems(): Problem[];
  warnings(): Problem[];
  takeFocus(): string | null;
  /** Redraws the screen, for renderers that keep their own state. */
  update(): void;
  /** Blocks and markup as the list layout draws them. */
  tree(nodes: TreeNode[]): View;
  /** The links of the page as the list layout draws them. */
  links(): View;
  /** The current step of a deck, kept with the screen. A focus sets `id`. */
  deck(): { id: string; at: number };
  /** Whether the screen is presented over the whole app, or null when it cannot be. */
  presenting(): boolean | null;
  /** Starts presenting. Call it only from a user's own action. */
  present(): void;
}

/** A block as a renderer sees it. Show server text only through Lit text bindings. */
export class BlockItem<P> {
  constructor(
    readonly block: Block,
    readonly props: P,
    readonly host: Host,
  ) {}

  get id(): string {
    return this.block.id;
  }

  /** The block's name: its label, or undefined when it has none. Never the id (spec 3). */
  get name(): string | undefined {
    return this.block.label || undefined;
  }

  /** The block's actions, including the twins of gestures. */
  get actions(): Action[] {
    return this.host.blockActions(this.block.id);
  }

  /** The kept marks of the block with their actions (spec 3.1). */
  get marks(): MarkItem[] {
    return this.host.marks(this.block.id);
  }

  /** The actions on one field of the block. */
  fieldActions(field: string): Action[] {
    return this.host.fieldActions(this.block.id, field);
  }

  /** Runs an action of this block: opens it, asks for its form or target, or submits it. */
  perform(action: Action, opts?: PerformOptions): void {
    this.host.perform(action, this.block.id, opts);
  }

  /** Opens a page path. */
  open(path: string): void {
    this.host.open(path);
  }

  /** The generic view of this block. */
  generic(): View {
    return this.host.generic(this.block);
  }

  /** One field line with its field actions. */
  field(f: baseline.Field): View {
    return this.host.field(this.block.id, f);
  }
}

/** A markup entry as a renderer sees it. The layout draws its children. */
export class MarkupItem<P> {
  constructor(
    readonly markup: Markup,
    readonly props: P,
    readonly host: Host,
  ) {}

  get id(): string {
    return this.markup.id;
  }

  /** The markup's label, or undefined for layout markup. Never the id (spec 3). */
  get name(): string | undefined {
    return this.markup.label || undefined;
  }

  get actions(): Action[] {
    return this.host.markupActions(this.markup.id);
  }

  perform(action: Action): void {
    this.host.perform(action, this.markup.id);
  }
}

/** Class names and number variables for a placed container or cell (see {@link Renderers.place}). */
export interface PlaceStyle {
  /** Space-separated class names, each matching `[a-z][a-z0-9-]*`. Others are dropped. */
  class?: string;
  /** CSS custom properties: names start with `--`, values are finite numbers. Others are dropped. */
  vars?: Readonly<Record<string, number>>;
}

/** Where a placement puts markup's children: the container, and one entry per child in order. */
export interface Placement extends PlaceStyle {
  cells?: readonly (PlaceStyle | undefined)[];
}

/** Markup whose children a placement places: its props and its children's tree nodes, with their decorations. */
export class PlaceItem<P> {
  constructor(
    readonly markup: Markup,
    readonly props: P,
    readonly children: readonly TreeNode[],
  ) {}
}

/** A link as a renderer sees it, with the labels of its ends. */
export class LinkItem<P> {
  constructor(
    readonly link: Link,
    readonly props: P,
    readonly from: string,
    readonly to: string,
    readonly host: Host,
  ) {}
}

/** A page as a lens sees it. */
export class LensItem<P> {
  constructor(
    readonly page: Page,
    readonly props: P,
    /** The resolved tree of blocks and markup. */
    readonly root: TreeNode,
    readonly host: Host,
  ) {}

  /** The row the registry draws for a block, with its actions and decorations. */
  row(block: Block): View {
    return this.host.row(block);
  }

  get pageActions(): Action[] {
    return this.host.pageActions();
  }

  /** Problems of the last refused submit. Show them, as spec 7.3 requires. */
  get problems(): Problem[] {
    return this.host.problems();
  }

  /** Warnings of the last stored submit and of the page. */
  get warnings(): Problem[] {
    return this.host.warnings();
  }

  /** The id the last outcome asked to select, cleared once taken. */
  takeFocus(): string | null {
    return this.host.takeFocus();
  }

  perform(action: Action, subject?: string, opts?: PerformOptions): void {
    this.host.perform(action, subject, opts);
  }

  open(path: string): void {
    this.host.open(path);
  }
}

/** What the client offers the code of a vocabulary action kind (spec 6.1.3). */
export interface ActionClient {
  /** The URL of a page path in this app's routing, as {@link Host.href}, or null when it has none. */
  href(path: string): string | null;
}

/** An activated action of a vocabulary kind, as its code sees it (spec 6.1.3). */
export class ActionItem<P> {
  constructor(
    readonly props: P,
    /** The block, markup or mark id, the page's subject for a page action, or "". */
    readonly subject: string,
    /** The field key of a field action. */
    readonly field: string | undefined,
    private readonly client: RunClient,
  ) {}

  /** The URL of a page path in this app's routing, or null when it has none. */
  href(path: string): string | null {
    return this.client.href(path);
  }

  /** Tells the user what happened, such as what was copied. The text is also announced. */
  notice(text: string): void {
    this.client.notice(text);
  }

  /**
   * Fetches path, a path under the server base, with the user's credentials
   * and saves the answer as a file named name, or the name the server sends
   * (spec 6.1.3). It is the only way a kind reaches the server. It rejects
   * when the path breaks the path rules, the app has no file transport, or
   * the fetch fails.
   */
  download(path: string, name?: string): Promise<void> {
    return this.client.download(path, name);
  }
}

/** @internal What the client gives the code of a vocabulary kind when it runs. */
export type RunClient = ActionClient & { notice(text: string): void; download(path: string, name?: string): Promise<void> };

/** @internal A registered vocabulary action kind. */
interface LocalKind {
  run(props: Props, subject: string, field: string | undefined, client: RunClient): void;
  offers(props: Props, client: ActionClient): boolean;
}

type Draw<T> = (x: T, host: Host) => View | null;

/** A layout for pages no lens draws. See {@link Renderers.layout}. */
export type Layout = (page: Page, root: TreeNode, host: Host, list: (root: TreeNode) => View) => View | null;

/** Options of {@link Renderers.lens}. */
export interface LensOptions<P> {
  /** Whether the lens can draw this page's shape. When it cannot, the page uses the list layout (vocabulary 6). */
  check?: (page: Page, root: TreeNode, props: P) => boolean;
  /** The ids of the page actions the lens draws itself, such as a composer or period controls. The header and filter bar leave them out. */
  claims?: (page: Page) => ReadonlySet<string>;
  /**
   * Where the app draws a menu page (spec 10.6) this lens draws: in the
   * sidebar or in a bar at the top of the window. Default: the sidebar. A
   * page that fails check goes in the sidebar, and a narrow window keeps
   * its own menu view. See {@link Host.menuPlacement}.
   */
  placement?: (page: Page, props: P) => MenuPlacement;
}

/** Where a wide window draws the menu page: in the sidebar or in a bar at the top. */
export type MenuPlacement = "side" | "top";

/** What a lens draws at the head of the menu, in place of the app's name. See {@link Host.menuHead}. */
export interface MenuHead {
  /** Takes the place of the app's name, such as a place switcher. The menu page's decorations go around it (spec 20.4). */
  title: View;
  /** Controls after the decorations, such as a menu of page actions. */
  after?: View;
}

/**
 * A vocabulary package (design vocabulary-split 5): its manifest, the views
 * of its own types and its stylesheet. Importing a package registers
 * nothing; pass the object to {@link Renderers.use} or `createApp`.
 */
export interface Vocabulary {
  /** The vocabulary's manifest. Its `vocabulary` names it. */
  readonly manifest: Manifest;
  /**
   * Registers the views of the vocabulary's types on r. Registering a type
   * that its own manifest does not declare throws.
   */
  readonly renderers?: (r: Renderers) => void;
  /** CSS for the views. The app adds it to the document once. */
  readonly stylesheet?: string;
}

/** Options of the {@link Renderers} constructor. */
export interface RenderersOptions {
  /** The vocabularies to register, as {@link Renderers.use} does. */
  vocabularies?: readonly Vocabulary[];
}

/**
 * The types a client draws and how. Caps come from here, so a client never
 * claims a type it cannot draw.
 *
 * The baseline is always registered. Register vocabulary objects with
 * {@link Renderers.use}. An app may also add a manifest with
 * {@link Renderers.vocabulary} and register a view per type; `halyard gen
 * -lit` writes that code. A type with no registered view is not claimed,
 * so the server sends its baseline fallback.
 *
 * Server text must reach the DOM only through Lit text bindings: never
 * `unsafeHTML`, `innerHTML`, or a `src`, `style` or `on*` attribute. A page
 * path becomes a link only through `host.link` or `host.href`, and an image
 * source only through `host.asset`.
 * Every declared prop is visible to the user in the generic view.
 */
/** Where a region type draws its regions: before the main screen, after it, or over it beside the sidebar. */
export type RegionPlacement = "leading" | "trailing" | "overlay";

/** How a client draws a region type (spec 10.2). The region type's vocabulary defines each option. */
export interface RegionOptions {
  /** Optional tools beside the close button in trailing and overlay panels. */
  tools?: (page: Page, host: Host) => View;
  /** Offer previous and next for rows that directly open this panel. */
  adjacent?: boolean;
  /** Optional placement in a dedicated layout block. Falls back to trailing. */
  area?: (id: string, props: unknown) => import("./area.js").Area | undefined;
  /**
   * Where its regions go: `leading` where the sidebar is, `trailing` after
   * the main screen, `overlay` beside the sidebar over the main screen,
   * only while its region stack holds a page.
   */
  placement: RegionPlacement;
  /** What navigation from a region page does: `push` opens on the screen stack, `reset` starts a new stack (spec 10.2.5). */
  rule: RegionRule;
  /** How many top pages of the region stack it shows side by side, older first (spec 10.2.3). Default 1. */
  pages?: 1 | 2;
  /** Whether its regions close when the screen changes (spec 10.2.4). Default false. */
  transient?: boolean;
  /**
   * Where its regions go in a narrow window (spec 10.2): `menu` after the
   * menu page in the menu view, `sheet` as a full-screen sheet. Default:
   * `menu` for `leading`, else `sheet`.
   */
  narrow?: "menu" | "sheet";
  /**
   * The name of the button that opens a `trailing` region as a sheet in a
   * narrow window, from the region's props, such as "Details". Default:
   * the title of the region's page.
   */
  sheetLabel?: (props: unknown) => string | undefined;
}

/** What a decoration wraps (spec 20.4), and how it loads a server image. */
export interface DecorTarget {
  /** A block, a markup entry, or the title of a page where it heads the screen. */
  on: "block" | "markup" | "page";
  /** The URL of a server path for an image, or null (as {@link Host.asset}). */
  asset(path: string): string | null;
}

/** A view function as an app registered it, kept for developer tools. */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type ViewFunction = (...args: any[]) => unknown;

export class Renderers {
  /** Show decorated choices in a menu with a swatch per option. */
  coloredChoiceMenu = false;
  /** App-provided menu items, such as downloads that do not navigate. */
  pageMenuItems?: (page: Page, host: Host) => View;

  /** Optional context for a passage in the mark action dialog, drawn below its label. */
  markContent?: (page: Page, id: string, host: Host) => View;
  /** Let users reveal optional blank fields in autosave forms. */
  foldEmptyInputs?: (page: Page) => boolean;
  private manifests: Manifest[] = [];
  private cat = new Catalog();
  /** The vocabulary whose views are being registered, or null outside {@link Renderers.use}. */
  private scope: string | null = null;
  /** @internal The stylesheets of the registered vocabularies, by vocabulary name. */
  readonly stylesheets = new Map<string, string>();
  /** @internal The registered views by kind and canonical name. */
  readonly views = {
    block: new Map<string, Draw<Block>>(),
    markup: new Map<string, Draw<Markup>>(),
    link: new Map<string, ((l: Link, from: string, to: string, host: Host) => View | null) | null>(),
    lens: new Map<string, (page: Page, root: TreeNode, host: Host) => View | null>(),
    decoration: new Map<string, (content: View, props: Props, at: DecorTarget) => View>(),
    region: new Map<string, RegionOptions>(),
    place: new Map<string, (m: Markup, children: readonly TreeNode[]) => Placement | null>(),
    action: new Map<string, LocalKind>(),
  };
  /** @internal */ readonly kinds: Record<string, OptimisticKind> = {};
  /** @internal The page actions each lens draws itself. */
  readonly claims = new Map<string, (page: Page) => ReadonlySet<string>>();
  /** @internal Where each lens asks the app to draw its menu page. */
  readonly placements = new Map<string, (page: Page, root: TreeNode) => MenuPlacement>();
  /** @internal Layouts tried, in order, for a page no lens draws. */
  readonly layouts: Layout[] = [];
  /** @internal Optional form presentation rules keyed by a submit action property. */
  readonly presentations = new Map<string, FormPresentation>();

  /** Register a local presentation for a namespaced submit action property.
   * Clients without it draw the complete baseline form. */
  formPresentation(key: string, fn: FormPresentation): this {
    if (!key || this.presentations.has(key)) throw new Error("halyard: expected a unique form presentation key");
    this.presentations.set(key, fn);
    return this;
  }

  /** @internal Registered form action presentations, by action property. */
  readonly actionPresentations = new Map<string, FormActionPresentation>();

  /**
   * Register a local rule that hides form actions while a draft has certain
   * values, under a namespaced submit action property. Clients without it,
   * or with a failing rule, draw every action. The server checks every submit.
   */
  formActionPresentation(key: string, fn: FormActionPresentation): this {
    if (!key || this.actionPresentations.has(key)) throw new Error("halyard: expected a unique form action presentation key");
    this.actionPresentations.set(key, fn);
    return this;
  }

  /** @internal Registered input controls, by {@link inputKey}. */
  readonly inputs = new Map<string, InputRenderer>();
  /** The registered view functions by kind and name, for {@link Renderers.viewOf}. */
  private readonly sources = new Map<string, ViewFunction>();
  /** Counts registrations and removals, so developer tools know when cached findings are stale. */
  version = 0;
  /** @internal Colour hooks of decorations that colour a chosen value (spec 20.5), by decoration name. */
  readonly choiceColors = new Map<string, (props: Props, value: string) => string | null>();

  /**
   * Registers a control for inputs of type (spec 6.5):
   *
   * - an app input type, such as `acme.color`;
   * - `text`, or `longtext` with no format, or with `opts.format`
   *   `markdown` or an app format (`x-...`), such as
   *   `input("longtext", render, { format: "markdown" })`;
   * - `date` or `multichoice`. The value form stays (spec 6.5).
   * - `boolean` with `opts.decor`: only inputs that carry that decoration,
   *   such as a toggle button. The value stays `true` or `false`.
   *
   * Other core types keep their own controls: it throws for them. A
   * `longtext` with a format that has no control of its own uses the plain
   * `longtext` control, except `markdown`, which keeps the core one. A
   * read-only input keeps the core display, except an app type: its
   * control draws it, with {@link InputControl.readonly} set.
   */
  input(type: string, render: InputRenderer, opts: InputOptions = {}): this {
    this.inputs.set(inputKey(type, opts.format, opts.decor), render);
    return this;
  }

  /** @internal The registered control for an input with props p, if any. */
  inputFor(p: baseline.InputV1, b?: Block): InputRenderer | undefined {
    if (p.input === "boolean") {
      if (!b) return undefined;
      for (const d of this.controlDecor(b)) {
        const own = this.inputs.get(`boolean#${d.name}`);
        if (own) return own;
      }
      return undefined;
    }
    if (p.input === "longtext") {
      const f = p.format;
      if (f === "markdown" || appFormat(f)) {
        const own = this.inputs.get(`longtext/${f}`);
        if (own || f === "markdown") return own;
      }
      return this.inputs.get("longtext");
    }
    return REPLACEABLE.has(p.input) || appInputType(p.input) ? this.inputs.get(p.input) : undefined;
  }

  constructor(opts: RenderersOptions = {}) {
    this.views.block.set(BASELINE_ENTRY, (b, host) => host.generic(b));
    this.views.block.set(BASELINE_INPUT, (b, host) => host.input(b));
    this.views.markup.set(BASELINE_SECTION, () => null);
    this.views.markup.set(BASELINE_FORM, () => null);
    this.views.link.set(BASELINE_RELATED, null);
    if (opts.vocabularies) this.use(...opts.vocabularies);
  }

  /** The baseline and the added manifests. */
  get catalog(): Catalog {
    return this.cat;
  }

  /**
   * Adds manifests, as `halyard gen -ts` exports them. They claim nothing by
   * themselves. Throws on a vocabulary that is already registered, one named
   * `halyard`, and a set that is not valid, such as a `requires` that is
   * not registered (spec/manifest.md 3).
   */
  vocabulary(...ms: Manifest[]): this {
    const names = new Set(this.manifests.map((x) => x.vocabulary));
    for (const m of ms) {
      if (m.vocabulary === BASELINE_VOCABULARY) throw new Error("halyard: the baseline vocabulary halyard is always registered");
      if (names.has(m.vocabulary)) throw new Error(`halyard: vocabulary ${m.vocabulary} is registered twice`);
      names.add(m.vocabulary);
    }
    this.cat = new Catalog([...this.manifests, ...ms]);
    this.manifests.push(...ms);
    return this;
  }

  /**
   * Registers vocabulary objects (design vocabulary-split 5): their
   * manifests, as {@link Renderers.vocabulary} does, then the views of each.
   * Throws as {@link Renderers.vocabulary} does, and when a vocabulary
   * registers a view for a type its own manifest does not declare.
   */
  use(...vocabularies: readonly Vocabulary[]): this {
    this.vocabulary(...vocabularies.map((v) => v.manifest));
    for (const v of vocabularies) {
      this.scope = v.manifest.vocabulary;
      try {
        v.renderers?.(this);
      } finally {
        this.scope = null;
      }
      if (v.stylesheet) this.stylesheets.set(v.manifest.vocabulary, v.stylesheet);
    }
    return this;
  }

  private need(kind: Kind, name: string): string {
    if (this.cat.kind(name) !== kind) throw new Error(`halyard: ${name} is not a ${kind} type of an added vocabulary`);
    if (this.scope !== null && parseTypeName(name)?.vocab !== this.scope) {
      throw new Error(`halyard: vocabulary ${this.scope} registers ${name}, which its own manifest does not declare`);
    }
    return name;
  }

  /** Draws blocks of type name with view. A block whose props fail to decode shows as unsupported. */
  block<P>(name: string, decode: Decode<P>, view: (it: BlockItem<P>) => View): this {
    const n = this.need("block", name);
    this.source("block", n, view);
    this.views.block.set(n, (b, host) => {
      const r = decode(b.props ?? {});
      return r.ok ? view(new BlockItem(b, r.value, host)) : null;
    });
    return this;
  }

  /** Draws the header of markup of kind name. The layout draws its children. */
  markup<P>(name: string, decode: Decode<P>, view?: (it: MarkupItem<P>) => View): this {
    const mn = this.need("markup", name);
    this.source("markup", mn, view);
    this.views.markup.set(mn, (m, host) => {
      if (!view) return null;
      const r = decode(m.props ?? {});
      return r.ok ? view(new MarkupItem(m, r.value, host)) : null;
    });
    return this;
  }

  /**
   * Places the children of markup of kind name, such as a grid. The library
   * still draws every child in block order: a block as its row, labelled
   * markup as its section, unlabelled markup as its own children. The
   * placement only gives class names and number variables for the
   * container and for each cell; the vocabulary's stylesheet does the
   * rest. It MUST fill rows in block order, in the reading direction, so
   * the stylesheet does not use `order` or reversed directions (core 4.6).
   * Markup whose props fail to decode, or whose placement throws, is drawn
   * as a plain list. Form and section markup take no placement.
   */
  place<P>(name: string, decode: Decode<P>, placement: (it: PlaceItem<P>) => Placement): this {
    const n = this.need("markup", name);
    if (n === BASELINE_FORM || n === BASELINE_SECTION) throw new Error(`halyard: ${n} takes no placement`);
    this.source("place", n, placement);
    this.views.place.set(n, (m, children) => {
      const r = decode(m.props ?? {});
      return r.ok ? placement(new PlaceItem(m, r.value, children)) : null;
    });
    // Placed markup draws its label as plain text when no header view is registered.
    if (!this.views.markup.has(n)) this.views.markup.set(n, () => null);
    return this;
  }

  /** Draws links of kind name. Without a view, the link shows its label. */
  link<P>(name: string, decode: Decode<P>, view?: (it: LinkItem<P>) => View): this {
    this.source("link", this.need("link", name), view);
    this.views.link.set(
      this.need("link", name),
      view
        ? (l, from, to, host) => {
            const r = decode(l.props ?? {});
            return r.ok ? view(new LinkItem(l, r.value, from, to, host)) : null;
          }
        : null,
    );
    return this;
  }

  /** Draws whole pages whose lens is name. Other pages, and pages that fail check, use the list layout. */
  lens<P>(name: string, decode: Decode<P>, view: (it: LensItem<P>) => View, opts: LensOptions<P> = {}): this {
    const n = this.need("lens", name);
    this.source("lens", n, view);
    this.views.lens.set(n, (page, root, host) => {
      const r = decode(page.props ?? {});
      // A page whose shape the lens cannot draw falls back to the list (vocabulary 6).
      if (!r.ok || (opts.check && !opts.check(page, root, r.value))) return null;
      return view(new LensItem(page, r.value, root, host));
    });
    if (opts.claims) this.claims.set(n, opts.claims);
    else this.claims.delete(n);
    const place = opts.placement;
    if (place) {
      this.placements.set(n, (page, root) => {
        const r = decode(page.props ?? {});
        if (!r.ok || (opts.check && !opts.check(page, root, r.value))) return "side";
        return place(page, r.value) === "top" ? "top" : "side";
      });
    } else this.placements.delete(n);
    return this;
  }

  /** @internal Where a wide window draws page as the menu page: what its lens asks for, else the sidebar. */
  menuPlacement(page: Page, root: TreeNode): MenuPlacement {
    const name = page.lens;
    if (!name || !this.draws("lens", name)) return "side";
    try {
      return this.placements.get(name)?.(page, root) ?? "side";
    } catch {
      return "side";
    }
  }

  /**
   * Draws decoration name around the blocks, markup and page titles it
   * applies to. at says which one it wraps; on a page, content is the
   * page's title (spec 20.4).
   */
  decoration<P>(name: string, decode: Decode<P>, wrap: (content: View, props: P, at: DecorTarget) => View): this {
    this.choiceColors.delete(name);
    this.source("decoration", this.need("decoration", name), wrap);
    this.views.decoration.set(this.need("decoration", name), (content, props, at) => {
      const r = decode(props);
      return r.ok ? wrap(content, r.value, at) : content;
    });
    return this;
  }

  /**
   * Lets decoration name colour the chosen value of a `choice` input
   * (spec 20.5). color returns a colour token for a value, or null for
   * none. A token matches `[a-z][a-z0-9-]*`; the core sets
   * `--hy-choice-bg: var(--<token>-bg)` and `--hy-choice-fg:
   * var(--<token>-fg)` on the control, so the vocabulary's stylesheet
   * defines those two properties per token, for light and dark. The label,
   * the list and the keys stay the core control's. The decoration draws no
   * box, and it is claimed in the caps.
   */
  choiceColor<P>(name: string, decode: Decode<P>, color: (props: P, value: string) => string | null): this {
    const n = this.need("decoration", name);
    this.source("decoration", n, color);
    this.views.decoration.set(n, (content) => content);
    this.choiceColors.set(n, (props, value) => {
      const r = decode(props);
      return r.ok ? color(r.value, value) : null;
    });
    return this;
  }

  /** The decorations of input block b that this client draws (spec 20.3), for its control (spec 6.5). */
  controlDecor(b: Block): Decorated[] {
    return decorFor(this.cat, (n) => this.draws("decoration", n), "block", b.type, b.decor);
  }

  /**
   * The colour token of the chosen value of choice input b: from the first
   * decoration in its `decor` that colours a chosen value (spec 20.5), or
   * null. A value that is not one of the choices has none.
   */
  choiceColorOf(b: Block, choices: readonly { value: string }[], value: string): string | null {
    if (!choices.some((c) => c.value === value)) return null;
    for (const d of decorFor(this.cat, (n) => this.draws("decoration", n), "block", b.type, b.decor)) {
      const color = this.choiceColors.get(d.name);
      if (!color) continue;
      try {
        const t = color(d.props, value);
        return t !== null && COLOR_TOKEN.test(t) ? t : null;
      } catch (e) {
        console.warn(`halyard: decoration ${d.name} failed: ${e instanceof Error ? e.name : typeof e}`);
        return null;
      }
    }
    return null;
  }

  /**
   * Draws regions of type name (spec 10.2) with its placement and
   * navigation rule. Only registered region types are claimed, so the
   * server sends no other regions.
   */
  region(name: string, opts: RegionOptions): this {
    if (!["leading", "trailing", "overlay"].includes(opts.placement) || !["push", "reset"].includes(opts.rule) || ![undefined, 1, 2].includes(opts.pages)) {
      throw new Error(`halyard: region ${name}: bad placement, rule or pages`);
    }
    this.views.region.set(this.need("region", name), { ...opts });
    return this;
  }

  /** The options of region type name, or undefined when it is not registered. */
  regionOptions(name: string): RegionOptions | undefined {
    const n = name;
    return this.cat.kind(n) === "region" ? this.views.region.get(n) : undefined;
  }

  /**
   * Adds a layout for pages that no registered lens draws, such as tabbed
   * pages. It returns null to leave the page to the next layout, and in the
   * end to the list. `list(root)` draws the list layout of a subtree.
   */
  layout(fn: Layout): this {
    this.layouts.push(fn);
    return this;
  }

  /**
   * Runs actions of vocabulary kind name with run, on this client only
   * (spec 6.1.3). The client calls run during the user's own click or tap,
   * never for a `key` or anything the server sends (6.1.4), so run can use
   * what a browser allows only then. Where run writes the clipboard or opens
   * something outside the app, it says so with {@link ActionItem.notice} or
   * asks first. offers says whether the client has something to do for the
   * props; without it, every action whose props decode is offered.
   */
  action<P>(name: string, decode: Decode<P>, run: (it: ActionItem<P>) => void, opts: { offers?: (props: P, client: ActionClient) => boolean } = {}): this {
    this.views.action.set(this.need("action", name), {
      run: (props, subject, field, client) => {
        const r = decode(props);
        if (r.ok) run(new ActionItem(r.value, subject, field, client));
      },
      offers: (props, client) => {
        const r = decode(props);
        return r.ok && (opts.offers?.(r.value, client) ?? true);
      },
    });
    this.version++;
    return this;
  }

  /** Adds an optimistic kind beyond `move` and `set` (spec 6.7). */
  optimistic(name: string, kind: OptimisticKind): this {
    this.kinds[name] = kind;
    return this;
  }

  /** Stops claiming a type, so the server sends its fallback. */
  remove(name: string): this {
    const n = name;
    for (const m of Object.values(this.views)) m.delete(n);
    this.choiceColors.delete(n);
    for (const k of [...this.sources.keys()]) if (k.endsWith(` ${n}`)) this.sources.delete(k);
    this.version++;
    return this;
  }

  /** The names to send as caps: the registered types beyond the baseline, `edit@1` and `nav@1`. */
  get caps(): string[] {
    const base = new Set<string>(baseline.names as readonly string[]);
    const names = new Set(Object.values(this.views).flatMap((m) => [...m.keys()]));
    return [...[...names].filter((n) => !base.has(n)), EDIT_CAP, NAV_CAP];
  }

  /**
   * The function an app registered to draw type name of kind k: a block,
   * markup, placement, link, lens or decoration view. For developer tools,
   * which log it so the browser links it to its source.
   */
  viewOf(k: "block" | "markup" | "place" | "link" | "lens" | "decoration", name: string): ViewFunction | undefined {
    return this.sources.get(`${k} ${name}`);
  }

  private source(k: string, name: string, fn: ViewFunction | undefined): void {
    this.version++;
    if (fn) this.sources.set(`${k} ${name}`, fn);
    else this.sources.delete(`${k} ${name}`);
  }

  /** Reports whether the client draws type name of kind k, or runs it when it is an action kind. */
  draws(k: Kind, name: string): boolean {
    const n = name;
    return this.views[k].has(n) && this.cat.kind(n) === k;
  }

  /**
   * Wraps content in the decorations the client draws, outermost first
   * (spec 20.3). For a page, k is "page", type is "" and content is its
   * title. asset loads a server image, as {@link Host.asset}.
   */
  decorate(content: View, k: "block" | "markup" | "page", type: string, decor: Block["decor"], asset: (path: string) => string | null): View {
    const list = decorFor(this.cat, (n) => this.draws("decoration", n), k, type, decor);
    const at: DecorTarget = { on: k, asset };
    return list.reduceRight((v, d) => {
      try {
        return this.views.decoration.get(d.name)?.(v, d.props, at) ?? v;
      } catch (e) {
        // A decoration never carries information, so a failing one is left out (spec 20).
        console.warn(`halyard: decoration ${d.name} failed: ${e instanceof Error ? e.name : typeof e}`);
        return v;
      }
    }, content);
  }
}

/** The form of a colour token (spec 20.5). */
const COLOR_TOKEN = /^[a-z][a-z0-9-]*$/;

/** Whether f names an app format of `longtext` (spec 6.5.2). */
function appFormat(f: string | undefined): f is string {
  return !!f && f.length > 2 && f.startsWith("x-");
}

/** Core input types, other than `longtext`, whose control an app may replace (spec 6.5). */
const REPLACEABLE: ReadonlySet<string> = new Set(["text", "date", "multichoice"]);

/** The registry key of a control for type and format; throws for a type or format no control may take. */
function inputKey(type: string, format: string | undefined, decor?: string): string {
  if (type === "boolean" && format === undefined && decor) return `boolean#${decor}`;
  if (decor !== undefined) throw new Error(`halyard: only a boolean control takes a decoration`);
  if (appInputType(type) && format === undefined) return type;
  if (REPLACEABLE.has(type) && format === undefined) return type;
  if (type === "longtext") {
    if (format === undefined) return type;
    if (format === "markdown" || appFormat(format)) return `longtext/${format}`;
  }
  throw new Error(`halyard: no control may replace input ${type}${format === undefined ? "" : ` with format ${format}`}`);
}
