import { test } from "node:test";
import assert from "node:assert/strict";
import { COMMAND_KEY, commandOf, nextLast, pickSelected } from "../spaces-bar.js";

test("pickSelected: focus wins when it is in the tree", () => {
  assert.equal(pickSelected({ addrs: ["a", "b", "c"], focus: "b", last: "a" }), "b");
});

test("pickSelected: a focus outside the tree falls to last", () => {
  assert.equal(pickSelected({ addrs: ["a", "b", "c"], focus: null, last: "a" }), "a");
  assert.equal(pickSelected({ addrs: ["a", "b", "c"], focus: "bar", last: "b" }), "b");
});

test("pickSelected: last gone from the tree falls to the newest (final) address", () => {
  assert.equal(pickSelected({ addrs: ["a", "b", "c"], focus: null, last: "z" }), "c");
});

test("pickSelected: empty list gives null", () => {
  assert.equal(pickSelected({ addrs: [], focus: "a", last: "a" }), null);
});

test("nextLast: keeps the old value when focus is outside the tree", () => {
  assert.equal(nextLast({ addrs: ["a", "b"], focus: "bar", last: "b" }), "b");
});

test("nextLast: drops the old value when it left the tree", () => {
  assert.equal(nextLast({ addrs: ["a", "b"], focus: null, last: "z" }), null);
});

test("nextLast: takes focus when focus is in the tree", () => {
  assert.equal(nextLast({ addrs: ["a", "b"], focus: "a", last: "b" }), "a");
});

test("commandOf: accepts the four actions and rejects kill", () => {
  assert.equal(COMMAND_KEY, "forge.spaces.cmd");
  for (const action of ["new", "right", "down", "close"]) {
    assert.deepEqual(
      commandOf({ run: "r1", folder: "/f", action, selected: "t1", at: 5 }),
      { run: "r1", folder: "/f", action, selected: "t1", at: 5 },
    );
  }
  assert.throws(() => commandOf({ run: "r1", folder: "/f", action: "kill", selected: "t1", at: 5 }), /unknown action/);
});
