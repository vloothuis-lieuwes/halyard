const TYPE_NAME = /^([a-z][a-z0-9-]*)\.([a-z][a-z0-9-]*)@([1-9][0-9]{0,8})$/;
const CORE_WORD = /^[a-z][a-z0-9-]*$/;

/** A parsed type name `vocab.name@major` (spec 2.1). */
export interface TypeName {
  vocab: string;
  /** The name part: the text between `.` and `@`. */
  name: string;
  major: number;
}

/**
 * Parses a type name. Only the canonical form `vocab.name@major` is a type
 * name: `card`, `card@1` and `ui.card` are not. Returns null for an invalid
 * name. Two type names are equal when they are equal byte for byte.
 */
export function parseTypeName(s: string): TypeName | null {
  const m = TYPE_NAME.exec(s);
  if (!m) return null;
  return { vocab: m[1]!, name: m[2]!, major: Number(m[3]) };
}

/** Reports whether s is a type name (spec 2.1). */
export function isTypeName(s: string): boolean {
  return TYPE_NAME.test(s);
}

/** Returns the name part of a type name, or null when s is not one. */
export function namePart(s: string): string | null {
  return parseTypeName(s)?.name ?? null;
}

/** Reports whether s is a core word, such as a core action kind (spec 6.1.1). */
export function isCoreWord(s: string): boolean {
  return CORE_WORD.test(s);
}
