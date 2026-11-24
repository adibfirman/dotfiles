import { test } from "node:test";
import assert from "node:assert/strict";
import { keptStatus, statusSlot } from "../status.js";

const ST = { nodes: [], edges: [] };

test("keptStatus: same run and round gives the status (R10, R11)", () => {
  assert.equal(keptStatus(statusSlot("r1", 2, ST), "r1", 2), ST);
});

test("keptStatus: another run gives null (R12)", () => {
  assert.equal(keptStatus(statusSlot("r1", 2, ST), "r2", 2), null);
});

test("keptStatus: another round gives null (R12)", () => {
  assert.equal(keptStatus(statusSlot("r1", 2, ST), "r1", 3), null);
});

test("keptStatus: null round matches null round and undefined round", () => {
  assert.equal(keptStatus(statusSlot("r1", null, ST), "r1", null), ST);
  assert.equal(keptStatus(statusSlot("r1", undefined, ST), "r1", undefined), ST);
  assert.equal(keptStatus(statusSlot("r1", null, ST), "r1", 1), null);
});

test("keptStatus: undefined kept gives null, so the bar and graph show Loading… (R14)", () => {
  assert.equal(keptStatus(undefined, "r1", 1), null);
  assert.equal(keptStatus(null, "r1", null), null);
});

test("keptStatus: a slot whose st is not an object gives null", () => {
  assert.equal(keptStatus({ run: "r1", round: null, st: null }, "r1", null), null);
  assert.equal(keptStatus({ run: "r1", round: null, st: "x" }, "r1", null), null);
});

test("statusSlot: undefined round becomes null", () => {
  assert.deepEqual(statusSlot("r1", undefined, ST), { run: "r1", round: null, st: ST });
  assert.deepEqual(statusSlot("r1", 4, ST), { run: "r1", round: 4, st: ST });
});
