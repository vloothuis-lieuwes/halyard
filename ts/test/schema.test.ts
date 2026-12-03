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
  // The kinds page holds actions with a missing, unknown or malformed kind on purpose.
  "actions/kinds: page actions by kind",
  "actions/kinds: vocabulary kinds not in caps are not offered",
  "actions/kinds: vocabulary kinds without their manifest are not offered",
  "actions/kinds: block actions; gestures only of kind open or submit",
  "actions/kinds: a drop of kind open needs a class",
  "actions/kinds: drop targets of an open drop",
  "actions/kinds: no drop targets without a class",
  "actions/kinds: no drop targets for a vocabulary kind",
  "actions/kinds: field actions of kind open and vocabulary kinds need no class",
]);

for (const file of loadVectors()) {
  describe(`schema ${file.name}`, () => {
    for (const c of file.cases) {
      const test = knownRejected.has(`${file.name}/${c.name}`) ? it.fails : it;
      test(c.name, () => {
        const docs: [string, unknown, typeof page][] = [];
        if (c.page) docs.push(["page", c.page, page]);
        if (c.new) docs.push(["new", c.new, page]);
        if (isPage(c.expect)) docs.push(["expect", c.expect, page]);
        if (c.frame) docs.push(["frame", c.frame, frame]);
        if (c.submit) docs.push(["submit", c.submit, submit]);
        for (const [i, s] of (c.pending ?? []).entries()) docs.push([`pending ${i}`, s, submit]);
        if (c.manifests) docs.push(["manifests", { manifests: c.manifests }, manifests]);
        if (c.op === "sse") for (const [i, f] of (c.expect as unknown[]).entries()) docs.push([`frame ${i}`, f, frame]);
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
    const doc = { types: [{ kind: "block", name: "entry@1" }] };
    expect(catalog(doc) ? null : catalog.errors).toBeNull();
  });
});
