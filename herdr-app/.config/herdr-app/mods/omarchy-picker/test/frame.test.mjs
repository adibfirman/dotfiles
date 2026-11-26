import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { moveAt, layoutStrip, followWheel } from "../frame-math.js";

const src = readFileSync(new URL("../frame.js", import.meta.url), "utf8");

test("R108 moveAt wraps", () => {
  assert.equal(moveAt("down", 4, 5), 0);
  assert.equal(moveAt("down", 1, 5), 2);
  assert.equal(moveAt("up", 0, 5), 4);
  assert.equal(moveAt("up", 3, 5), 2);
  assert.equal(moveAt("enter", 2, 5), null);
  assert.equal(moveAt("down", 0, 0), null);
});

test("R115 layoutStrip", () => {
  const long = layoutStrip(Array(12).fill(32), -1, 0, undefined);
  assert.equal(long.fixed, true);
  assert.equal(long.height, 320);
  assert.equal(long.maxScroll, 64);
  assert.equal(long.total, 384);
  assert.equal(long.tops[2], 64);

  assert.equal(layoutStrip(Array(5).fill(32), -1, 0, undefined).fixed, false);

  assert.equal(layoutStrip(Array(12).fill(32), 11, 0, undefined).scroll, 64);
  assert.equal(layoutStrip(Array(12).fill(32), 10, 0, undefined).scroll, 32);
  assert.equal(layoutStrip(Array(12).fill(32), 0, 64, undefined).scroll, 0);
  assert.equal(layoutStrip(Array(12).fill(32), -1, 500, undefined).scroll, 64);
  assert.equal(layoutStrip(Array(12).fill(32), -1, -5, undefined).scroll, 0);
  assert.equal(layoutStrip(Array(12).fill(32), -1, 0, 200).height, 200);
  assert.equal(layoutStrip(Array(12).fill(32), -1, 0, 900).height, 320);
});

test("R115 followWheel", () => {
  const items = Array.from({ length: 12 }, (_, i) => ({ top: i * 32, h: 32 }));
  assert.equal(followWheel(0, 64, 320, items), 2);
  assert.equal(followWheel(11, 0, 320, items), 9);
  assert.equal(followWheel(5, 0, 320, items), 5);
});

test("R116 shell source", () => {
  for (const part of ['id("picker")', ".p(18)", ".gap(10)", "t.popover", 'id("pk-list")', "LIST_MAX", "picker-esc"]) {
    assert.ok(src.includes(part), part);
  }
});

test("R99 titleRow source", () => {
  assert.match(src, /text_size\(15\)/);
  assert.ok(src.includes("font_semibold"));
  assert.ok(src.includes('"Esc"'));
});
