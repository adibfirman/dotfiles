import { test } from "node:test";
import assert from "node:assert/strict";
import { tabClick } from "../tabs.js";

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
