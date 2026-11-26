import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const main = readFileSync(new URL("../main.js", import.meta.url), "utf8");
const calls = main.split("\n").filter((l) => l.includes("openRunWindow(") && !l.includes("function openRunWindow"));

test("R132 R138 main.js calls pane.focus with the focus target after setShared forge.window", () => {
  assert.ok(main.includes("focusTarget(job, term)"));
  const call = 'run("pane.focus", { terminal: ft })';
  assert.ok(main.includes(call));
  assert.ok(main.indexOf(call) > main.indexOf('setShared("forge.window"'));
});

test("R139 R140 only the forge.open handlers pass a focus", () => {
  const withFocus = calls.filter((l) => l.includes("focus:"));
  assert.equal(withFocus.length, 2);
  for (const l of withFocus) assert.ok(l.includes("openFocus(o)"));
  const timer = calls.filter((l) => l.includes("timer: true"));
  assert.equal(timer.length, 1);
  assert.ok(!timer[0].includes("focus"));
  const plain = calls.filter((l) => l.includes("openRunWindow(f)"));
  assert.equal(plain.length, 2);
  for (const l of plain) assert.ok(!l.includes("focus"));
});

test('R141 the picker open keeps the o.tab ?? "graph" default', () => {
  const withFocus = calls.filter((l) => l.includes("focus:"));
  assert.ok(withFocus.length > 0);
  for (const l of withFocus) assert.ok(l.includes('o.tab ?? "graph"'));
});
