import { describe, expect, it } from "vitest";
import {
  marks,
  menuEntries,
  currentEntry,
  tooManyMainEntries,
  mainEntries,
  menuKeys,
  menuOf,
  menuOpen,
  menuNavigate,
  pair,
  parseRaw,
  applyFallback,
  applyFrame,
  Catalog,
  decorFor,
  formatCaps,
  capsHash,
  capsSnap,
  parseCapsValue,
  parseCaps,
  type Kind,
  diff,
  diffEdit,
  display,
  FallbackError,
  flatten,
  optimistic,
  optimisticMove,
  optimisticSet,
  outline,
  pageFacts,
  navigate,
  navFallbackAction,
  navFallbackOutcome,
  capsFallbackPage,
  capsFallbackShell,
  check,
  selectKey,
  bulkActions,
  dropZones,
  relationPath,
  createEntries,
  suggestEntries,
  suggestQuery,
  suggestChoices,
  searchPath,
  searchResults,
  regionKeep,
  regionNavigate,
  regionOpen,
  regionInPlace,
  regionsOf,
  parseQuery,
  refreshPreconditions,
  readFrames,
  Resolver,
  screens,
  SSEParser,
  streamStatus,
  tree,
  validate,
  type Action,
  type Outcome,
  type Frame,
  type Page,
  type TreeNode,
} from "../src/index.js";
import { buildScale, loadVectors, scaleTask, type ScaleInput, type VectorCase } from "./vectors.js";

function treeJSON(n: TreeNode): unknown[] {
  return n.children.map((c) => (c.block ? c.block.id : { m: c.markup!.id, c: treeJSON(c) }));
}

function findAction(p: Page, id: string | undefined): Action {
  const a = p.actions?.find((x) => x.id === id);
  if (!a) throw new Error(`no action ${id}`);
  return a;
}

/** Feeds base64 chunks as raw bytes through readFrames, as a fetch body arrives. */
async function sseBytes(chunks: string[]): Promise<Frame[]> {
  const body = new ReadableStream<Uint8Array>({
    start(ctl) {
      for (const ch of chunks) ctl.enqueue(new Uint8Array(Buffer.from(ch, "base64")));
      ctl.close();
    },
  });
  const out: Frame[] = [];
  for await (const f of readFrames(body)) out.push(f);
  return out;
}

function runScale(c: VectorCase): void {
  const want = c.expect as Record<string, unknown>;
  const big = buildScale(c.gen!);
  const small = buildScale(c.small!);
  for (const task of c.run!) {
    expect(JSON.parse(JSON.stringify(scaleTask(big, task)) ?? "null"), task).toStrictEqual(want[task]);
  }
  if (!c.ratio) return;
  const timeAll = (input: ScaleInput): number => {
    let best = Infinity;
    for (let i = 0; i < 3; i++) {
      const start = performance.now();
      for (const task of c.run!) scaleTask(input, task);
      best = Math.min(best, performance.now() - start);
    }
    return best;
  };
  timeAll(small); // warm-up
  const ts = timeAll(small);
  const tb = timeAll(big);
  const ratio = tb / ts;
  console.log(`scale ${c.name}: small ${ts.toFixed(1)} ms, big ${tb.toFixed(1)} ms, ratio ${ratio.toFixed(1)}`);
  if (tb >= 200 && ratio > c.ratio) {
    expect.fail(
      `8 times the input took ${ratio.toFixed(1)} times as long (${tb.toFixed(1)} ms against ${ts.toFixed(1)} ms), over ${c.ratio}: the work grows faster than linear`,
    );
  }
}

