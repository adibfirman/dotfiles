import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const dirname = path.dirname(fileURLToPath(import.meta.url));
const modRoot = path.resolve(dirname, "..");
const importRe = /(?:from\s+|import\s*\(?\s*)["']([^"']+)["']/g;
const pureFiles = [
  "settings.js",
  "groups.js",
  "board.js",
  "cardview.js",
  "fetch.js",
  "github.js",
  "checks.js",
  "review.js",
  "timers.js",
  "alerts.js",
  "review-clean.js",
];

function read(name) {
  return fs.readFileSync(path.join(modRoot, name), "utf8");
}

function filesOf(dir, extensions) {
  const files = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === "test" || entry.name === "node_modules") continue;
      files.push(...filesOf(full, extensions));
    } else if (entry.isFile() && extensions.some((ext) => entry.name.endsWith(ext))) {
      files.push(full);
    }
  }
  return files;
}

function specsOf(text) {
  return [...text.matchAll(importRe)].map((match) => match[1]);
}

test("R1: main.js and mod.json exist in the mod folder", () => {
  assert.ok(fs.statSync(path.join(modRoot, "main.js")).isFile());
  assert.ok(fs.statSync(path.join(modRoot, "mod.json")).isFile());
});

test("R2: mod.json has place none and title Reviews", () => {
  const manifest = JSON.parse(read("mod.json"));
  assert.equal(manifest.place, "none");
  assert.equal(manifest.title, "Reviews");
});

for (const name of pureFiles) {
  test(`F14: ${name} imports nothing from herdr, gpui-kit or gpui-base`, () => {
    const bad = specsOf(read(name)).filter((spec) => /^(herdr|gpui-kit|gpui-base)(\/|$)/.test(spec));
    assert.deepEqual(bad, []);
  });
}

test("no file imports from another mod folder", () => {
  const bad = [];
  for (const file of filesOf(modRoot, [".js"])) {
    for (const spec of specsOf(fs.readFileSync(file, "utf8"))) {
      if (!spec.startsWith(".")) continue;
      const rel = path.relative(modRoot, path.resolve(path.dirname(file), spec));
      if (rel.startsWith("..") || path.isAbsolute(rel)) {
        bad.push({ file: path.relative(modRoot, file), spec });
      }
    }
  }
  assert.deepEqual(bad, [], "imports outside the mod folder: " + JSON.stringify(bad));
});

test("R56: no file of the mod folder names a mandor path", () => {
  const bad = [];
  for (const file of filesOf(modRoot, [".js", ".json", ".md", ".mjs"])) {
    const text = fs.readFileSync(file, "utf8");
    for (const needle of [".local/state/mandor", ".config/mandor"]) {
      if (text.includes(needle)) bad.push({ file: path.relative(modRoot, file), needle });
    }
  }
  assert.deepEqual(bad, []);
});

test("R98: review-run.js, fetch-run.js and review-clean.js guard every rm", () => {
  for (const name of ["review-run.js", "fetch-run.js", "review-clean.js"]) {
    const text = read(name);
    const usesGuard = /safeRemoveArgs\(|insideRoot\(|sessionRemoveArgs\(/.test(text);
    if (text.includes('"rm"')) {
      assert.ok(usesGuard, `${name} uses "rm" without safeRemoveArgs or insideRoot`);
    }
  }
  assert.match(read("review-run.js"), /safeRemoveArgs\(/);
  assert.match(read("fetch-run.js"), /insideRoot\(/);
});
