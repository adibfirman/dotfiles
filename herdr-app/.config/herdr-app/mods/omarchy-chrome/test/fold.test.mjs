import test from "node:test";
import assert from "node:assert/strict";
import { isFolded, toggled, chevronName, heightOps, FOLDED_PX, SECTIONS } from "../fold.js";

const open = { spaces: { weight: 2 }, runs: { weight: 1 }, agents: { weight: 2 } };

test("R9 toggle keeps the other sections", () => {
  const state = { runs: true };
  const next = toggled(state, "agents");
  assert.deepEqual(next, { runs: true, agents: true });
  assert.deepEqual(state, { runs: true });
  assert.deepEqual(toggled(next, "agents"), { runs: true });
});

test("R11 narrow shows every section open", () => {
  const state = { spaces: true, runs: true };
  for (const id of Object.keys(SECTIONS)) assert.equal(isFolded(state, id, true), false);
  assert.equal(isFolded(state, "spaces", false), true);
});

test("R10 same saved state gives the same fold after a restart", () => {
  assert.ok("agents" in SECTIONS);
  const saved = JSON.parse(JSON.stringify({ agents: true }));
  assert.equal(isFolded(saved, "agents", false), true);
  assert.equal(isFolded(JSON.parse(JSON.stringify(saved)), "agents", false), true);
  assert.equal(isFolded(undefined, "agents", false), false);
});

test("R5 chevron points down when open and right when folded", () => {
  assert.equal(chevronName(false), "chevron-down");
  assert.equal(chevronName(true), "chevron-right");
});

test("R6 folded open-size block gets a px op", () => {
  assert.deepEqual(heightOps(open, { runs: true }, false), [{ id: "runs", px: FOLDED_PX }]);
});

test("R6 unfolded px block gets a weight op", () => {
  const sizes = { ...open, agents: { px: FOLDED_PX } };
  assert.deepEqual(heightOps(sizes, {}, false), [{ id: "agents", weight: 2 }]);
});

test("R6 equal sizes give no op", () => {
  assert.deepEqual(heightOps(open, {}, false), []);
  const folded = { ...open, spaces: { px: FOLDED_PX } };
  assert.deepEqual(heightOps(folded, { spaces: true }, false), []);
});

test("R12 narrow gives restore ops for folded blocks", () => {
  const sizes = { ...open, spaces: { px: FOLDED_PX } };
  assert.deepEqual(heightOps(sizes, { spaces: true }, true), [{ id: "spaces", weight: 2 }]);
});

test("R57 folded height leaves equal space above and below the header row", () => {
  assert.equal(FOLDED_PX, 2 + 10 + 26 + 10 + 2);
});
