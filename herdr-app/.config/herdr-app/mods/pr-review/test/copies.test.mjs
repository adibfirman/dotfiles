import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const dirname = path.dirname(fileURLToPath(import.meta.url));
const mods = path.resolve(dirname, "../..");

const pairs = [
  ["prs/main.js", "pr-review/prs/main.js"],
  ["prs/model.js", "pr-review/prs/model.js"],
  ["prs/github.js", "pr-review/prs/github.js"],
];

for (const [source, copy] of pairs) {
  test(`${copy} equals ${source}`, () => {
    const a = fs.readFileSync(path.join(mods, copy));
    const b = fs.readFileSync(path.join(mods, source));
    assert.ok(a.equals(b), `${copy} differs from ${source}: edit mods/prs first, then copy`);
  });
}
