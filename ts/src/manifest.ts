import { manifest as baselineManifest } from "./baseline.gen.js";
import { BASELINE_VOCABULARY } from "./baseline.js";
import { byCodePoint } from "./caps.js";
import { isTypeName, parseTypeName } from "./typename.js";

/** The kinds of type a manifest declares. */
export type Kind = "block" | "markup" | "link" | "lens" | "decoration" | "action" | "region";

/** One member of a type or struct (spec/manifest.md 2.4). */
export interface Member {
  type: string;
  role?: "core";
  default?: unknown;
  values?: string[];
  doc?: string;
}

/** A named record type (spec/manifest.md 2.3). */
export interface Struct {
  doc?: string;
  members?: Record<string, Member>;
  reserved?: string[];
}

/** A block type, markup kind, link kind, lens, decoration, action kind or region type (spec/manifest.md 2.2). */
export interface TypeDef {
  doc?: string;
  props?: Record<string, Member>;
  reserved?: string[];
  blocks?: string[];
  markup?: string[];
  links?: string[];
  /** Decorations only: `block`, `markup`, `page` and type names. Absent: every block and markup, no page. */
  appliesTo?: string[];
  /**
   * Block types, markup kinds, link kinds and region types only: how the type becomes an
   * older type, most preferred first (spec/manifest.md 6). Clients ignore it.
   */
  fallback?: FallbackEntry[];
}

/** One entry of a type's fallback list (spec/manifest.md 6.1). */
export interface FallbackEntry {
  to: string;
  label?: FallbackExpr;
  props?: Record<string, FallbackExpr>;
  doc?: string;
}

/**
 * A fallback expression (spec/manifest.md 6.2). Exactly one of `value`,
 * `from`, `template`, `each` and `object` is set.
 */
export interface FallbackExpr {
  value?: unknown;
  from?: string;
  map?: Record<string, unknown>;
  else?: unknown;
  template?: string;
  each?: string;
  to?: FallbackExpr;
  object?: Record<string, FallbackExpr>;
}

/** A vocabulary manifest (spec/manifest.md 2). */
export interface Manifest {
  halyardManifest: number;
  vocabulary: string;
  /** The other vocabularies this one refers to (spec/manifest.md 2.7). `halyard` is implied. */
  requires?: string[];
  doc?: string;
  structs?: Record<string, Struct>;
  blocks?: Record<string, TypeDef>;
  markup?: Record<string, TypeDef>;
  links?: Record<string, TypeDef>;
  lenses?: Record<string, TypeDef>;
  decorations?: Record<string, TypeDef>;
  /** Action kinds that run on the client (spec 6.1.3). */
  actions?: Record<string, TypeDef>;
  /** Region types (spec 10.2). */
  regions?: Record<string, TypeDef>;
}

/** One type of a catalog (spec 18.1). */
export interface TypeRef {
  kind: Kind;
  name: string;
}

/** One finding of tolerant decoding (spec/manifest.md 4.1). */
export interface DecodeProblem {
  path: string;
  code: "missing" | "type" | "value";
}

/** The outcome of decoding props. `ok` is false when a core member is missing or bad. */
export interface DecodeResult<T> {
  value: T;
  problems: DecodeProblem[];
  ok: boolean;
}

/**
 * The member types of a block type's props, with struct names qualified by
 * vocabulary, such as `list<halyard.field>`. Null when the type is unknown.
 * {@link Catalog.propTypes} fits.
 */
export type PropTypes = (blockType: string) => Record<string, string> | null;

/** The manifest type of a field list (spec 6.7). */
export const FIELD_LIST = "list<halyard.field>";

/** The most entries a type's fallback list may have (spec/manifest.md 6.1). */
export const MAX_FALLBACK_ENTRIES = 8;

const KINDS: readonly Kind[] = ["block", "markup", "link", "lens", "decoration", "action", "region"];
const FALLBACK_KINDS: readonly Kind[] = ["block", "markup", "link", "region"];
const KIND_MAP = {
  block: "blocks",
  markup: "markup",
  link: "links",
  lens: "lenses",
  decoration: "decorations",
  action: "actions",
  region: "regions",
} as const;
const SCALARS = new Set(["string", "integer", "number", "boolean", "enum"]);
const MAX_SAFE = 2 ** 53;

