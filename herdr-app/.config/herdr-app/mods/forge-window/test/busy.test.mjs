import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const main = readFileSync(new URL("../main.js", import.meta.url), "utf8");
const count = (s, sub) => s.split(sub).length - 1;

test("R159 R166 tabs() reads prs.busy through busyLive", () => {
  assert.ok(main.includes('busyLive(shared("prs.busy")'));
  assert.ok(!main.includes('[shared("prs.busy"), '));
});

test("R165 tabs() still matches the run", () => {
  assert.ok(main.includes("x?.run === p.run"));
});

test("R167 refs.busy keeps 180_000", () => {
  assert.ok(main.includes("180_000"));
  assert.ok(main.includes("refsLive"));
});

test("R163 R164 the right part clears a stale lock on a 4 s timer", () => {
  assert.equal(count(main, "releaseStaleLock(p.run)"), 2);
  assert.ok(main.includes("cx.timer.every(4000"));
});

test("R163 releaseStaleLock clears only its own run", () => {
  assert.ok(main.includes("cur.run === run"));
  assert.ok(main.includes('setShared("prs.busy", null)'));
});
