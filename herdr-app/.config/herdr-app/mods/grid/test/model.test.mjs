import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chatPlace, startCwd, startArgs } from "../model.js";

const mods = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

test("chatPlace finds the chat of the grid", () => {
  const panes = [{ terminal: null, tab: "tb1" }, { terminal: "t1", tab: "tb1" }, { terminal: "t2", tab: "tb2" }];
  assert.equal(chatPlace("", panes, "tb1"), "none");
  assert.equal(chatPlace("t1", panes, "tb1"), "here");
  assert.equal(chatPlace("t2", panes, "tb1"), "elsewhere");
  assert.equal(chatPlace("t3", panes, "tb1"), "parked");
});

test("startCwd takes the focused terminal, then the first one, then the folder of the space", () => {
  const space = { folder: "/space", tabs: [{ id: "tb1" }] };
  const first = { tab: "tb1", cwd: "/first" };
  const other = { tab: "tb9", cwd: "/other", focused: true };
  assert.equal(startCwd(space, [other, first, { tab: "tb1", cwd: "/focused", focused: true }]), "/focused");
  assert.equal(startCwd(space, [other, { tab: "tb1", cwd: null }, first]), "/first");
  assert.equal(startCwd(space, [other]), "/space");
  assert.equal(startCwd(null, []), "");
});

test("startArgs passes the agent only with no saved session", () => {
  assert.deepEqual(startArgs("sp1", { cwd: "/w", agent: "agy", text: " --model  flash " }),
    ["grid", "--space", "sp1", "--cwd", "/w", "--agent", "agy", "--", "--model", "flash"]);
  assert.deepEqual(startArgs("sp1", { agent: "agy", session: "abc" }), ["grid", "--space", "sp1", "--"]);
});

test("grid/chat.js equals forge-window/chat.js", () => {
  const copy = fs.readFileSync(path.join(mods, "grid/chat.js"));
  assert.ok(copy.equals(fs.readFileSync(path.join(mods, "forge-window/chat.js"))), "edit forge-window/chat.js, then copy it");
});
