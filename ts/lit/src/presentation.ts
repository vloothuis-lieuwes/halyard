import { initialValue, type Resolver } from "@sourcehaven/halyard";

/** Optional advice for one ordinary submit form. Absent names stay as sent. */
export type InputPresentation = "hidden" | "required";

/**
 * A locally registered, synchronous function. The first submit action carrying
 * its property supplies the configuration. Values are keyed by this form's
 * input names. Do not execute code from the page or use this for permissions.
 */
export type FormPresentation = (
  config: unknown,
  values: ReadonlyMap<string, unknown>,
) => ReadonlyMap<string, InputPresentation>;

/**
 * Like {@link FormPresentation}, for the form's own actions: it returns the
 * ids of the form actions to hide while the draft has these values. Hiding
 * is advice only: the server still decides every submit.
 */
export type FormActionPresentation = (
  config: unknown,
  values: ReadonlyMap<string, unknown>,
) => ReadonlySet<string>;

/** The advice for one form: by input block id, and the hidden form action ids. */
export interface FormAdvice {
  inputs: Map<string, InputPresentation>;
  actions: Set<string>;
}

/** Evaluate once per form and draft revision, never once per input. */
export function present(
  rules: ReadonlyMap<string, FormPresentation>,
  resolver: Resolver,
  form: string,
  draft: ReadonlyMap<string, unknown>,
  actionRules: ReadonlyMap<string, FormActionPresentation> = new Map(),
): FormAdvice | null {
  const inputs = resolver.formInputs(form);
  if (!inputs) return null;
  const actions = resolver.formActions(form);
  if (actions.some((a) => a.kind !== "submit")) return null;
  const values = (): Map<string, unknown> => {
    const out = new Map<string, unknown>();
    for (const { block, props } of inputs) {
      const v = !props.readonly && draft.has(block.id) ? draft.get(block.id) : initialValue(props);
      out.set(props.name, Array.isArray(v) ? v.slice() : v);
    }
    return out;
  };
  const advice: FormAdvice = { inputs: new Map(), actions: new Set() };
  let found = false;
  for (const action of actions) {
    for (const [key, fn] of rules) {
      if (!action.props || !Object.hasOwn(action.props, key)) continue;
      try {
        const states = fn(action.props[key], values());
        for (const { block, props } of inputs) {
          const state = states.get(props.name);
          // Never weaken a core requirement or require a read-only control.
          if ((state === "hidden" && !props.required) || (state === "required" && !props.readonly)) {
            advice.inputs.set(block.id, state);
          }
        }
        found = true;
      } catch {
        console.warn("halyard: form presentation failed, using the original form");
        return null;
      }
      break;
    }
    if (found) break;
  }
  let foundActions = false;
  let failed = false;
  // An autosave form shows all its actions, as in the other clients.
  for (const action of resolver.autosaveAction(form) ? [] : actions) {
    for (const [key, fn] of actionRules) {
      if (!action.props || !Object.hasOwn(action.props, key)) continue;
      try {
        const hidden = fn(action.props[key], values());
        // Only this form's own actions, and only to hide them.
        for (const a of actions) if (hidden.has(a.id)) advice.actions.add(a.id);
        foundActions = true;
      } catch {
        // Keep the advice, so the next edit runs the rule again.
        failed = true;
        console.warn("halyard: form action presentation failed, showing every action");
      }
      break;
    }
    if (foundActions) break;
  }
  return found || foundActions || failed ? advice : null;
}
