import { test } from "node:test";
import assert from "node:assert/strict";
import {
  nodeEnds, nodeToast, chatEvent, chatToast, runToast, toastArgs, soundsEnabled,
  alertBody, runTitle,
} from "../alerts.js";

const titleOf = (id) => ({ a: "Alpha", b: "Beta", c: "Gamma" })[id];

test("nodeEnds: a node going from running to done gives one end", () => {
  assert.deepEqual(nodeEnds({ a: "running" }, { a: "done" }), [{ id: "a", status: "done" }]);
});

test("nodeEnds: a node going from running to failed gives status failed", () => {
  const ends = nodeEnds({ a: "running" }, { a: "failed" });
  assert.equal(ends.length, 1);
  assert.equal(ends[0].status, "failed");
});

test("nodeEnds: 3 nodes ending in one call give 3 ends", () => {
  const prev = { a: "running", b: "running", c: "running" };
  const now = { a: "done", b: "failed", c: "done" };
  assert.deepEqual(nodeEnds(prev, now), [
    { id: "a", status: "done" },
    { id: "b", status: "failed" },
    { id: "c", status: "done" },
  ]);
});

test("nodeEnds: a null prev gives no end", () => {
  assert.deepEqual(nodeEnds(null, { a: "done" }), []);
});

test("nodeEnds: a node absent from prev gives no end", () => {
  assert.deepEqual(nodeEnds({ a: "running" }, { a: "running", b: "done" }), []);
});

test("nodeEnds: the same snapshot twice gives no end the second time", () => {
  const prev = { a: "running" };
  const now = { a: "done" };
  assert.equal(nodeEnds(prev, now).length, 1);
  assert.deepEqual(nodeEnds(now, now), []);
});

test("R189 R197 nodeToast: done gives title Forge done, success, done sound, extra holds the done names", () => {
  const t = nodeToast([{ id: "a", status: "done" }, { id: "c", status: "done" }], titleOf);
  assert.equal(t.title, "Forge done");
  assert.equal(t.level, "success");
  assert.equal(t.sound, "done");
  assert.equal(t.extra, "Alpha, Gamma");
});

test("R190 R198 nodeToast: failed only gives title Forge failed and the failed names as extra", () => {
  const t = nodeToast([{ id: "b", status: "failed" }], titleOf);
  assert.equal(t.title, "Forge failed");
  assert.equal(t.level, "error");
  assert.equal(t.sound, "blocked");
  assert.equal(t.extra, "Beta");
});

test('R199 nodeToast: a mix gives Forge failed and extra "Beta; done: Alpha, Gamma"', () => {
  const t = nodeToast(
    [{ id: "a", status: "done" }, { id: "b", status: "failed" }, { id: "c", status: "done" }],
    titleOf,
  );
  assert.equal(t.title, "Forge failed");
  assert.equal(t.level, "error");
  assert.equal(t.sound, "blocked");
  assert.equal(t.extra, "Beta; done: Alpha, Gamma");
});

test("R201 nodeToast: a node with no title uses its id", () => {
  const t = nodeToast([{ id: "zz", status: "done" }], titleOf);
  assert.equal(t.extra, "zz");
});

test("chatEvent: working to done gives done", () => {
  assert.equal(chatEvent("working", "done"), "done");
});

test("chatEvent: working to blocked gives blocked", () => {
  assert.equal(chatEvent("working", "blocked"), "blocked");
});

test("chatEvent: working to idle gives null", () => {
  assert.equal(chatEvent("working", "idle"), null);
});

test("chatEvent: done to done gives null", () => {
  assert.equal(chatEvent("done", "done"), null);
});

test("chatEvent: a null prev gives null", () => {
  assert.equal(chatEvent(null, "done"), null);
});

