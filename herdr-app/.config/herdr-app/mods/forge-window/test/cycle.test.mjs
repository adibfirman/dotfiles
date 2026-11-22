import { test } from "node:test";
import assert from "node:assert/strict";
import { cycleNote, cycleStep, stepName } from "../cycle.js";

test("cycleStep: old flow for an old-flow run, else the step's words", () => {
  assert.equal(cycleStep({ cycle: 1, oldFlow: true, step: "DONE" }), "old flow");
  assert.equal(cycleStep({ cycle: 3, step: "CHECK" }), "checking");
  assert.equal(cycleStep({ cycle: 3, step: "NOPE" }), "");
  assert.equal(cycleStep(null), "");
});

test("stepName: the old flow's step OLD reads as old flow", () => {
  assert.equal(stepName("OLD"), "old flow");
  assert.equal(cycleStep({ cycle: 2, oldFlow: true, step: "OLD" }), "old flow");
});

test("cycleNote: nothing for the first cycle, then the source and the text", () => {
  assert.equal(cycleNote(null), null);
  assert.equal(cycleNote({ cycle: 1, cycleOpen: { reason: "initial" } }), null);
  assert.deepEqual(cycleNote({ cycle: 8, cycleOpen: { followup: { source: "user", text: "Fix the checks.\n\nMore." } } }), { source: "follow-up", text: "Fix the checks.\n\nMore." });
  assert.equal(cycleNote({ cycle: 3, cycleOpen: { followup: { source: "pr", text: "x" } } }).source, "PR follow-up");
  assert.equal(stepName("CHECK"), "checking");
  assert.equal(stepName(undefined), "");
  assert.deepEqual(cycleNote({ cycle: 2, cycleOpen: { slug: "cex-slot", reason: "slot in the past" } }), { source: null, text: "slot in the past" });
  assert.deepEqual(cycleNote({ cycle: 2, cycleOpen: { start: "verify" } }), { source: null, text: "started at verify" });
});