function run(c: VectorCase): unknown {
  const r = (): Resolver =>
    new Resolver(c.page, { catalog: new Catalog(c.manifests), caps: c.caps ? parseCaps(c.caps) ?? [] : [] });
  const types = (): Catalog["propTypes"] => new Catalog(c.manifests).propTypes;
  switch (c.op) {
    case "tree":
      return treeJSON(tree(c.page));
    case "validate":
      return validate(c.page)?.code ?? null;
    case "outline":
      return outline(c.page);
    case "facts":
      return pageFacts(c.page);
    case "page_actions":
      return r().pageActions().map((a) => a.id);
    case "markup_actions":
      return r().markupActions(c.id!).map((a) => a.id);
    case "form_inputs":
      return r().formBlocks(c.id!).map((b) => b.id);
    case "block_actions":
      return r().blockActions(c.id!).map((a) => a.id);
    case "mark_actions":
      return r().markActions(c.id!).map((a) => a.id);
    case "marks": {
      const b = c.page.blocks.find((x) => x.id === c.id);
      return b ? marks(b) : [];
    }
    case "field_actions":
      return r().fieldActions(c.id!, c.field!).map((a) => a.id);
    case "drop_targets":
      return r().dropTargets(c.action!, c.id!);
    case "preconditions":
      return r().preconditions(findAction(c.page, c.action), c.id!);
    case "fill":
      return r().fill(findAction(c.page, c.action), c.subject ?? "", c.target ?? "");
    case "query": {
      const q = r().query(findAction(c.page, c.action), c.values ?? {});
      return q.ok ? q.path : q.reason === "not_offered" ? null : q.reason;
    }
    case "form_actions":
      return r().formActions(c.id!).map((a) => a.id);
    case "form_enter":
      return r().enterAction(c.id!)?.id ?? null;
    case "commit": {
      const a = r().autosaveAction(c.id!);
      if (!a) return null;
      const res = r().changeSubmit(a, c.id!, c.input!, c.kept, c.effective);
      if (res.ok) return { action: a.id, values: res.values, preconditions: res.preconditions };
      return res.reason === "not_offered" ? null : res.reason;
    }
    case "parse_query":
      return parseQuery(c.path!);
    case "apply_frame":
      return applyFrame(c.page, c.frame!);
    case "diff": {
      const f = (c.edit ? diffEdit : diff)(c.page, c.new!);
      if (f.page) return { kind: "page" };
      expect(JSON.parse(JSON.stringify(applyFrame(c.page, f)))).toStrictEqual(c.new);
      if (f.edit)
        return {
          kind: "edit",
          ops: f.edit.ops ?? [],
          blocks: (f.edit.blocks ?? []).map((b) => b.id),
          markup: (f.edit.markup ?? []).map((m) => m.id),
          classes: Object.keys(f.edit.classes ?? {}).sort(),
        };
      return {
        kind: "patch",
        blocks: (f.patch?.blocks ?? []).map((b) => b.id),
        markup: (f.patch?.markup ?? []).map((m) => m.id),
        classes: Object.keys(f.patch?.classes ?? {}).sort(),
      };
    }
    case "move":
      return optimisticMove(c.page, c.id!, c.target!);
    case "set":
      return optimisticSet(c.page, types(), c.id!, c.field!, c.value!);
    case "flatten": {
      const { blocks, markup } = flatten(tree(c.page));
      return { ...c.page, blocks, markup };
    }
    case "optimistic":
      return optimistic(c.page, c.submit!, { types: types() });
    case "display":
      return display(c.page, c.pending!, { types: types() });
    case "refresh_preconditions":
      return refreshPreconditions(c.submit!, c.answers!) ?? {};
    case "field_raw":
      return parseRaw(c.kind!, c.raw!, c.currency);
    case "decode":
      return new Catalog(c.manifests).decode(c.kind as Kind, c.type!, c.props);
    case "caps":
      return parseCaps(c.caps!);
    case "decor": {
      const caps = new Set(parseCaps(c.caps ?? ""));
      return decorFor(new Catalog(c.manifests), (n) => caps.has(n), c.kind as "block" | "markup" | "page", c.type!, c.decor);
    }
    case "format_caps":
      return formatCaps(c.names!);
    case "caps_hash":
      return capsHash(c.names!);
    case "caps_value":
      return parseCapsValue(c.caps!);
    case "caps_snap":
      return capsSnap(c.profiles!, c.posted!);
    case "sse": {
      const p = new SSEParser();
      return c.chunks!.flatMap((ch) => p.push(ch));
    }
    case "pair":
      return pair(c.page, c.new!, c.same ?? false);
    case "sse_bytes":
      return sseBytes(c.chunks_b64!);
    case "stream_status":
      return streamStatus(c.status!);
    case "fill_until":
      return r().fillUntil(findAction(c.page, c.action), c.subject ?? "", c.target ?? "");
    case "navigate":
      return navigate(c.stack!, c.nav!, c.home!);
    case "screens":
      return screens(c.submit!);
    case "nav_fallback_outcome":
      return navFallbackOutcome(c.item as Outcome);
    case "nav_fallback_action":
      return navFallbackAction(c.item as Action);
    case "prefetch_paths":
      return new Resolver(c.page).prefetchPaths();
    case "regions_of":
      return regionsOf(c.page, c.shell);
    case "region_open":
      return regionOpen(c.regions!, c.stacks ?? {}, c.from ?? null, c.open!, c.from_depth);
    case "region_in_place":
      return regionInPlace(c.regions!, c.stacks ?? {}, c.from!, c.to!, c.from_depth);
    case "menu_open":
      return menuOpen(c.regions!, c.stacks ?? {}, { path: c.path!, action: c.action as unknown as Action }, c.task ?? false);
    case "menu_stack":
      return menuNavigate(c.stack!, { path: c.path!, action: c.action as unknown as Action });
    case "region_navigate":
      return regionNavigate(c.rule, c.stack!, c.nav!);
    case "region_keep":
      return regionKeep(c.before!, c.after!, c.stacks ?? {});
    case "caps_fallback":
      return capsFallbackPage(c.page, parseCaps(c.caps!)!);
    case "caps_fallback_shell":
      return capsFallbackShell(c.shell!, parseCaps(c.caps!)!);
    case "menu_entries":
      return menuEntries(r()).map(({ id, label, path }) => ({ id, label, path }));
    case "menu_main":
      return mainEntries(r()).map((e) => e.id);
    case "menu_keys":
      return Object.fromEntries(menuKeys(r()));
    case "current_entry":
      return currentEntry(menuEntries(r()), c.path!)?.id ?? null;
    case "menu_too_many_main":
      return tooManyMainEntries(r());
    case "menu_of":
      return menuOf(c.shell, c.page);
    case "relation_path":
      return relationPath(c.source, c.text!);
    case "create_entries":
      return createEntries(c.create!, c.text!);
    case "suggest_entries":
      return suggestEntries(c.suggest!);
    case "suggest_query":
      return suggestQuery(suggestEntries(c.suggest!), c.text!, c.caret!);
    case "suggest_choices":
      return suggestChoices(c.page);
    case "search_path":
      return searchPath(c.shell, c.text!);
    case "search_results":
      return searchResults(r());
    case "select_key":
      return selectKey(r(), c.id!);
    case "bulk_actions":
      return bulkActions(r(), c.ids!).map((a) => ({ action: a.action.id, subjects: a.subjects }));
    case "drop_zones":
      return dropZones(r(), c.action!, c.ids!);
    case "check": {
      const res = check(c.page, c.submit!);
      if (res.action) return { action: res.action.id };
      const { detail: _d, ...p } = res.problem!;
      return p;
    }
    case "fallback": {
      const caps = parseCaps(c.caps ?? "");
      if (!caps) throw new Error(`bad caps ${c.caps}`);
      try {
        return applyFallback(new Catalog(c.manifests), caps, c.page, { strict: c.strict ?? false });
      } catch (e) {
        if (e instanceof FallbackError) return "error";
        throw e;
      }
    }
    default:
      throw new Error(`unknown op ${c.op}`);
  }
}

/**
 * Vectors that contradict the spec, by file and case name, with the reason.
 * They run as expected failures, so a fixed vector shows up here.
 */
const SUSPECT: Record<string, string> = {};

for (const file of loadVectors()) {
  describe(file.name, () => {
    for (const c of file.cases) {
      if (c.op === "scale") {
        it(c.name, () => runScale(c), 120_000);
        continue;
      }
      const test = SUSPECT[`${file.name}/${c.name}`] ? it.fails : it;
      test(c.name, async () => {
        expect(JSON.parse(JSON.stringify(await run(c)) ?? "null")).toStrictEqual(c.expect);
      });
    }
  });
}