/** Returns the types of kind k of manifest m. */
export function typesOf(m: Manifest, k: Kind): Record<string, TypeDef> {
  return m[KIND_MAP[k]] ?? {};
}

/** Returns the short name (map key) of a type of m: name without the `vocabulary.` prefix. A short name is returned as is. */
function shortName(m: Manifest, name: string): string | null {
  const p = `${m.vocabulary}.`;
  if (name.startsWith(p)) return name.slice(p.length);
  return name.includes(".") ? null : name;
}

/** Looks up a manifest by vocabulary name. */
type Lookup = (vocabulary: string) => Manifest | undefined;

const baselineOnly: Lookup = (v) => (v === BASELINE_VOCABULARY ? baselineManifest : undefined);

/**
 * Looks up the type of kind k named name in m. name is a full type name of
 * m's vocabulary or a short name (a map key).
 */
function typeDef(m: Manifest, k: Kind, name: string): TypeDef | null {
  const types = typesOf(m, k);
  const n = shortName(m, name);
  return n !== null && Object.hasOwn(types, n) ? types[n]! : null;
}

function splitType(t: string): { list: boolean; base: string } {
  const m = /^list<(.*)>$/.exec(t);
  return m ? { list: true, base: m[1]! } : { list: false, base: t };
}

function structOf(m: Manifest, base: string, lookup: Lookup): { s: Struct; m: Manifest } | null {
  const dot = base.indexOf(".");
  let owner: Manifest | undefined = m;
  let name = base;
  if (dot >= 0) {
    const v = base.slice(0, dot);
    name = base.slice(dot + 1);
    owner = v === m.vocabulary ? m : v === BASELINE_VOCABULARY || (m.requires ?? []).includes(v) ? lookup(v) : undefined;
  }
  if (!owner) return null;
  const structs = owner.structs ?? {};
  return Object.hasOwn(structs, name) ? { s: structs[name]!, m: owner } : null;
}

