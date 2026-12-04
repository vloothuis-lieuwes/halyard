import { describe, expect, it } from "vitest";
import {
  pair,
  applyFallback,
  applyFrame,
  Catalog,
  canonical,
  decorFor,
  formatCaps,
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
  navigate,
  navFallbackAction,
  navFallbackOutcome,
  capsFallbackPage,
  capsFallbackShell,
  check,
  relationPath,
  sideNavigate,
  sidePath,
  parseQuery,
  refreshPreconditions,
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
import { loadVectors, type VectorCase } from "./vectors.js";

function treeJSON(n: TreeNode): unknown[] {
  return n.children.map((c) => (c.block ? c.block.id : { m: c.markup!.id, c: treeJSON(c) }));
}

function findAction(p: Page, id: string | undefined): Action {
  const a = p.actions?.find((x) => x.id === id);
  if (!a) throw new Error(`no action ${id}`);
  return a;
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
    case "page_actions":
      return r().pageActions().map((a) => a.id);
    case "markup_actions":
      return r().markupActions(c.id!).map((a) => a.id);
    case "block_actions":
      return r().blockActions(c.id!).map((a) => a.id);
    case "field_actions":
      return r().fieldActions(c.id!, c.field!).map((a) => a.id);
    case "drop_targets":
      return r().dropTargets(c.action!, c.id!);
    case "preconditions":
      return r().preconditions(findAction(c.page, c.action), c.id!);
    case "fill":
      return r().fill(findAction(c.page, c.action), c.subject ?? "", c.target ?? "");
    case "query": {
      const q = r().query(findAction(c.page, c.action), c.subject ?? "", c.target ?? "", c.values ?? {});
      return q.ok ? q.path : q.reason === "not_offered" ? null : q.reason;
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
    case "decode":
      return new Catalog(c.manifests).decode(c.kind as Kind, c.type!, c.props);
    case "caps":
      return parseCaps(c.caps!);
    case "decor": {
      const caps = new Set(parseCaps(c.caps ?? ""));
      return decorFor(new Catalog(c.manifests), (n) => caps.has(canonical(n)), c.kind as "block" | "markup", c.type!, c.decor);
    }
    case "format_caps":
      return formatCaps(c.names!);
    case "sse": {
      const p = new SSEParser();
      return c.chunks!.flatMap((ch) => p.push(ch));
    }
    case "pair":
      return pair(c.page, c.new!, c.same ?? false);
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
    case "side_path":
      return sidePath(c.page, c.shell);
    case "side_navigate":
      return sideNavigate(c.stack!, c.nav!);
    case "caps_fallback":
      return capsFallbackPage(c.page, parseCaps(c.caps!)!);
    case "caps_fallback_shell":
      return capsFallbackShell(c.shell!, parseCaps(c.caps!)!);
    case "relation_path":
      return relationPath(c.source, c.text!);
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

for (const file of loadVectors()) {
  describe(file.name, () => {
    for (const c of file.cases) {
      it(c.name, () => {
        expect(JSON.parse(JSON.stringify(run(c)) ?? "null")).toStrictEqual(c.expect);
      });
    }
  });
}
