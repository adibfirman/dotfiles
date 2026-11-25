import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const dir = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

function read(rel) {
  return fs.readFileSync(path.join(dir, rel), "utf8");
}

test("R38: prs init falls back to the window props", () => {
  const src = read("prs/main.js");
  assert.match(src, /init\(\s*props0\s*,\s*cx\s*\)/);
  assert.match(src, /props0\s*\?\?\s*given\(\)\s*\?\?\s*\{\}/);
  assert.match(src, /given0\.run/);
  assert.match(src, /given0\.reset\s*===\s*true/);
  assert.match(src, /import\s*\{[^}]*\bprops as given\b[^}]*\}\s*from\s*"herdr"/);
});

test("R39: forge-refs init falls back to the window props", () => {
  const src = read("forge-refs/main.js");
  assert.match(src, /init\(\s*props0\s*,\s*cx\s*\)/);
  assert.match(src, /props0\s*\?\?\s*given\(\)\s*\?\?\s*\{\}/);
  assert.match(src, /given0\.run/);
  assert.match(src, /given0\.worktree/);
  assert.match(src, /given0\.old\s*===\s*true/);
  assert.match(src, /import\s*\{[^}]*\bprops as given\b[^}]*\}\s*from\s*"herdr"/);
});
