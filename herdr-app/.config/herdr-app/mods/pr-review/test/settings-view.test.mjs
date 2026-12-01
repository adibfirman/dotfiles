import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { DOCUMENTED_COLORS, ERROR_COLOR, dialogView, flipValue, toggleEdit } from "../settings.js";

const table = (def) => JSON.parse(readFileSync(new URL(`./tables/${def}.json`, import.meta.url), "utf8"));
const viewSource = readFileSync(new URL("../settings-view.js", import.meta.url), "utf8");
const kitLines = readFileSync(new URL("../gpui-kit.d.ts", import.meta.url), "utf8").split("\n");

const COLOR_NAMES = {
  CPopover: "popover",
  CForeground: "foreground",
  CDim: "dim",
  CHover: "hover",
  CInput: "input",
  CBackground: "background",
  CBorder: "border",
  CMuted: "muted",
  CRaised: "raised",
  CAccent: "accent",
  CAccentForeground: "accent_foreground",
  CBlocked: "blocked",
  CError: "error",
};
const name = (c) => COLOR_NAMES[c];

test("documented: a row is true when the color is in DOCUMENTED_COLORS", () => {
  for (const row of table("documented").rows) {
    assert.ok(name(row.in[0]), `unknown color ${row.in[0]}`);
    assert.equal(DOCUMENTED_COLORS.includes(name(row.in[0])), row.out, row.in[0]);
  }
});

test("documented: each DOCUMENTED_COLORS entry is a theme() color in gpui-kit.d.ts", () => {
  const start = kitLines.findIndex((l) => l.includes("Every theme color by name"));
  assert.ok(start >= 0, "theme() comment not found");
  const text = kitLines.slice(start, start + 8).join(" ");
  for (const color of DOCUMENTED_COLORS) {
    assert.match(text, new RegExp(`\\b${color}\\b`), color);
  }
});

test("can_render: a row is true when the color is in DOCUMENTED_COLORS (R7)", () => {
  for (const row of table("can_render").rows) {
    assert.equal(DOCUMENTED_COLORS.includes(name(row.in[0])), row.out, row.in[0]);
  }
});

test("error_color: ERROR_COLOR is the color of the table (R7)", () => {
  for (const row of table("error_color").rows) {
    assert.equal(name(row.out), ERROR_COLOR);
  }
});

test("flip: flipValue gives the table output (R4)", () => {
  for (const row of table("flip").rows) {
    assert.equal(flipValue(row.in[0]), row.out);
  }
});

test("dialog_view: dialogView gives hint and error of the table (R5, R6)", () => {
  for (const row of table("dialog_view").rows) {
    assert.deepEqual(dialogView(...row.in), { hint: row.out.hint, error: row.out.error });
  }
});

test("R7: settings-view.js reads only documented colors and never t.error", () => {
  const names = [...viewSource.matchAll(/\bt\.([a-z_0-9]+)/g)].map((m) => m[1]);
  assert.ok(names.length > 0);
  for (const n of names) {
    assert.ok(DOCUMENTED_COLORS.includes(n), `t.${n} is not documented`);
  }
  assert.ok(!names.includes("error"));
  assert.ok(DOCUMENTED_COLORS.includes(ERROR_COLOR));
});

test("R4: toggleEdit flips one key and keeps the others", () => {
  assert.deepEqual(toggleEdit("auto_fetch")({ auto_fetch: false, x: 1 }), { auto_fetch: true, x: 1 });
  assert.match(viewSource, /flip\(key, cx\) \{\s*this\.save\(toggleEdit\(key\), cx\);/);
});

test("R1-R3: toggle, stepper, and channels handlers go through save(", () => {
  assert.match(viewSource, /flip\(key, cx\) \{\s*this\.save\(/);
  assert.match(viewSource, /move\(key, dir, cx\) \{\s*this\.save\(/);
  assert.match(viewSource, /if \(ok\) this\.save\(/);
  assert.match(viewSource, /\(_e, cx\) => this\.flip\(key, cx\)/);
  assert.match(viewSource, /this\.move\(key, -1, cx\)/);
  assert.match(viewSource, /this\.move\(key, 1, cx\)/);
  assert.ok(!viewSource.includes("t.error"));
});
