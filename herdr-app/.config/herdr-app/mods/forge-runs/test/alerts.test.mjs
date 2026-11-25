import { test } from "node:test";
import assert from "node:assert/strict";
import {
  nodeEnds, nodeToast, chatEvent, chatToast, toastArgs, soundsEnabled,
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

test("nodeToast: one done node gives a success toast with the done sound and the node name", () => {
  const t = nodeToast([{ id: "a", status: "done" }], titleOf);
  assert.equal(t.level, "success");
  assert.equal(t.sound, "done");
  assert.ok(t.text.includes("Alpha"));
});

test("nodeToast: one failed node gives an error toast with the blocked sound", () => {
  const t = nodeToast([{ id: "b", status: "failed" }], titleOf);
  assert.equal(t.level, "error");
  assert.equal(t.sound, "blocked");
  assert.ok(t.text.includes("Beta"));
});

test("nodeToast: a mix gives an error toast with the blocked sound and every name", () => {
  const t = nodeToast(
    [{ id: "a", status: "done" }, { id: "b", status: "failed" }, { id: "c", status: "done" }],
    titleOf,
  );
  assert.equal(t.level, "error");
  assert.equal(t.sound, "blocked");
  for (const name of ["Alpha", "Beta", "Gamma"]) assert.ok(t.text.includes(name), name);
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

test("chatToast: done gives the done sound", () => {
  const t = chatToast("done");
  assert.equal(t.sound, "done");
  assert.equal(t.level, "success");
});

test("chatToast: blocked gives an error toast with the blocked sound", () => {
  const t = chatToast("blocked");
  assert.equal(t.level, "error");
  assert.equal(t.sound, "blocked");
});

test("toastArgs: the action selects the space and the title starts with the run title", () => {
  const args = toastArgs({ title: "My run", ticket: "T-1" }, "done: Alpha", "success", "space-7");
  assert.equal(args.action.name, "space.select");
  assert.equal(args.action.args.id, "space-7");
  assert.ok(args.title.startsWith("My run"));
});

test("soundsEnabled: only sounds.enabled false turns sounds off", () => {
  assert.equal(soundsEnabled('{"sounds":{"enabled":false}}'), false);
  assert.equal(soundsEnabled('{"sounds":{"enabled":true}}'), true);
  assert.equal(soundsEnabled("{}"), true);
  assert.equal(soundsEnabled(""), true);
  assert.equal(soundsEnabled("not json"), true);
});
