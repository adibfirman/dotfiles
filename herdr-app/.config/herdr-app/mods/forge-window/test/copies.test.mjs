import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const dirname = path.dirname(fileURLToPath(import.meta.url));
const mods = path.resolve(dirname, "../..");

const pairs = [
  ["prs/main.js", "forge-window/prs/main.js"],
  ["prs/model.js", "forge-window/prs/model.js"],
  ["prs/github.js", "forge-window/prs/github.js"],
  ["forge-refs/main.js", "forge-window/forge-refs/main.js"],
  ["forge-refs/model.js", "forge-window/forge-refs/model.js"],
];

for (const [source, copy] of pairs) {
  test(`D28: ${copy} equals ${source}`, () => {
    const a = fs.readFileSync(path.join(mods, copy));
    const b = fs.readFileSync(path.join(mods, source));
    assert.ok(
      a.equals(b),
      `${copy} differs from ${source}: edit the source, then copy it (D33)`,
    );
  });
}
