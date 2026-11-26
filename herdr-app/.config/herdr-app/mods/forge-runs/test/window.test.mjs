import { test } from "node:test";
import assert from "node:assert/strict";
import { tabOf, openState, runWindowLayout, queueOpen, dropOpen, focusTarget, openFocus } from "../window.js";

const f = { dir: "/runs/a", worktree: "/wt", old: false };
// The right block of a layout: column > row > right block.
const rightOf = (l) => l.children[1].children[1].content;
const leftOf = (l) => l.children[1].children[0].content;

test("tabOf: pr and refs stay, anything else is graph", () => {
  assert.equal(tabOf("pr"), "pr");
  assert.equal(tabOf("refs"), "refs");
  assert.equal(tabOf("x"), "graph");
  assert.equal(tabOf(undefined), "graph");
});

test("openState: the same run keeps its round and tab (R16)", () => {
  const s = openState({ run: "/runs/a", tab: "refs", round: 3 }, "/runs/a", undefined);
  assert.deepEqual(s, { tb: "refs", round: 3 });
});

test("openState: another run gives round null and the graph tab (R16)", () => {
  const s = openState({ run: "/runs/b", tab: "refs", round: 3 }, "/runs/a", undefined);
  assert.deepEqual(s, { tb: "graph", round: null });
});

test("openState: a given tab wins over the window tab", () => {
  const s = openState({ run: "/runs/a", tab: "refs", round: 3 }, "/runs/a", "pr");
  assert.deepEqual(s, { tb: "pr", round: 3 });
});

test("runWindowLayout: a live terminal fills the left block (R15)", () => {
  const l = runWindowLayout({ f, tb: "graph", term: "t7", title: "T" });
  assert.deepEqual(leftOf(l), { terminal: "t7" });
});

test("runWindowLayout: no terminal shows the agent part (R15)", () => {
  const l = runWindowLayout({ f, tb: "graph", term: null, title: "T" });
  assert.deepEqual(leftOf(l), { mod: "forge-window", props: { part: "agent", run: "/runs/a" } });
});

test("runWindowLayout: the right block is one forge-window view with the tab (R8, R16)", () => {
  for (const tb of ["graph", "pr", "refs"]) {
    const r = rightOf(runWindowLayout({ f, tb, term: null, title: "T" }));
    assert.equal(r.mod, "forge-window");
    assert.equal(r.props.part, "right");
    assert.equal(r.props.run, "/runs/a");
    assert.equal(r.props.tab, tb);
    assert.equal(r.props.worktree, "/wt");
  }
});

test("runWindowLayout: props.old only for an old run (R19)", () => {
  const cur = rightOf(runWindowLayout({ f, tb: "refs", term: null, title: "T" }));
  assert.equal("old" in cur.props, false);
  const old = rightOf(runWindowLayout({ f: { ...f, old: true }, tb: "refs", term: null, title: "T" }));
  assert.equal(old.props.old, true);
});

test("runWindowLayout: no prs or forge-refs mod and no tabs part, so a tab change keeps the layout shape (R24)", () => {
  const text = JSON.stringify(["graph", "pr", "refs"].map((tb) => runWindowLayout({ f, tb, term: null, title: "T" })));
  assert.equal(text.includes('"prs"'), false);
  assert.equal(text.includes('"forge-refs"'), false);
  assert.equal(text.includes('"tabs"'), false);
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

test("R142 R132 R133 focusTarget: a picker job with a live terminal asks to focus it", () => {
  assert.equal(focusTarget({ focus: "chat", timer: false }, "t7"), "t7");
});

test("R143 R139 focusTarget: a job with no focus asks for none", () => {
  assert.equal(focusTarget({ focus: null, timer: false }, "t7"), null);
  assert.equal(focusTarget({}, "t7"), null);
});

test("R143 R136 R137 focusTarget: no live terminal asks for none", () => {
  assert.equal(focusTarget({ focus: "chat" }, null), null);
  assert.equal(focusTarget({ focus: "chat" }, undefined), null);
  assert.equal(focusTarget({ focus: "chat" }, ""), null);
});

test("R143 R140 focusTarget: a follow timer job asks for none", () => {
  assert.equal(focusTarget({ focus: "chat", timer: true }, "t7"), null);
});

test("R138 focusTarget: it does not look at the shown window", () => {
  assert.equal(focusTarget({ focus: "chat", onlyRun: "/runs/a", tab: "pr" }, "t7"), "t7");
  assert.equal(focusTarget({ focus: "chat", onlyRun: "/runs/b", tab: "refs" }, "t7"), "t7");
  assert.equal(focusTarget({ focus: null, onlyRun: "/runs/a", tab: "pr" }, "t7"), null);
});

test("R139 openFocus: only focus chat counts", () => {
  assert.equal(openFocus({ dir: "/runs/a", at: 1, focus: "chat" }), "chat");
  assert.equal(openFocus({ dir: "/runs/a", at: 1 }), null);
  assert.equal(openFocus({ focus: "x" }), null);
  assert.equal(openFocus(null), null);
  assert.equal(openFocus(undefined), null);
});

test("R135 focusTarget returns the given terminal only", () => {
  assert.equal(focusTarget({ focus: "chat" }, "t7"), "t7");
  assert.equal(focusTarget({ focus: "chat" }, "t1g"), "t1g");
});
