/** The most characters a field's raw value may have (spec 17). */
export const MAX_RAW = 64;

/** The typed value of a field (spec 17). `currency` is empty unless `kind` is `money`. */
export interface RawValue {
  kind: "date" | "instant" | "number" | "money";
  raw: string;
  currency: string;
}

const DATE = /^(\d{4})-(\d{2})-(\d{2})$/;
const INSTANT = /^(\d{4}-\d{2}-\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.\d{1,9})?(?:Z|[+-](\d{2}):(\d{2}))$/;
const NUMBER = /^-?(?:0|[1-9]\d*)(?:\.\d+)?$/;
const NEGATIVE_ZERO = /^-0(?:\.0+)?$/;
const CURRENCY = /^[A-Z]{3}$/;

function isDate(s: string): boolean {
  const m = DATE.exec(s);
  if (!m) return false;
  const [y, mo, d] = [Number(m[1]), Number(m[2]), Number(m[3])];
  if (mo < 1 || mo > 12 || d < 1) return false;
  const leap = y % 4 === 0 && (y % 100 !== 0 || y % 400 === 0);
  const days = [31, leap ? 29 : 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31][mo - 1]!;
  return d <= days;
}

function isInstant(s: string): boolean {
  const m = INSTANT.exec(s);
  if (!m || !isDate(m[1]!)) return false;
  if (Number(m[2]) > 23 || Number(m[3]) > 59 || Number(m[4]) > 59) return false;
  if (m[5] !== undefined && (Number(m[5]) > 23 || Number(m[6]) > 59)) return false;
  return !s.endsWith("-00:00");
}

function isNumber(s: string): boolean {
  return NUMBER.test(s) && !NEGATIVE_ZERO.test(s);
}

/**
 * Reads the typed value of a field from its `kind`, `raw` and `currency`
 * (spec 17). Answers `null` when the field has no raw value: an empty or
 * unknown kind, or an empty raw. Answers `"malformed"` when `raw` or
 * `currency` is not well formed; the client then shows `value` and
 * reports it to developers (spec 19).
 */
export function parseRaw(kind: string, raw: string, currency = ""): RawValue | null | "malformed" {
  if (raw === "") return null;
  let good: boolean;
  switch (kind) {
    case "date":
      good = isDate(raw);
      break;
    case "instant":
      good = isInstant(raw);
      break;
    case "number":
      good = isNumber(raw);
      break;
    case "money":
      good = isNumber(raw) && CURRENCY.test(currency);
      break;
    default:
      return null;
  }
  if (!good || raw.length > MAX_RAW) return "malformed";
  return { kind, raw, currency: kind === "money" ? currency : "" };
}