test("R187 R188 chatToast: exact titles with the old level and sound", () => {
  const d = chatToast("done");
  assert.equal(d.title, "Forge chat finished");
  assert.equal(d.extra, "");
  assert.equal(d.sound, "done");
  assert.equal(d.level, "success");
  const b = chatToast("blocked");
  assert.equal(b.title, "Forge chat needs you");
  assert.equal(b.level, "error");
  assert.equal(b.sound, "blocked");
  assert.equal(chatToast("idle"), null);
});

test("R191 R192 R193 R194 R200 runToast: exact title, level, sound, and extra for each kind", () => {
  assert.deepEqual(runToast("needs"), { title: "Forge needs you", extra: "", level: "error", sound: "blocked" });
  assert.deepEqual(runToast("done"), { title: "Forge run done", extra: "", level: "success", sound: "done" });
  assert.deepEqual(runToast("stopped"), { title: "Forge run stopped", extra: "", level: "error", sound: "blocked" });
  assert.deepEqual(runToast("notice", "disk full"), {
    title: "Forge notice", extra: "disk full", level: "warning", sound: null,
  });
  assert.equal(runToast("other"), null);
});

test("R214 R195 no title holds the run title", () => {
  const f = { title: "My run", repos: [{ name: "dotfiles" }] };
  const evs = [
    nodeToast([{ id: "a", status: "done" }], titleOf),
    nodeToast([{ id: "b", status: "failed" }], titleOf),
    chatToast("done"),
    chatToast("blocked"),
    runToast("needs"),
    runToast("done"),
    runToast("stopped"),
    runToast("notice", "x"),
  ];
  for (const ev of evs) {
    const args = toastArgs(f, ev, ev.level, "s1");
    assert.ok(!args.title.includes("My run"), args.title);
    assert.ok(args.body.includes("My run"), args.body);
  }
});

test("R202 R203 R204 R215 alertBody: repo names, in order, none without a name", () => {
  assert.equal(alertBody({ title: "My run", repos: [{ name: "dotfiles" }] }), "dotfiles / My run");
  assert.equal(alertBody({ title: "My run", repos: [{ name: "a" }, { name: "b" }] }), "a, b / My run");
  assert.equal(alertBody({ title: "My run" }), "My run");
  assert.equal(alertBody({ title: "My run", repos: [] }), "My run");
  assert.equal(alertBody({ title: "My run", repos: [{ name: "" }] }), "My run");
});

test("R205 R216 runTitle: title wins, else ticket, else id", () => {
  assert.equal(runTitle({ title: "T", ticket: "K", id: "I" }), "T");
  assert.equal(runTitle({ ticket: "K", id: "I" }), "K");
  assert.equal(runTitle({ id: "I" }), "I");
});

test("R196 R197 R200 body forms: extra follows the run title after a colon", () => {
  const f = { title: "My run", repos: [{ name: "dotfiles" }] };
  assert.equal(alertBody(f, "Alpha"), "dotfiles / My run: Alpha");
});

test("R209 R210 R211 toastArgs: the action selects the space, and the body is the alertBody", () => {
  const f = { title: "My run", ticket: "T-1", repos: [{ name: "dotfiles" }] };
  const ev = { title: "Forge done", extra: "Alpha" };
  const args = toastArgs(f, ev, "success", "space-7");
  assert.equal(args.action.name, "space.select");
  assert.equal(args.action.args.id, "space-7");
  assert.equal(args.title, "Forge done");
  assert.equal(args.level, "success");
  assert.equal(args.body, alertBody(f, "Alpha"));
  assert.equal("action" in toastArgs(f, ev, "success", ""), false);
});

test("soundsEnabled: only sounds.enabled false turns sounds off", () => {
  assert.equal(soundsEnabled('{"sounds":{"enabled":false}}'), false);
  assert.equal(soundsEnabled('{"sounds":{"enabled":true}}'), true);
  assert.equal(soundsEnabled("{}"), true);
  assert.equal(soundsEnabled(""), true);
  assert.equal(soundsEnabled("not json"), true);
});
