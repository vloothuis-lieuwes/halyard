import { describe, expect, it } from "vitest";
import { pickLang, usableLocale, usableTimeZone } from "../src/index.js";

describe("locale", () => {
  it("picks exact, then first subtag, then the fallback", () => {
    expect(pickLang("nl", ["en", "nl"], "en")).toBe("nl");
    expect(pickLang("en-GB", ["en", "nl"], "en")).toBe("en");
    expect(pickLang("NL-be", ["en", "nl"], "en")).toBe("nl");
    expect(pickLang("fr", ["en", "nl"], "en")).toBe("en");
    expect(pickLang(undefined, ["en", "nl"], "en")).toBe("en");
  });
  it("accepts only usable zones and tags", () => {
    expect(usableTimeZone("Europe/Amsterdam")).toBe("Europe/Amsterdam");
    expect(usableTimeZone("Mars/Base")).toBeUndefined();
    expect(usableLocale("nl-NL")).toBe("nl-NL");
    expect(usableLocale("not a tag")).toBeUndefined();
  });
});
