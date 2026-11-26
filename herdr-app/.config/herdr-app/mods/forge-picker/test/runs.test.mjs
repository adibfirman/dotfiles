import test from "node:test";
import assert from "node:assert/strict";
import { statusWord, runTitle, parseRuns, filterRuns, EMPTY_TEXT } from "../runs.js";

test("R103 runTitle uses the title, else the ticket", () => {
  assert.equal(runTitle({ title: "Sidebar", ticket: "INTR-1", id: "x" }), "Sidebar");
  assert.equal(runTitle({ ticket: "INTR-1", id: "x" }), "INTR-1");
  assert.equal(runTitle({ id: "x" }), "x");
  assert.equal(runTitle({}), "");
});

test("R104 statusWord gives the words of the forge-runs mod", () => {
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
  { id: "a", title: "Fix Sidebar Counts" },
  { id: "b", title: "Add remove command" },
  { id: "c", title: "Other", ticket: "INTR-9" },
];

test("R105 filterRuns is case insensitive and matches the middle of a title", () => {
  assert.deepEqual(filterRuns(runs, "sidebar").map((f) => f.id), ["a"]);
  assert.deepEqual(filterRuns(runs, "REMOVE").map((f) => f.id), ["b"]);
  assert.deepEqual(filterRuns(runs, "bar c").map((f) => f.id), ["a"]);
});

test("R106 empty text returns every run in the same order", () => {
  assert.deepEqual(filterRuns(runs, ""), runs);
});

test("R102 parseRuns keeps order and drops a non-array", () => {
  assert.deepEqual(parseRuns(JSON.stringify(runs)), runs);
  assert.deepEqual(parseRuns('{"a":1}'), []);
  assert.deepEqual(parseRuns("null"), []);
});

test("R114 no match gives an empty list", () => {
  assert.deepEqual(filterRuns(runs, "zzz"), []);
  assert.equal(EMPTY_TEXT, "No forge runs");
});

test("a run matches by its title, not by its ticket", () => {
  assert.deepEqual(filterRuns(runs, "INTR-9"), []);
});
