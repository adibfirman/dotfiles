import { test } from "node:test";
import assert from "node:assert/strict";
import { runState, chatWorking, rowMark } from "../mark.js";

const t = { blocked: "b", dim: "d", done: "o", working: "w" };
const spinner = { mark: "spinner", color: "w", spin: true };

test("R174 R175 R176 rowMark: a working chat shows spinner in t.working", () => {
  assert.deepEqual(rowMark({}, true, t), spinner);
  assert.deepEqual(rowMark({ status: "done" }, true, t), spinner);
  assert.deepEqual(rowMark({ status: "stopped" }, true, t), spinner);
});

test("R179 rowMark: an idle chat keeps the run state mark", () => {
  assert.deepEqual(rowMark({}, false, t), { mark: "circle-dot", color: "w", spin: false });
});

test("R180 rowMark: a done chat keeps the run state mark", () => {
  assert.equal(chatWorking("done"), false);
  assert.equal(chatWorking("blocked"), false);
  assert.deepEqual(rowMark({ status: "done" }, chatWorking("done"), t), { mark: "check", color: "o", spin: false });
});

test("R181 rowMark: no live chat keeps the run state mark", () => {
  for (const f of [{ old: true }, { status: "done" }, { status: "stopped" }, {}]) {
    assert.deepEqual(rowMark(f, false, t), { ...runState(f, t), spin: false });
  }
});

test("R182 rowMark: a working chat shows the spinner on a needsUser run, and circle-alert comes back after", () => {
  const f = { needsUser: true, status: "stopped" };
  assert.deepEqual(rowMark(f, true, t), spinner);
  assert.deepEqual(rowMark(f, false, t), { mark: "circle-alert", color: "b", spin: false });
});

test("R184 rowMark: it reads only its own arguments", () => {
  const f = {};
  const a = rowMark(f, true, t);
  const b = rowMark(f, false, t);
  assert.notDeepEqual(a, b);
  assert.deepEqual(rowMark(f, true, t), a);
  assert.deepEqual(f, {});
});

test("chatWorking: only the word working is true", () => {
  assert.equal(chatWorking("working"), true);
  assert.equal(chatWorking({ state: "working" }), true);
  for (const s of ["idle", "done", "blocked", "x", { state: "idle" }, {}, null, undefined]) {
    assert.equal(chatWorking(s), false);
  }
});
