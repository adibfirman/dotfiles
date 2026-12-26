import { test } from "node:test";
import assert from "node:assert/strict";
import { forgeRunOf, firstMessageTitle, shouldAutoRename, stripForgeBootstrap } from "../forge-bridge.js";

test("forgeRunOf resolves explicit run dir or forge=<ticket>/chat label", () => {
  const runs = [{ dir: "/r/a", ticket: "chat-1", title: "New chat" }];
  assert.deepEqual(forgeRunOf(null, runs, "/r/a"), runs[0]);
  assert.deepEqual(forgeRunOf(null, runs, "/r/other"), { dir: "/r/other", title: "" });
  assert.deepEqual(forgeRunOf({ labels: { forge: "chat-1/chat" } }, runs), runs[0]);
  assert.equal(forgeRunOf({ labels: { forge: "chat-1/1/explore" } }, runs), null);
});

test("firstMessageTitle strips markdown, ignores slash commands, and caps words/length", () => {
  assert.equal(firstMessageTitle("/model opus"), "");
  assert.equal(firstMessageTitle("!ls"), "");
  assert.equal(firstMessageTitle("## Fix login redirect loop on iOS safari"), "Fix login redirect loop on iOS safari");
  assert.equal(firstMessageTitle("- one two three four five six seven eight nine"), "one two three four five six seven");
  assert.ok(firstMessageTitle("superlongword ".repeat(10)).length <= 60);
});

test("shouldAutoRename handles placeholder, one-time session refinement, and manual lock", () => {
  assert.equal(shouldAutoRename({ currentTitle: "New chat", autoEntry: null, nextTitle: "Fix login", source: "message" }), true);
  assert.equal(shouldAutoRename({ currentTitle: "New chat", autoEntry: null, nextTitle: "Claude Code", source: "session" }), false);
  assert.equal(shouldAutoRename({ currentTitle: "New chat", autoEntry: null, nextTitle: "Ready in run chat-1", source: "session" }), false);
  assert.equal(shouldAutoRename({ currentTitle: "Fix login", autoEntry: { title: "Fix login", source: "message" }, nextTitle: "Auth Redirect Fix", source: "session" }), true);
  assert.equal(shouldAutoRename({ currentTitle: "Auth Redirect Fix", autoEntry: { title: "Auth Redirect Fix", source: "session" }, nextTitle: "Another Title", source: "session" }), false);
  assert.equal(shouldAutoRename({ currentTitle: "My Manual Name", autoEntry: { title: "Fix login", source: "message" }, nextTitle: "Auth Redirect Fix", source: "session" }), false);
});

test("stripForgeBootstrap drops bare bootstrap user prompt, strips prefix with message, and keeps normal messages", () => {
  const bare = [
    { kind: "user", key: "u1", text: "Read /repo/.forge/runs/chat-1/chat-prompt.md and follow it." },
    { kind: "assistant", key: "a1", text: "Ready." },
  ];
  assert.deepEqual(stripForgeBootstrap(bare), [{ kind: "assistant", key: "a1", text: "Ready." }]);

  const withMsg = [
    { kind: "user", key: "u1", text: "Read /repo/.forge/runs/chat-1/chat-prompt.md and follow it.\n\nFix the login bug" },
  ];
  assert.deepEqual(stripForgeBootstrap(withMsg), [{ kind: "user", key: "u1", text: "Fix the login bug" }]);

  const normal = [{ kind: "user", key: "u1", text: "Hello there" }];
  assert.deepEqual(stripForgeBootstrap(normal), normal);
});
