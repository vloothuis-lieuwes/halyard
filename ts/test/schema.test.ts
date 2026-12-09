import { readFileSync } from "node:fs";
import { join } from "node:path";
import { Ajv2020 } from "ajv/dist/2020.js";
import { describe, expect, it } from "vitest";
import { loadVectors, vectorDir } from "./vectors.js";

const readSchema = (name: string): { $id: string } =>
  JSON.parse(readFileSync(join(vectorDir, "..", "schema", name), "utf8")) as { $id: string };
const schema = readSchema("halyard.schema.json");
const manifestSchema = readSchema("manifest.schema.json");
const ajv = new Ajv2020({ allErrors: true, strict: false });
ajv.addSchema(manifestSchema);
ajv.addSchema(schema);
const page = ajv.getSchema(`${schema.$id}#/$defs/page`)!;
const frame = ajv.getSchema(`${schema.$id}#/$defs/frame`)!;
const submit = ajv.getSchema(`${schema.$id}#/$defs/submit`)!;
const manifests = ajv.getSchema(`${schema.$id}#/$defs/manifests`)!;
const catalog = ajv.getSchema(`${schema.$id}#/$defs/catalog`)!;
const shell = ajv.getSchema(`${schema.$id}#/$defs/shell`)!;

function isPage(v: unknown): boolean {
  return typeof v === "object" && v !== null && !Array.isArray(v) && "halyard" in v && "blocks" in v;
}

const knownRejected = new Set([
  "validate/half range",
  "outline/unsupported types",
  "frame/edit that does not decode reloads",
  "frame/edit inserting both a block and markup reloads",
  "nav/not a list",
  "nav/an entry without a string path",
  "check/duplicates are invalid",
  "check/more than 500 is invalid",
  "check/an empty list is absent",
  // A match that is not a string breaks the schema; clients read it as absent (spec 4.5).
  // Marks that break the schema on purpose; clients ignore them (spec 3.1).
  "marks/ignored marks",
  "marks/an ignored mark has no actions",
  "marks/marks not a list",
  "marks/only the first 256 entries",
  "marks/a non-string mark id does not count",
  "pair/a number reads as absent",
  "pair/a number never pairs across pages",
  "pair/null reads as absent",
  "robust/apply_frame: an edit op that is not an object reloads",
  // Region entries that break the schema on purpose; clients drop them (spec 10.2.1).
  "regions/a bad id is dropped",
  "regions/a missing type is dropped",
  "regions/at most 32 entries are used",
  // Facts that break the schema on purpose; clients drop, cut or report them (spec 2.2, 19).
  "facts/facts that are not a list read as absent",
  "facts/five facts are over the budget and all shown",
  "facts/over the client cap: 8 facts of 256 code points",
  "facts/an action that names no page action",
  "facts/facts that do not decode or have an empty value are dropped",
  "facts/a value that cleans to blank is dropped",
  "facts/the client budget counts kept facts",
  "facts/an empty tone is reported",
  "facts/an unknown tone reads as neutral",
  "facts/kind, raw and currency follow halyard.field",
  "facts/the outline prints the facts a client keeps",
  "facts/the outline cuts facts",
]);

for (const file of loadVectors()) {
  describe(`schema ${file.name}`, () => {
    for (const c of file.cases) {
      // The kinds page holds actions with a missing, unknown or malformed kind on purpose.
      // A class select that breaks the grammar breaks the schema on purpose; clients read it as absent (spec 6.8).
      const badSelect = Object.values(c.page?.classes ?? {}).some((k) => k.select !== undefined && !/^[a-z0-9._-]{1,64}$/.test(k.select));
      const rejected =
        knownRejected.has(`${file.name}/${c.name}`) || (file.name === "actions" && c.name.startsWith("kinds: ")) || badSelect;
      const test = rejected ? it.fails : it;
      test(c.name, () => {
        const docs: [string, unknown, typeof page][] = [];
        if (c.page) docs.push(["page", c.page, page]);
        if (c.new) docs.push(["new", c.new, page]);
        if (isPage(c.expect)) docs.push(["expect", c.expect, page]);
        if (c.frame) docs.push(["frame", c.frame, frame]);
        if (c.submit) docs.push(["submit", c.submit, submit]);
        if (c.shell) docs.push(["shell", c.shell, shell]);
        for (const [i, s] of (c.pending ?? []).entries()) docs.push([`pending ${i}`, s, submit]);
        if (c.manifests) docs.push(["manifests", { manifests: c.manifests }, manifests]);
        if (c.op === "sse" || c.op === "sse_bytes") for (const [i, f] of (c.expect as unknown[]).entries()) docs.push([`frame ${i}`, f, frame]);
        for (const [name, doc, validate] of docs) {
          expect(validate(doc) ? null : { name, errors: validate.errors }).toBeNull();
        }
      });
    }
  });
}

describe("schema documents", () => {
  it("accepts the baseline manifest", () => {
    const doc = { manifests: [JSON.parse(readFileSync(join(vectorDir, "..", "manifests", "halyard.json"), "utf8"))] };
    expect(manifests(doc) ? null : manifests.errors).toBeNull();
  });

  it("accepts a catalog", () => {
    const doc = { types: [{ kind: "block", name: "halyard.entry@1" }] };
    expect(catalog(doc) ? null : catalog.errors).toBeNull();
  });
});
