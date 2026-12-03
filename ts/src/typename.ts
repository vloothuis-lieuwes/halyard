const TYPE_NAME = /^([a-z][a-z0-9-]*)(?:@([1-9][0-9]{0,8}))?$/;

/** A parsed type name (spec 2.1). */
export interface TypeName {
  name: string;
  major: number;
}

/** Parses a type name. `name` alone means `name@1`. Returns null for an invalid name. */
export function parseTypeName(s: string): TypeName | null {
  const m = TYPE_NAME.exec(s);
  if (!m) return null;
  return { name: m[1]!, major: m[2] ? Number(m[2]) : 1 };
}

/** Returns the canonical form `name@major`, or s unchanged when it is not a valid type name. */
export function canonical(s: string): string {
  const t = parseTypeName(s);
  return t ? `${t.name}@${t.major}` : s;
}

/** Reports whether a and b name the same type. */
export function sameType(a: string, b: string): boolean {
  return canonical(a) === canonical(b);
}
