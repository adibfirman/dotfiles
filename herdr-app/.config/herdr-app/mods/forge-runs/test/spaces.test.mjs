import { test } from "node:test";
import assert from "node:assert/strict";
import * as spaces from "../spaces.js";
import {
  LABEL_KEY, labelOf, treeKey, runArgs, addressOf, addrsOf, addTerminal, removeAddr,
  pruneDead, parseTrees, toLayout, foldersOf, folderOf, ownedBy, orphans, branchText,
} from "../spaces.js";

test("branchText: a run branch wins, a workspace uses its one shared repo branch, else workspace or none", () => {
  assert.equal(branchText({ branch: "fix/A", mode: "workspace", repos: [{ branch: "x" }] }, "no branch"), "fix/A");
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "fix/B" }, { branch: "fix/B" }] }, "no branch"), "fix/B");
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "fix/B" }, { branch: "fix/C" }] }, "no branch"), "workspace");
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "" }, { branch: "" }] }, "no branch"), "workspace");
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "fix/D" }, { branch: "" }] }, "no branch"), "fix/D");
  assert.equal(branchText({ branch: "", mode: "repo", repos: [] }, "no branch"), "no branch");
  assert.equal(branchText({ branch: "", mode: "repo" }, "this branch"), "this branch");
});

test("runArgs: exact array, no herdr. label, cwd is the folder, labels differ per run", () => {
  assert.deepEqual(runArgs("r1", "/w/a"), [
    "run", "--bg", "--json", "--no-notify", "--outlive-parent", "--keep",
    "--label", "forge.spaces=r1", "--cwd", "/w/a",
  ]);
  assert.equal(runArgs("r1", "/w/a").some((a) => a.startsWith("herdr.")), false);
  assert.equal(runArgs("r1", "/w/a")[runArgs("r1", "/w/a").indexOf("--cwd") + 1], "/w/a");
  assert.notEqual(labelOf("r1"), labelOf("r2"));
  assert.equal(treeKey("r1", "/w/a"), "r1\n/w/a");
});

test("addressOf: reads the address, throws on missing or bad output", () => {
  assert.equal(addressOf('{"address":"t7"}'), "t7");
  assert.throws(() => addressOf('{"id":"x"}'), /hc run gave no address/);
  assert.throws(() => addressOf('{"address":""}'), /hc run gave no address/);
  assert.throws(() => addressOf("null"), /hc run gave no address/);
  assert.throws(() => addressOf("not json"), /hc run gave no address/);
});

test("addTerminal: new on null, new on a leaf, and new appends to a row", () => {
  assert.deepEqual(addTerminal(null, null, "new", "a"), { terminal: "a" });
  assert.deepEqual(addTerminal({ terminal: "a" }, "a", "new", "b"), {
    type: "row", children: [{ terminal: "a" }, { terminal: "b" }],
  });
  const row = { type: "row", children: [{ terminal: "a" }, { terminal: "b" }] };
  assert.deepEqual(addTerminal(row, "a", "new", "c"), {
    type: "row", children: [{ terminal: "a" }, { terminal: "b" }, { terminal: "c" }],
  });
});

test("addTerminal: right and down split the selected leaf", () => {
  assert.deepEqual(addTerminal({ terminal: "a" }, "a", "right", "b"), {
    type: "row", children: [{ terminal: "a" }, { terminal: "b" }],
  });
  assert.deepEqual(addTerminal({ terminal: "a" }, "a", "down", "b"), {
    type: "column", children: [{ terminal: "a" }, { terminal: "b" }],
  });
});

test("addTerminal: a parent of the same type takes the new leaf beside selected, no nesting", () => {
  const row = { type: "row", children: [{ terminal: "a" }, { terminal: "b" }] };
  assert.deepEqual(addTerminal(row, "a", "right", "c"), {
    type: "row", children: [{ terminal: "a" }, { terminal: "c" }, { terminal: "b" }],
  });
});

test("addTerminal: a parent of another type nests the split", () => {
  const row = { type: "row", children: [{ terminal: "a" }, { terminal: "b" }] };
  assert.deepEqual(addTerminal(row, "a", "down", "c"), {
    type: "row",
    children: [{ type: "column", children: [{ terminal: "a" }, { terminal: "c" }] }, { terminal: "b" }],
  });
});

test("addTerminal: an unknown selected falls back to new, and the input is not mutated", () => {
  const tree = { type: "column", children: [{ terminal: "a" }, { terminal: "b" }] };
  const before = JSON.stringify(tree);
  assert.deepEqual(addTerminal(tree, "zz", "right", "c"), {
    type: "row", children: [tree, { terminal: "c" }],
  });
  addTerminal(tree, "a", "right", "c");
  assert.equal(JSON.stringify(tree), before);
});

