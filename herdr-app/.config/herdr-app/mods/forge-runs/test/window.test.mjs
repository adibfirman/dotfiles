import { test } from "node:test";
import assert from "node:assert/strict";
import { tabOf, needsReopen, openState, runWindowLayout, queueOpen, dropOpen } from "../window.js";

const f = { dir: "/runs/a", worktree: "/wt", old: false };
// The right block of a layout: column > row > column > second block.
const rightOf = (l) => l.children[1].children[1].children[1].content;
const leftOf = (l) => l.children[1].children[0].content;

test("tabOf: pr and refs stay, anything else is graph", () => {
  assert.equal(tabOf("pr"), "pr");
  assert.equal(tabOf("refs"), "refs");
  assert.equal(tabOf("x"), "graph");
  assert.equal(tabOf(undefined), "graph");
});

test("openState: the same run keeps its round and tab (R16)", () => {
  const s = openState({ run: "/runs/a", tab: "refs", round: 3 }, "/runs/a", undefined);
  assert.deepEqual(s, { tb: "refs", round: 3, prReset: false });
});

test("openState: another run gives round null and the graph tab (R16)", () => {
  const s = openState({ run: "/runs/b", tab: "refs", round: 3 }, "/runs/a", undefined);
  assert.deepEqual(s, { tb: "graph", round: null, prReset: false });
});

test("openState: prReset only for the same run, tab pr, and flag set", () => {
  const win = { run: "/runs/a", tab: "pr", round: 2, prReset: true };
  assert.equal(openState(win, "/runs/a", undefined).prReset, true);
  assert.equal(openState(win, "/runs/a", "pr").prReset, true);
  assert.equal(openState(win, "/runs/b", "pr").prReset, false);
  assert.equal(openState(win, "/runs/a", "refs").prReset, false);
  assert.equal(openState({ ...win, prReset: false }, "/runs/a", "pr").prReset, false);
  assert.equal(openState(null, "/runs/a", "pr").prReset, false);
});

test("needsReopen: tab change and prReset reopen, a round-only change does not", () => {
  assert.equal(needsReopen({ run: "/runs/a", tab: "pr", shownTab: "graph" }), true);
  assert.equal(needsReopen({ run: "/runs/a", tab: "pr", shownTab: "pr", prReset: true }), true);
  assert.equal(needsReopen({ run: "/runs/a", tab: "graph", shownTab: "graph", round: 4 }), false);
  assert.equal(needsReopen({ tab: "pr", shownTab: "graph" }), false);
  assert.equal(needsReopen(null), false);
});

test("runWindowLayout: a live terminal fills the left block (R15)", () => {
  const l = runWindowLayout({ f, tb: "graph", term: "t7", prReset: false, title: "T" });
  assert.deepEqual(leftOf(l), { terminal: "t7" });
});

test("runWindowLayout: no terminal shows the agent part", () => {
  const l = runWindowLayout({ f, tb: "graph", term: null, prReset: false, title: "T" });
  assert.deepEqual(leftOf(l), { mod: "forge-window", props: { part: "agent", run: "/runs/a" } });
});

test("runWindowLayout: the pr layout has reset only when prReset", () => {
  const on = rightOf(runWindowLayout({ f, tb: "pr", term: null, prReset: true, title: "T" }));
  const off = rightOf(runWindowLayout({ f, tb: "pr", term: null, prReset: false, title: "T" }));
  assert.deepEqual(on, { mod: "prs", props: { run: "/runs/a", reset: true } });
  assert.deepEqual(off, { mod: "prs", props: { run: "/runs/a" } });
});

test("runWindowLayout: a tab-click open gives the pr layout props.reset true (R1, R2, R4)", () => {
  const win = { run: "/runs/a", tab: "pr", round: 2, prReset: true };
  const { tb, prReset } = openState(win, "/runs/a", "pr");
  const r = rightOf(runWindowLayout({ f, tb, term: null, prReset, title: "T" }));
  assert.equal(r.props.reset, true);
  const timer = openState({ run: "/runs/a", tab: "pr", round: 2 }, "/runs/a", undefined);
  const t = rightOf(runWindowLayout({ f, tb: timer.tb, term: null, prReset: timer.prReset, title: "T" }));
  assert.equal("reset" in t.props, false);
});

test("runWindowLayout: the refs layout keeps its props and has no reset (R19)", () => {
  const r = rightOf(runWindowLayout({ f, tb: "refs", term: null, prReset: true, title: "T" }));
  assert.deepEqual(r, { mod: "forge-refs", props: { run: "/runs/a", worktree: "/wt" } });
  const old = rightOf(runWindowLayout({ f: { ...f, old: true }, tb: "refs", term: null, prReset: false, title: "T" }));
  assert.deepEqual(old.props, { run: "/runs/a", worktree: "/wt", old: true });
});

test("queueOpen: a timer job keeps a waiting job, a user job replaces it (R20)", () => {
  const waiting = { id: "w" };
  assert.equal(queueOpen(waiting, { id: "t", timer: true }), waiting);
  const user = { id: "u" };
  assert.equal(queueOpen(waiting, user), user);
  const timer = { id: "t", timer: true };
  assert.equal(queueOpen(null, timer), timer);
});

test("dropOpen: an old mark drops the job, the current mark keeps it (R17, R18, R23)", () => {
  assert.equal(dropOpen({ mark: 1 }, 2, null), true);
  assert.equal(dropOpen({}, 2, null), true);
  assert.equal(dropOpen({ mark: 2 }, 2, null), false);
  assert.equal(dropOpen({}, undefined, null), false);
});

test("dropOpen: a timer job for another run drops, for the shown run it stays (R21)", () => {
  assert.equal(dropOpen({ mark: 0, onlyRun: "/runs/a" }, 0, { run: "/runs/b" }), true);
  assert.equal(dropOpen({ mark: 0, onlyRun: "/runs/a" }, 0, null), true);
  assert.equal(dropOpen({ mark: 0, onlyRun: "/runs/a" }, 0, { run: "/runs/a" }), false);
});
