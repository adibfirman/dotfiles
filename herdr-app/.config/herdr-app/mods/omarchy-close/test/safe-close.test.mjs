import { test } from "node:test";
import assert from "node:assert/strict";
import { closeSafely } from "../safe-close.js";

test("closeSafely parks Forge Chat terminal on tab.close instead of killing it", async () => {
  const calls = [];
  const api = {
    focused: () => ({ tab: "tb2", pane: "p2" }),
    spaces: () => [{ id: "sp1", tabs: [{ id: "tb1" }, { id: "tb2" }] }],
    panes: () => [
      { pane: "p1", tab: "tb1", terminal: "t1" },
      { pane: "p2", tab: "tb2", terminal: "t2" },
    ],
    terminals: () => [
      { address: "t1", labels: {} },
      { address: "t2", labels: { forge: "chat-abc/chat" } },
    ],
    command: async (cmd, args) => calls.push([cmd, args]),
    notify: () => {},
    confirmCloseSpace: () => calls.push(["confirmCloseSpace"]),
  };
  await closeSafely("tab.close", { id: "tb2" }, api);
  assert.deepEqual(calls, [["terminal.park", { terminal: "t2" }]]);
});

test("closeSafely still runs tab.close for non-Forge tabs", async () => {
  const calls = [];
  const api = {
    focused: () => ({ tab: "tb1", pane: "p1" }),
    spaces: () => [{ id: "sp1", tabs: [{ id: "tb1" }, { id: "tb2" }] }],
    panes: () => [
      { pane: "p1", tab: "tb1", terminal: "t1" },
      { pane: "p2", tab: "tb2", terminal: "t2" },
    ],
    terminals: () => [{ address: "t1", labels: {} }],
    command: async (cmd, args) => calls.push([cmd, args]),
    notify: () => {},
    confirmCloseSpace: () => calls.push(["confirmCloseSpace"]),
  };
  await closeSafely("tab.close", { id: "tb1" }, api);
  assert.deepEqual(calls, [["tab.close", { id: "tb1" }]]);
});
