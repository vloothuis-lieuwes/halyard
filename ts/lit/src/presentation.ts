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

/** Evaluate once per form and draft revision, never once per input. */
export function present(
  rules: ReadonlyMap<string, FormPresentation>,
  resolver: Resolver,
  form: string,
  draft: ReadonlyMap<string, unknown>,
): Map<string, InputPresentation> | null {
  const inputs = resolver.formInputs(form);
  if (!inputs) return null;
  const actions = resolver.formActions(form);
  if (actions.some((a) => a.kind !== "submit" || a.commit === "change")) return null;
  for (const action of actions) {
    for (const [key, fn] of rules) {
      if (!action.props || !Object.hasOwn(action.props, key)) continue;
      const values = new Map<string, unknown>();
      for (const { block, props } of inputs) {
        const v = !props.readonly && draft.has(block.id) ? draft.get(block.id) : initialValue(props);
        values.set(props.name, Array.isArray(v) ? v.slice() : v);
      }
      try {
        const advice = fn(action.props[key], values);
        const result = new Map<string, InputPresentation>();
        for (const { block, props } of inputs) {
          const state = advice.get(props.name);
          // Never weaken a core requirement or require a read-only control.
          if ((state === "hidden" && !props.required) || (state === "required" && !props.readonly)) {
            result.set(block.id, state);
          }
        }
        return result;
      } catch {
        console.warn("halyard: form presentation failed, using the original form");
        return null;
      }
    }
  }
  return null;
}
