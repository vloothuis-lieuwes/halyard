import { applicableSubjects } from "./bulk.js";
import { navigate, outcomeNav, type Nav } from "./nav.js";
import { Resolver, isQueryForm } from "./resolver.js";
import { PageSession } from "./session.js";
import { SubmitQueue } from "./queue.js";
import type { Outcome, Page, Screen, Submit } from "./types.js";

export interface JourneyStep extends Partial<Pick<Submit, "subject" | "subjects" | "action" | "target" | "field" | "values">> {
  actor?: number;
  op?: "refresh" | "stream" | "back" | "menu";
  change?: string;
  from: string;
  result: string;
  focus?: string;
  choice?: string;
  to?: string;
}

export interface Interaction {
  step: JourneyStep;
  before: Page;
  submit?: Submit;
  outcome?: Outcome;
  stack: Screen[];
  after: Page;
}

export interface Journey {
  version: 1;
  seed: string;
  home: string;
  start: string;
  menu?: string;
  events: Interaction[];
}

function canonical(value: unknown): string | undefined {
  return JSON.stringify(value, (_, v) => v && typeof v === "object" && !Array.isArray(v)
    ? Object.fromEntries(Object.keys(v).sort().map(k => [k, v[k]])) : v);
}

/** Replay a Go journey without network access. The callback may keep model
 * state and throw an assertion error, including from an async test. */
export async function replayJourney(j: Journey, check: (event: Interaction, index: number) => void | Promise<void>) {
  if (j.version !== 1) throw Error("Unsupported journey version");
  const actors = new Map<number, { stack: Screen[]; page: Page }>();
  for (const [index, e] of j.events.entries()) {
    const { step: s, before, outcome } = e;
    const actor = s.actor ?? 0;
    const previous = actors.get(actor);
    const stack = previous?.stack ?? [{ path: j.start }];
    function verify(ok: unknown, what: string): asserts ok {
      if (!ok) throw Error(`Seed ${j.seed} step ${index + 1}: ${what}`);
    }
    verify(before.path === stack.at(-1)?.path && s.from === before.path &&
      (!previous || canonical(previous.page) === canonical(before)), "discontinuous page");
    let nav: Nav = {};
    let sent: Submit | undefined;
    let page = before;
    switch (s.op) {
      case "back": nav.dismiss = true; break;
      case "menu": nav.to = before.menu || j.menu; break;
      case "stream": case "refresh": page = e.after; break;
      case undefined: {
        const r = new Resolver(before);
        const a = before.actions?.find(a => a.id === s.action);
        verify(a && r.runs(a), "action unavailable");
        const subject = a.scope.level === "page" ? before.subject ?? "" : s.subject ?? "";
        if (s.subjects) verify(canonical(applicableSubjects(r, a, s.subjects, s.target)) === canonical(s.subjects), "bulk subjects");
        else if (a.scope.gesture === "drop") verify(r.dropTargets(a.id, subject).includes(s.target!), "drop target");
        if (a.kind === "submit") {
          verify(outcome && [outcome.outcome, ...(outcome.refused ?? []).map(p => p.code)].join("/") === s.result, "missing or inconsistent answer");
          let values = s.values;
          if (s.change) {
            const change = r.changeSubmit(a, s.subject!, s.change, values?.[s.change]);
            verify(change.ok, "autosave");
            values = change.values;
          } else if (a.form) {
            verify(r.formActions(a.form).includes(a), "form action");
            const form = r.formValues(a.form, values);
            verify(form.ok, "form values");
            values = form.values;
          }
          let loaded = false;
          const session = new PageSession(new SubmitQueue({
            async page() {
              if (loaded) return e.after;
              loaded = true;
              return before;
            },
            async submit(request) { sent = request; return outcome!; },
          }), before.path);
          try {
            await session.load();
            const result = await session.submit(a, { ...s, values, stack });
            nav = outcomeNav(result);
            if (session.gone && !nav.to && !nav.dismiss) nav.dismiss = true;
            verify(!session.pending.length, "pending submit");
            page = session.confirmed ?? before;
          } finally { session.close(); }
        } else if (isQueryForm(a)) {
          const q = r.query(a, s.values);
          verify(q.ok, "query");
          nav = { to: q.path, intent: a.intent };
        } else {
          nav = { to: r.fill(a, subject, s.target) ?? undefined, intent: a.intent,
            dismiss: a.kind === "dismiss", until: r.fillUntil(a, subject, s.target) ?? undefined };
        }
        break;
      }
      default: throw Error("Unknown journey operation");
    }
    verify((outcome || s.result === "navigate") && (s.focus ?? "") === (outcome?.focus ?? "") &&
      (s.to ?? "") === (outcome?.to ?? "") && (s.choice ?? "") === (outcome?.choice?.value ?? ""), "observations");
    verify(!!sent === !!outcome && canonical(sent) === canonical(e.submit), "submit");
    const next = navigate(stack, nav, j.home);
    verify(canonical(next) === canonical(e.stack) && next.at(-1)?.path === e.after.path, "navigation");
    if (nav.to || nav.dismiss) page = e.after;
    verify(canonical(page) === canonical(e.after), "settled page");
    actors.set(actor, { stack: next, page });
    await check({ ...e, stack: next, submit: sent, after: page }, index);
  }
}
