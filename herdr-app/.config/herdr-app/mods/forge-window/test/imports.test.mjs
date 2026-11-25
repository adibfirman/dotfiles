import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const dirname = path.dirname(fileURLToPath(import.meta.url));
const mods = path.resolve(dirname, "../..");
const folders = ["forge-window", "prs", "forge-refs"];
const importRe = /(?:from\s+|import\s*\(?\s*)["'](\.[^"']*)["']/g;

function jsFiles(dir) {
  const files = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === "test" || entry.name === "node_modules") continue;
      files.push(...jsFiles(full));
    } else if (entry.isFile() && entry.name.endsWith(".js")) {
      files.push(full);
    }
  }
  return files;
}

function relativeImports(text) {
  return [...text.matchAll(importRe)].map((match) => match[1]);
}

function importsOf(folderRoot) {
  const found = [];
  for (const file of jsFiles(folderRoot)) {
    for (const spec of relativeImports(fs.readFileSync(file, "utf8"))) {
      found.push({ file, spec, target: path.resolve(path.dirname(file), spec) });
    }
  }
  return found;
}

for (const folder of folders) {
  test(`R36: ${folder} imports only inside its folder`, () => {
    const folderRoot = path.join(mods, folder);
    const bad = [];
    for (const { file, spec, target } of importsOf(folderRoot)) {
      const rel = path.relative(folderRoot, target);
      if (rel.startsWith("..") || path.isAbsolute(rel)) {
        bad.push({ file: path.relative(mods, file), spec });
      }
    }
    assert.deepEqual(bad, [], "imports outside the mod folder: " + JSON.stringify(bad));
  });
}

test("R36: every relative import resolves to a file", () => {
  const missing = [];
  for (const folder of folders) {
    for (const { file, spec, target } of importsOf(path.join(mods, folder))) {
      if (!fs.existsSync(target)) {
        missing.push({ file: path.relative(mods, file), spec });
      }
    }
  }
  assert.deepEqual(missing, [], "imports that resolve to no file: " + JSON.stringify(missing));
});
