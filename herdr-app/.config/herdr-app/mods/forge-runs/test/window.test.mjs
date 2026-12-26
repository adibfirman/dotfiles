import { test } from "node:test";
import assert from "node:assert/strict";
import { tabOf, openState, runWindowLayout, rightShown, rightDiffers, chatViewOf, chatViewDiffers, queueOpen, dropOpen, OPEN_LIMIT_MS, claimOpen, isCurrentOpen, releaseOpen } from "../window.js";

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

test("runWindowLayout: a live terminal puts chat-head and embedded chat in the left column by default", () => {
  for (const chatView of [undefined, "chat"]) {
    const l = runWindowLayout({ f, tb: "graph", term: "t7", title: "T", ...(chatView ? { chatView } : {}) });
    const left = l.children[1].children[0];
    assert.equal(left.type, "column");
    assert.deepEqual(left.children[0].content, {
      mod: "forge-window",
      props: { part: "chat-head", run: f.dir, terminal: "t7", mode: "chat" },
    });
    assert.deepEqual(left.children[1].content, {
      mod: "chat",
      props: { embedded: true, terminal: "t7", run: f.dir },
    });
  }
});

test("runWindowLayout: chatView tui puts chat-head in tui mode and the live terminal in the left column", () => {
  const l = runWindowLayout({ f, tb: "graph", term: "t7", title: "T", chatView: "tui" });
  const left = l.children[1].children[0];
  assert.equal(left.type, "column");
  assert.equal(left.children[0].content.props.mode, "tui");
  assert.deepEqual(left.children[1].content, { terminal: "t7" });
});

test("runWindowLayout: no terminal shows the agent part (R15)", () => {
  const l = runWindowLayout({ f, tb: "graph", term: null, title: "T" });
  assert.deepEqual(leftOf(l), { mod: "forge-window", props: { part: "agent", run: "/runs/a" } });
});

test("runWindowLayout: the agent part of an old run knows that the run is old", () => {
  // The agent part of an old run shows no parameter box, and its button passes no parameter.
  const l = runWindowLayout({ f: { ...f, old: true }, tb: "graph", term: null, title: "T" });
  assert.deepEqual(leftOf(l), { mod: "forge-window", props: { part: "agent", run: "/runs/a", old: true } });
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

test("runWindowLayout: right false hides the right block, and the chat block stays", () => {
  const l = runWindowLayout({ f, tb: "graph", term: "t7", title: "T", right: false });
  assert.equal(l.children[1].children[1].hidden, true);
  const left = l.children[1].children[0];
  assert.equal(left.type, "column");
  assert.deepEqual(left.children[0].content, {
    mod: "forge-window",
    props: { part: "chat-head", run: f.dir, terminal: "t7", mode: "chat" },
  });
  assert.deepEqual(left.children[1].content, {
    mod: "chat",
    props: { embedded: true, terminal: "t7", run: f.dir },
  });
  assert.equal("hidden" in left, false);
});

test("runWindowLayout: the right block is shown by default", () => {
  const l = runWindowLayout({ f, tb: "graph", term: null, title: "T" });
  assert.equal("hidden" in l.children[1].children[1], false);
});

test("rightShown: only false hides the right side", () => {
  assert.equal(rightShown(false), false);
  for (const v of [true, undefined, null]) assert.equal(rightShown(v), true);
});

test("rightDiffers: a window opened with the other choice opens again; no window never does", () => {
  assert.equal(rightDiffers({ run: "/runs/a", right: true }, false), true);
  assert.equal(rightDiffers({ run: "/runs/a", right: false }, undefined), true);
  assert.equal(rightDiffers({ run: "/runs/a" }, false), true);
  assert.equal(rightDiffers({ run: "/runs/a", right: false }, false), false);
  assert.equal(rightDiffers({ run: "/runs/a" }, null), false);
  assert.equal(rightDiffers(null, false), false);
});

test("chatViewOf: only tui stays tui, anything else is chat", () => {
  assert.equal(chatViewOf("tui"), "tui");
  for (const v of ["chat", undefined, null, "other"]) assert.equal(chatViewOf(v), "chat");
});

test("chatViewDiffers: only true when window has run and terminal and chatView differs", () => {
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "t7", chatView: "chat" }, "tui"), true);
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "t7" }, "tui"), true);
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "t7", chatView: "tui" }, "chat"), true);
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "t7", chatView: "tui" }, undefined), true);
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "t7", chatView: "tui" }, "tui"), false);
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "t7" }, "chat"), false);
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "t7" }, undefined), false);
  assert.equal(chatViewDiffers({ run: "/runs/a" }, "tui"), false);
  assert.equal(chatViewDiffers({ run: "/runs/a", terminal: "" }, "tui"), false);
  assert.equal(chatViewDiffers({ terminal: "t7" }, "tui"), false);
  assert.equal(chatViewDiffers(null, "tui"), false);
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

test("R156 R158 claimOpen: a fresh slot is claimed", () => {
  const r = claimOpen({ busy: false, gen: 0, at: null }, 1000);
  assert.equal(r.go, true);
  assert.equal(r.slot.gen, 1);
  assert.equal(r.slot.busy, true);
});

test("R156 claimOpen: a busy slot under 10 s is not claimed", () => {
  const slot = { busy: true, gen: 1, at: 1000 };
  const r = claimOpen(slot, 1000 + OPEN_LIMIT_MS);
  assert.equal(r.go, false);
  assert.equal(r.slot, slot);
});

test("R156 R158 claimOpen: a busy slot over 10 s is taken over", () => {
  const r = claimOpen({ busy: true, gen: 1, at: 1000 }, 1000 + OPEN_LIMIT_MS + 1);
  assert.equal(r.go, true);
  assert.equal(r.slot.gen, 2);
});

test("R157 R158 releaseOpen: the late finish of a stuck open frees nothing", () => {
  const { slot } = claimOpen({ busy: true, gen: 1, at: 1000 }, 1000 + OPEN_LIMIT_MS + 1);
  assert.equal(releaseOpen(slot, 1), slot);
  assert.equal(releaseOpen(slot, 1).busy, true);
  assert.equal(isCurrentOpen(slot, 1), false);
  assert.equal(isCurrentOpen(slot, 2), true);
  assert.equal(releaseOpen(slot, 2).busy, false);
});

test("R155 releaseOpen: a normal finish frees the slot", () => {
  const { slot } = claimOpen({ busy: false, gen: 0, at: null }, 1000);
  const freed = releaseOpen(slot, 1);
  assert.equal(freed.busy, false);
  assert.equal(claimOpen(freed, 1001).go, true);
});

