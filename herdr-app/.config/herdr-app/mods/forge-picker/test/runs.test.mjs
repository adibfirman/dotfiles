import { test } from "node:test";
import assert from "node:assert/strict";
import { statusWord, runTitle, parseRuns, filterRuns, isUnread, EMPTY_TEXT } from "../runs.js";

test("R103 title, else ticket", () => {
  assert.equal(runTitle({ title: "T", ticket: "K" }), "T");
  assert.equal(runTitle({ ticket: "K" }), "K");
  assert.equal(runTitle({ id: "r1" }), "r1");
  assert.equal(runTitle({}), "");
});

test("R104 status words", () => {
  assert.equal(statusWord({ old: true, status: "done" }), "Old");
  assert.equal(statusWord({ status: "done" }), "Done");
  assert.equal(statusWord({ status: "stopped" }), "Stopped");
  assert.equal(statusWord({ step: "explore" }), "Explore");
  assert.equal(statusWord({ step: "prove" }), "Prove");
  assert.equal(statusWord({ step: "plan" }), "Plan");
  assert.equal(statusWord({ step: "execute" }), "Execute");
  assert.equal(statusWord({}), "Running");
});

const runs = [
  { id: "a", title: "Fix Login Bug", ticket: "INTR-1" },
  { id: "b", title: "Add sidebar", ticket: "INTR-2" },
  { id: "c", ticket: "INTR-3" },
];

test("R105 filter is case insensitive and matches the middle of a title", () => {
  assert.deepEqual(filterRuns(runs, "login").map((f) => f.id), ["a"]);
  assert.deepEqual(filterRuns(runs, "LOGIN").map((f) => f.id), ["a"]);
  assert.deepEqual(filterRuns(runs, "BAR").map((f) => f.id), ["b"]);
});

test("R106 empty text returns all runs in the same order", () => {
  assert.deepEqual(filterRuns(runs, "").map((f) => f.id), ["a", "b", "c"]);
});

test("R102 parseRuns keeps order and drops a non-array", () => {
  assert.deepEqual(parseRuns(JSON.stringify(runs)).map((f) => f.id), ["a", "b", "c"]);
  assert.deepEqual(parseRuns('{"a":1}'), []);
  assert.deepEqual(parseRuns("null"), []);
});

test("R114 no match gives []", () => {
  assert.deepEqual(filterRuns(runs, "zzz"), []);
  assert.equal(EMPTY_TEXT, "No forge runs");
});

test("a run with a ticket but a different title matches only by title", () => {
  assert.deepEqual(filterRuns(runs, "INTR-1"), []);
  assert.deepEqual(filterRuns(runs, "intr-3").map((f) => f.id), ["c"]);
});

test("isUnread: a run in the unread map is unread", () => {
  assert.equal(isUnread({ dir: "/a" }, { "/a": true }, null), true);
  assert.equal(isUnread({ dir: "/a" }, { "/a": true }, "/b"), true);
});

test("isUnread: a run not in the map, or with no map, is read", () => {
  assert.equal(isUnread({ dir: "/a" }, { "/b": true }, null), false);
  assert.equal(isUnread({ dir: "/a" }, {}, null), false);
  assert.equal(isUnread({ dir: "/a" }, undefined, undefined), false);
  assert.equal(isUnread({ dir: "/a" }, null, null), false);
});

test("isUnread: a run whose window is open is read", () => {
  assert.equal(isUnread({ dir: "/a" }, { "/a": true }, "/a"), false);
});
