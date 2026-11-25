import { test } from "node:test";
import assert from "node:assert/strict";
import { tabClick, tabName, rightChange } from "../tabs.js";

test("tabClick: graph to pr sets prReset", () => {
  assert.deepEqual(tabClick({ tab: "graph", v: "pr", locked: null, prOpen: false }), { tab: "pr", prReset: true });
});

test("tabClick: pr to refs has no prReset and opens refs with no row (R19)", () => {
  const r = tabClick({ tab: "pr", v: "refs", locked: null, prOpen: true });
  assert.deepEqual(r, { tab: "refs" });
  assert.equal("prReset" in r, false);
});

test("tabClick: pr active with an open PR resets to the list (R2)", () => {
  assert.deepEqual(tabClick({ tab: "pr", v: "pr", locked: null, prOpen: true }), { tab: "pr", prReset: true });
});

test("tabClick: pr active with no open PR is a no-op", () => {
  assert.equal(tabClick({ tab: "pr", v: "pr", locked: null, prOpen: false }), null);
});

test("tabClick: a busy label ignores a switch and the active-tab click (R7)", () => {
  assert.equal(tabClick({ tab: "graph", v: "pr", locked: "push", prOpen: false }), null);
  assert.equal(tabClick({ tab: "pr", v: "pr", locked: "push", prOpen: true }), null);
});

test("tabClick: graph to refs and refs to graph have no prReset", () => {
  assert.deepEqual(tabClick({ tab: "graph", v: "refs", locked: null, prOpen: false }), { tab: "refs" });
  assert.deepEqual(tabClick({ tab: "refs", v: "graph", locked: null, prOpen: false }), { tab: "graph" });
});

test("tabName: maps pr and refs, else graph", () => {
  assert.equal(tabName("pr"), "pr");
  assert.equal(tabName("refs"), "refs");
  assert.equal(tabName("x"), "graph");
  assert.equal(tabName(undefined), "graph");
});

test("rightChange: graph to pr resets the list (R1)", () => {
  assert.deepEqual(rightChange("graph", { tab: "pr", prReset: true }), { tab: "pr", reset: true });
});

test("rightChange: pr tab click on pr resets the list (R2)", () => {
  assert.deepEqual(rightChange("pr", { tab: "pr", prReset: true }), { tab: "pr", reset: true });
});

test("rightChange: pr to refs makes References new with no row open (R19)", () => {
  assert.deepEqual(rightChange("pr", { tab: "refs" }), { tab: "refs", reset: false });
});

test("rightChange: a locked click gives null (R7)", () => {
  assert.equal(rightChange("graph", null), null);
});

test("rightChange: the same tab with no prReset gives null", () => {
  assert.equal(rightChange("graph", { tab: "graph" }), null);
});