test("removeAddr: removes only that leaf, collapses one-child containers, last leaf gives null", () => {
  const tree = {
    type: "row",
    children: [{ terminal: "a" }, { type: "column", children: [{ terminal: "b" }, { terminal: "c" }] }],
  };
  const out = removeAddr(tree, "b");
  assert.deepEqual(out, { type: "row", children: [{ terminal: "a" }, { terminal: "c" }] });
  assert.deepEqual(addrsOf(out), ["a", "c"]);
  assert.deepEqual(removeAddr({ type: "row", children: [{ terminal: "a" }, { terminal: "b" }] }, "a"), { terminal: "b" });
  assert.equal(removeAddr({ terminal: "a" }, "a"), null);
});

test("pruneDead and parseTrees: dead leaves leave, empty trees drop, bad JSON gives {}", () => {
  const tree = { type: "row", children: [{ terminal: "a" }, { terminal: "dead" }] };
  assert.deepEqual(pruneDead(tree, ["a"]), { terminal: "a" });
  assert.equal(pruneDead({ terminal: "x" }, ["a"]), null);
  const raw = JSON.stringify({ k1: tree, k2: { terminal: "gone" } });
  assert.deepEqual(parseTrees(raw, ["a"]), { k1: { terminal: "a" } });
  assert.deepEqual(parseTrees("{bad", ["a"]), {});
  assert.deepEqual(parseTrees(null, ["a"]), {});
});

test("parseTrees: a saved tree comes back after a restart when its terminals are live", () => {
  const tree = {
    type: "row",
    children: [{ terminal: "a" }, { type: "column", children: [{ terminal: "b" }, { terminal: "c" }] }],
  };
  const key = treeKey("r1", "/w/a");
  const raw = JSON.stringify({ [key]: tree });
  assert.deepEqual(parseTrees(raw, ["a", "b", "c"]), { [key]: tree });
});

test("toLayout: shape for a nested tree, null for null", () => {
  const leaf = (addr) => ({ kind: "terminal", addr });
  const tree = { type: "row", children: [{ terminal: "a" }, { type: "column", children: [{ terminal: "b" }, { terminal: "c" }] }] };
  assert.deepEqual(toLayout(tree, leaf), {
    type: "row",
    gap: 6,
    size: { weight: 1 },
    children: [
      { kind: "terminal", addr: "a" },
      {
        type: "column",
        gap: 6,
        size: { weight: 1 },
        children: [{ kind: "terminal", addr: "b" }, { kind: "terminal", addr: "c" }],
      },
    ],
  });
  assert.equal(toLayout(null, leaf), null);
});

test("foldersOf and folderOf: repo run, workspace with repos, workspace with none, picked fallback", () => {
  const repoRun = { worktree: "/w/a" };
  assert.deepEqual(foldersOf(repoRun), ["/w/a"]);
  assert.equal(folderOf(repoRun, "/w/a"), "/w/a");

  const wsRun = { mode: "workspace", repos: [{ worktree: "/w/x" }, { worktree: "/w/y" }] };
  assert.deepEqual(foldersOf(wsRun), ["/w/x", "/w/y"]);
  assert.equal(folderOf(wsRun, "/w/y"), "/w/y");
  assert.equal(folderOf(wsRun, "/w/none"), "/w/x");

  const emptyWs = { mode: "workspace", repos: [] };
  assert.deepEqual(foldersOf(emptyWs), []);
  assert.equal(folderOf(emptyWs, "/w/x"), null);
});

test("ownedBy and orphans: other runs and unlabeled terminals are handled", () => {
  const terminals = [
    { address: "t1", state: "live", labels: { [LABEL_KEY]: "r1" } },
    { address: "t2", state: "live", labels: { [LABEL_KEY]: "r2" } },
    { address: "t3", state: "live", labels: { [LABEL_KEY]: "gone" } },
    { address: "t4", state: "live" },
    { address: "t5", state: "exited", labels: { [LABEL_KEY]: "gone" } },
  ];
  assert.deepEqual(ownedBy(terminals, "r1"), ["t1"]);
  assert.equal(ownedBy(terminals, "r1").includes("t2"), false);
  assert.deepEqual(orphans(terminals, ["r1", "r2"]), ["t3"]);
});

test("open never creates a terminal: no export starts a terminal", () => {
  const names = Object.keys(spaces);
  assert.equal(names.some((n) => /^(open|start|spawn)/i.test(n)), false);
});
