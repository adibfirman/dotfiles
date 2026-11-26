import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const dirname = path.dirname(fileURLToPath(import.meta.url));
const mods = path.resolve(dirname, "../..");

const files = ["frame.js", "frame-math.js", "search.svg"];

for (const file of files) {
  test(`R98 R100 R116: forge-picker/${file} equals omarchy-picker/${file}`, () => {
    const a = fs.readFileSync(path.join(mods, "forge-picker", file));
    const b = fs.readFileSync(path.join(mods, "omarchy-picker", file));
    assert.ok(a.equals(b), "edit omarchy-picker, then copy it");
  });
}

test("R98 mod.json overlay equals omarchy-picker", () => {
  const read = (name) =>
    JSON.parse(fs.readFileSync(path.join(mods, name, "mod.json"), "utf8"));
  assert.deepEqual(read("forge-picker").overlay, read("omarchy-picker").overlay);
});
