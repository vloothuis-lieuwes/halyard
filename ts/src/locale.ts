/**
 * Picks the closest language a client has for a BCP 47 tag (spec 10): the
 * exact tag, then its first subtag, then `fallback`. Tags compare case
 * insensitively; the answer is the key as given in `have`.
 */
export function pickLang(tag: unknown, have: Iterable<string>, fallback: string): string {
  if (typeof tag !== "string" || tag === "") return fallback;
  const keys = [...have];
  const find = (t: string): string | undefined => keys.find((k) => k.toLowerCase() === t.toLowerCase());
  return find(tag) ?? find(tag.split("-")[0]!) ?? fallback;
}

/** Answers a time zone that Intl accepts, or undefined for the device's (spec 10). */
export function usableTimeZone(tz: unknown): string | undefined {
  if (typeof tz !== "string" || tz === "") return undefined;
  try {
    new Intl.DateTimeFormat("en", { timeZone: tz });
    return tz;
  } catch {
    return undefined;
  }
}

/** Answers a locale tag that Intl accepts, or undefined for the device's. */
export function usableLocale(tag: unknown): string | undefined {
  if (typeof tag !== "string" || tag === "") return undefined;
  try {
    return Intl.getCanonicalLocales(tag)[0];
  } catch {
    return undefined;
  }
}
