import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";
import {
  parseImports,
  parseDeclared,
  declaredNames,
  findMissing,
  formatMissing,
  readInputs,
} from "./imports-check.mjs";

const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

const SAMPLE_TYPINGS = [
  'declare module "gpui-kit" {',
  "  export function div(): X;",
  "}",
  'declare module "gpui-base" {',
  "  export function v_resizable(id: string): X;",
  "}",
].join("\n");

test("R22 R23: every import of main.js is declared in gpui-kit.d.ts", () => {
  const { main, typings } = readInputs(dir);
  const missing = findMissing(parseImports(main), parseDeclared(typings));
  assert.deepEqual(missing, [], formatMissing(missing));
});

test("R21: v_resizable and resizable_panel come from gpui-base", () => {
  const { main } = readInputs(dir);
  const imports = parseImports(main);
  for (const name of ["v_resizable", "resizable_panel"]) {
    const found = imports.filter((i) => i.names.includes(name));
    assert.equal(found.length, 1, `${name} imported once`);
    assert.equal(found[0].module, "gpui-base");
  }
  const kit = imports.filter((i) => i.module === "gpui-kit");
  for (const i of kit) {
    assert.ok(!i.names.includes("v_resizable"));
    assert.ok(!i.names.includes("resizable_panel"));
  }
});

test("R24: a name imported from the wrong module is reported", () => {
  const typings = parseDeclared(SAMPLE_TYPINGS);
  const wrong = parseImports('import { div, v_resizable } from "gpui-kit";');
  assert.deepEqual(findMissing(wrong, typings), [{ module: "gpui-kit", name: "v_resizable" }]);
  const right = parseImports(
    'import { div } from "gpui-kit";\nimport { v_resizable } from "gpui-base";',
  );
  assert.deepEqual(findMissing(right, typings), []);
});

test("R25: an undeclared module is reported", () => {
  const problems = findMissing(
    parseImports('import { x } from "nope";'),
    parseDeclared(SAMPLE_TYPINGS),
  );
  assert.equal(problems.length, 1);
  assert.equal(problems[0].module, "nope");
});

test("R26: formatMissing names each module and name", () => {
  const text = formatMissing([
    { module: "gpui-kit", name: "alpha" },
    { module: "gpui-base", name: "beta" },
  ]);
  for (const word of ["gpui-kit", "alpha", "gpui-base", "beta"]) {
    assert.ok(text.includes(word), word);
  }
});

test("R27: readInputs throws when gpui-kit.d.ts is missing", () => {
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "refs-"));
  try {
    fs.writeFileSync(path.join(tmp, "main.js"), "");
    assert.throws(() => readInputs(tmp), (err) => err.message.includes("gpui-kit.d.ts"));
  } finally {
    fs.rmSync(tmp, { recursive: true, force: true });
  }
});

test("R28: the check file does not import main.js", () => {
  const text = fs.readFileSync(path.join(dir, "test", "imports-check.mjs"), "utf8");
  assert.doesNotMatch(text, /import[^;]*from\s*["']\.\.\/main\.js["']/);
});

test("R29: relative imports are skipped", () => {
  const text = 'import { a } from "./model.js";\nimport { b } from "../x.js";';
  assert.equal(parseImports(text).length, 0);
});

test("parser: multi-line braces, namespace, default and re-exports", () => {
  const [multi] = parseImports('import {\n a,\n b as c,\n} from "m";');
  assert.deepEqual(multi.names, ["a", "b"]);
  const [ns] = parseImports('import * as fs from "fs/promises";');
  assert.equal(ns.namespace, true);
  assert.deepEqual(ns.names, []);
  const [def] = parseImports('import X from "m";');
  assert.equal(def.defaultName, "X");
  const map = parseDeclared(
    [
      'declare module "gpui-kit" {',
      "  export function div(): X;",
      "}",
      'declare module "other" {',
      '  export * from "gpui-kit";',
      "}",
    ].join("\n"),
  );
  assert.ok(declaredNames(map, "other").has("div"));
  assert.equal(declaredNames(map, "missing"), null);
});