function isObject(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

function pointer(s: string): string {
  return s.replaceAll("~", "~0").replaceAll("/", "~1");
}

class Decoder {
  readonly problems: DecodeProblem[] = [];

  constructor(private readonly lookup: Lookup) {}

  members(m: Manifest, ms: Record<string, Member>, obj: Record<string, unknown>, path: string): [Record<string, unknown>, boolean] {
    const out: Record<string, unknown> = {};
    let valid = true;
    for (const name of Object.keys(ms).sort(byCodePoint)) {
      const mem = ms[name]!;
      const p = `${path}/${pointer(name)}`;
      let good = false;
      let v: unknown;
      if (Object.hasOwn(obj, name)) [v, good] = this.value(m, mem, obj[name], p);
      else if (mem.role === "core") this.problems.push({ path: p, code: "missing" });
      if (good) out[name] = v;
      else if (mem.role === "core") valid = false;
      else if (mem.default !== undefined) out[name] = new Decoder(this.lookup).value(m, mem, mem.default, "")[0];
    }
    return [out, valid];
  }

  value(m: Manifest, mem: Member, v: unknown, path: string): [unknown, boolean] {
    const t = splitType(mem.type);
    if (!t.list) return this.single(m, t.base, mem.values, v, path);
    if (!Array.isArray(v)) return this.bad(path, "type");
    const out: unknown[] = [];
    v.forEach((item, i) => {
      const [x, good] = this.single(m, t.base, mem.values, item, `${path}/${i}`);
      if (good) out.push(x);
    });
    return [out, true];
  }

  single(m: Manifest, base: string, values: string[] | undefined, v: unknown, path: string): [unknown, boolean] {
    switch (base) {
      case "string":
        return typeof v === "string" ? [v, true] : this.bad(path, "type");
      case "integer":
        return Number.isInteger(v) && Math.abs(v as number) <= MAX_SAFE ? [v, true] : this.bad(path, "type");
      case "number":
        return typeof v === "number" && Number.isFinite(v) ? [v, true] : this.bad(path, "type");
      case "boolean":
        return typeof v === "boolean" ? [v, true] : this.bad(path, "type");
      case "enum":
        if (typeof v !== "string") return this.bad(path, "type");
        return values?.includes(v) ? [v, true] : this.bad(path, "value");
    }
    const st = structOf(m, base, this.lookup);
    if (!st || !isObject(v)) return this.bad(path, "type");
    return this.members(st.m, st.s.members ?? {}, v, path);
  }

  bad(path: string, code: DecodeProblem["code"]): [unknown, boolean] {
    this.problems.push({ path, code });
    return [undefined, false];
  }
}

/**
 * Decodes props against the type of kind k named name in manifest m
 * (spec/manifest.md 4). Returns null when m has no such type.
 */
export function decodeProps<T = Record<string, unknown>>(
  m: Manifest,
  k: Kind,
  name: string,
  props: unknown,
  lookup: Lookup = baselineOnly,
): DecodeResult<T> | null {
  const t = typeDef(m, k, name);
  if (!t) return null;
  const d = new Decoder(lookup);
  const [value, ok] = d.members(m, t.props ?? {}, isObject(props) ? props : {}, "");
  return { value: value as T, problems: d.problems, ok };
}

/**
 * Decodes v against the struct named name in manifest m, as a member of that
 * struct type would decode (spec/manifest.md 4). Problem paths are relative
 * to v. `ok` is false when v is not an object or a core member is missing or
 * bad. Returns null when m has no such struct.
 */
export function decodeStruct<T = Record<string, unknown>>(
  m: Manifest,
  name: string,
  v: unknown,
  lookup: Lookup = baselineOnly,
): DecodeResult<T> | null {
  const structs = m.structs ?? {};
  if (!Object.hasOwn(structs, name)) return null;
  const d = new Decoder(lookup);
  if (!isObject(v)) {
    d.bad("", "type");
    return { value: {} as T, problems: d.problems, ok: false };
  }
  const [value, ok] = d.members(m, structs[name]!.members ?? {}, v, "");
  return { value: value as T, problems: d.problems, ok };
}

/**
 * Returns the props of a typed value of the type of kind k named name: every
 * declared member, an absent optional struct left out (spec/manifest.md 4.3).
 */
export function encodeProps(m: Manifest, k: Kind, name: string, v: object, lookup: Lookup = baselineOnly): Record<string, unknown> {
  const t = typeDef(m, k, name);
  if (!t) throw new Error(`halyard: ${k} ${name} is not in manifest ${m.vocabulary}`);
  return encodeMembers(m, t.props ?? {}, v as Record<string, unknown>, lookup);
}

function encodeMembers(m: Manifest, ms: Record<string, Member>, v: Record<string, unknown>, lookup: Lookup): Record<string, unknown> {
  const out: Record<string, unknown> = {};
  for (const name of Object.keys(ms).sort(byCodePoint)) {
    if (v[name] !== undefined) out[name] = encodeValue(m, ms[name]!.type, v[name], lookup);
  }
  return out;
}

function encodeValue(m: Manifest, type: string, v: unknown, lookup: Lookup): unknown {
  const t = splitType(type);
  const one = (x: unknown): unknown => {
    const st = SCALARS.has(t.base) ? null : structOf(m, t.base, lookup);
    return st && isObject(x) ? encodeMembers(st.m, st.s.members ?? {}, x, lookup) : x;
  };
  return t.list && Array.isArray(v) ? v.map(one) : one(v);
}

function qualify(m: Manifest, type: string): string {
  const t = splitType(type);
  if (SCALARS.has(t.base)) return type;
  const q = t.base.includes(".") ? t.base : `${m.vocabulary}.${t.base}`;
  return t.list ? `list<${q}>` : q;
}

/** Returns every full type name of m in catalog order: kinds in order, names sorted by code point. */
export function typeRefs(m: Manifest): TypeRef[] {
  return KINDS.flatMap((kind) =>
    Object.keys(typesOf(m, kind))
      .sort(byCodePoint)
      .map((key) => ({ kind, name: `${m.vocabulary}.${key}` })),
  );
}

interface Owned {
  kind: Kind;
  m: Manifest;
  t: TypeDef;
}

const VOCAB = /^[a-z][a-z0-9-]*$/;
const SHORT_NAME = /^[a-z][a-z0-9-]*@[1-9][0-9]{0,8}$/;

/**
 * The manifests a client or server uses, the baseline first, then the others
 * in code-point order of their vocabulary (spec/manifest.md 3). It trusts
 * the members of each manifest: `halyard gen` and the server check them. It
 * checks names, references and what spans the set.
 */
export class Catalog {
  readonly manifests: readonly Manifest[];
  private readonly owner = new Map<string, Owned>();
  private readonly byVocabulary = new Map<string, Manifest>();
  private readonly lookup: Lookup = (v) => this.byVocabulary.get(v);

  /**
   * Builds a catalog of the baseline and ms. Throws when the set is not
   * valid (spec/manifest.md 3): a vocabulary given twice or another
   * manifest named `halyard`, a bad type name or reference, a `requires`
   * that is not in the set or forms a cycle, and a fallback whose target is
   * not allowed, is of another kind, or does not fit the target's members,
   * or forms a cycle (spec/manifest.md 6.1).
   */
  constructor(ms: readonly Manifest[] = []) {
    const others = ms.filter((m) => m !== baselineManifest);
    for (const m of others) {
      if (!VOCAB.test(m.vocabulary)) throw new Error(`halyard: bad vocabulary name ${JSON.stringify(m.vocabulary)}`);
      if (m.vocabulary === BASELINE_VOCABULARY) throw new Error("halyard: only the baseline is named halyard");
    }
    const all = [baselineManifest, ...[...others].sort((x, y) => byCodePoint(x.vocabulary, y.vocabulary))];
    for (const m of all) {
      if (this.byVocabulary.has(m.vocabulary)) throw new Error(`halyard: vocabulary ${m.vocabulary} given twice`);
      this.byVocabulary.set(m.vocabulary, m);
    }
    for (const m of all) {
      this.checkRequires(m);
      for (const k of KINDS) {
        for (const key of Object.keys(typesOf(m, k))) {
          if (!SHORT_NAME.test(key)) throw new Error(`halyard: ${m.vocabulary}: bad type name ${JSON.stringify(key)}`);
        }
      }
      for (const ref of typeRefs(m)) this.add(m, ref);
    }
    this.manifests = all;
    this.checkRequiresCycles();
    for (const m of all) this.checkReferences(m);
    this.checkFallbacks();
  }

  private checkRequires(m: Manifest): void {
    const seen = new Set<string>();
    for (const v of m.requires ?? []) {
      const where = `halyard: ${m.vocabulary}: requires ${v}`;
      if (v === BASELINE_VOCABULARY || v === m.vocabulary) throw new Error(`${where}: not allowed`);
      if (seen.has(v)) throw new Error(`${where}: given twice`);
      seen.add(v);
      if (!this.byVocabulary.has(v)) throw new Error(`${where}: not in the set`);
    }
  }

  private checkRequiresCycles(): void {
    const state = new Map<string, "open" | "done">();
    const visit = (v: string): void => {
      const st = state.get(v);
      if (st === "done") return;
      if (st === "open") throw new Error(`halyard: requires forms a cycle through ${v}`);
      state.set(v, "open");
      for (const r of this.byVocabulary.get(v)?.requires ?? []) visit(r);
      state.set(v, "done");
    };
    for (const m of this.manifests) visit(m.vocabulary);
  }

  /** Reports whether m may refer to vocabulary v outside appliesTo (spec/manifest.md 2.6). */
  private reaches(m: Manifest, v: string): boolean {
    return v === m.vocabulary || v === BASELINE_VOCABULARY || (m.requires ?? []).includes(v);
  }

  /** Checks a full type name that m refers to: it must be of kind k, in a vocabulary m reaches, and in the set. */
  private checkRef(m: Manifest, where: string, name: string, k: Kind): void {
    const t = parseTypeName(name);
    if (!t) throw new Error(`${where}: ${JSON.stringify(name)} is not a full type name`);
    if (!this.reaches(m, t.vocab)) throw new Error(`${where}: ${name}: vocabulary ${t.vocab} is not in requires`);
    const o = this.owner.get(name);
    if (!o) throw new Error(`${where}: ${name} is not in the set`);
    if (o.kind !== k) throw new Error(`${where}: ${name} is a ${o.kind}`);
  }

  private checkReferences(m: Manifest): void {
    for (const k of KINDS) {
      const types = typesOf(m, k);
      for (const key of Object.keys(types).sort(byCodePoint)) {
        const t = types[key]!;
        const where = `halyard: ${k} ${m.vocabulary}.${key}`;
        if (k === "lens") {
          for (const n of t.blocks ?? []) this.checkRef(m, `${where}: blocks`, n, "block");
          for (const n of t.markup ?? []) this.checkRef(m, `${where}: markup`, n, "markup");
          for (const n of t.links ?? []) this.checkRef(m, `${where}: links`, n, "link");
        }
        for (const a of t.appliesTo ?? []) {
          if (a === "block" || a === "markup" || a === "page") continue;
          if (!isTypeName(a)) throw new Error(`${where}: appliesTo ${JSON.stringify(a)} is not a full type name`);
          const o = this.owner.get(a);
          if (o && o.kind !== "block" && o.kind !== "markup") throw new Error(`${where}: appliesTo ${a} is a ${o.kind}`);
        }
        this.checkMembers(m, where, t.props ?? {});
      }
    }
    for (const [name, st] of Object.entries(m.structs ?? {}).sort(([x], [y]) => byCodePoint(x, y))) {
      if (name.includes(".") || name.includes("@")) throw new Error(`halyard: ${m.vocabulary}: bad struct name ${JSON.stringify(name)}`);
      this.checkMembers(m, `halyard: struct ${m.vocabulary}.${name}`, st.members ?? {});
    }
  }

  private checkMembers(m: Manifest, where: string, ms: Record<string, Member>): void {
    for (const [name, mem] of Object.entries(ms)) {
      const base = splitType(mem.type).base;
      if (SCALARS.has(base)) continue;
      const dot = base.indexOf(".");
      if (dot >= 0 && !this.reaches(m, base.slice(0, dot))) {
        throw new Error(`${where}: ${name}: vocabulary ${base.slice(0, dot)} is not in requires`);
      }
      if (!structOf(m, base, this.lookup)) throw new Error(`${where}: ${name}: no struct ${base}`);
    }
  }

  private checkFallbacks(): void {
    for (const m of this.manifests) {
      for (const k of FALLBACK_KINDS) {
        const types = typesOf(m, k);
        for (const key of Object.keys(types).sort(byCodePoint)) {
          const name = `${m.vocabulary}.${key}`;
          const list = types[key]!.fallback ?? [];
          if (list.length > MAX_FALLBACK_ENTRIES) {
            throw new Error(`halyard: ${k} ${name}: fallback has more than ${MAX_FALLBACK_ENTRIES} entries`);
          }
          for (const f of list) this.checkFallback(m, k, name, f);
        }
      }
    }
    for (const ref of this.types()) {
      if (this.cyclic(ref.name, new Set())) throw new Error(`halyard: ${ref.kind} ${ref.name}: fallback cycle`);
    }
  }

  private checkFallback(m: Manifest, k: Kind, name: string, f: FallbackEntry): void {
    const where = `halyard: ${k} ${name}: fallback to ${f.to}`;
    const t = parseTypeName(f.to);
    if (!t) throw new Error(`${where}: target is not a full type name`);
    if (!this.reaches(m, t.vocab)) throw new Error(`${where}: vocabulary ${t.vocab} is not in requires`);
    const o = this.owner.get(f.to);
    if (!o) throw new Error(`${where}: target is not in the set`);
    if (o.kind !== k) throw new Error(`${where}: target is a ${o.kind}`);
    const given = f.props ?? {};
    const members = o.t.props ?? {};
    for (const p of Object.keys(given).sort()) {
      if (!Object.hasOwn(members, p)) throw new Error(`${where}: ${p} is not a member of the target`);
    }
    for (const p of Object.keys(members).sort()) {
      if (members[p]!.role === "core" && (!Object.hasOwn(given, p) || given[p] == null)) throw new Error(`${where}: core member ${p} is not given`);
    }
  }

  private cyclic(name: string, path: Set<string>): boolean {
    if (path.has(name)) return true;
    const o = this.owner.get(name);
    if (!o) return false;
    path.add(name);
    const found = (o.t.fallback ?? []).some((f) => this.cyclic(f.to, path));
    path.delete(name);
    return found;
  }

  /** The fallback entries of the type named name: empty when it has none or is not in the catalog. */
  fallbackOf(name: string): readonly FallbackEntry[] {
    return this.owner.get(name)?.t.fallback ?? [];
  }

  private add(m: Manifest, ref: TypeRef): void {
    const prev = this.owner.get(ref.name);
    if (prev) throw new Error(`halyard: type ${ref.name} is given twice in ${m.vocabulary}`);
    this.owner.set(ref.name, { kind: ref.kind, m, t: typeDef(m, ref.kind, ref.name)! });
  }

  /** The manifest of vocabulary v, or undefined when it is not in the catalog. */
  manifest(v: string): Manifest | undefined {
    return this.byVocabulary.get(v);
  }

  /** Every type, in catalog order (spec 18.1). */
  types(): TypeRef[] {
    return this.manifests.flatMap(typeRefs);
  }

  /** The kind of the type named name, or null when it is not in the catalog. */
  kind(name: string): Kind | null {
    return this.owner.get(name)?.kind ?? null;
  }

  /** The definition of the type of kind k named name, or null when the catalog has no such type. For tools that show a type's props. */
  def(k: Kind, name: string): TypeDef | null {
    const o = this.owner.get(name);
    return o && o.kind === k ? typeDef(o.m, k, name) : null;
  }

  /** Decodes props against the type of kind k named name. Null when the catalog has no such type. */
  decode<T = Record<string, unknown>>(k: Kind, name: string, props: unknown): DecodeResult<T> | null {
    const o = this.owner.get(name);
    return o && o.kind === k ? decodeProps<T>(o.m, k, name, props, this.lookup) : null;
  }

  /**
   * Reports whether name is a decoration of the catalog that applies to an
   * item of kind k and type typ (spec 20). A page has no type: typ is
   * ignored, and only an explicit `page` target matches it.
   */
  decorationApplies(name: string, k: Kind | "page", typ: string): boolean {
    const o = this.owner.get(name);
    if (!o || o.kind !== "decoration") return false;
    if (k === "page") return (o.t.appliesTo ?? []).includes("page");
    if (k !== "block" && k !== "markup") return false;
    const targets = o.t.appliesTo;
    if (!targets) return true;
    return targets.some((a) => a === k || a === typ);
  }

  /** See {@link PropTypes}. */
  readonly propTypes: PropTypes = (blockType) => {
    const o = this.owner.get(blockType);
    if (!o || o.kind !== "block") return null;
    const out: Record<string, string> = {};
    for (const [name, mem] of Object.entries(o.t.props ?? {})) out[name] = qualify(o.m, mem.type);
    return out;
  };

  /** The names to send as caps: every type of the catalog that is not in the baseline. */
  caps(): string[] {
    return this.types()
      .filter((t) => this.owner.get(t.name)?.m !== baselineManifest)
      .map((t) => t.name);
  }
}

let baselineCat: Catalog | null = null;

/** The catalog of the baseline only. */
export function baselineCatalog(): Catalog {
  baselineCat ??= new Catalog();
  return baselineCat;
}
