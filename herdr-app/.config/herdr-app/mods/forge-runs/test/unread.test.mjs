import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";
import { unreadAfter, chatEvent } from "../alerts.js";

const main = readFileSync(new URL("../main.js", import.meta.url), "utf8");

test("unreadAfter: a chat turn that ends marks the run when its window is not open", () => {
  assert.deepEqual(unreadAfter({}, "/a", chatEvent("working", "done"), null), { "/a": true });
  assert.deepEqual(unreadAfter({}, "/a", chatEvent("working", "blocked"), "/b"), { "/a": true });
  assert.deepEqual(unreadAfter(undefined, "/a", "done", null), { "/a": true });
});

test("unreadAfter: a turn that ends in the open window does not mark the run", () => {
  assert.deepEqual(unreadAfter({}, "/a", "done", "/a"), {});
});

test("unreadAfter: no chat event keeps the map, as the same object", () => {
  const map = { "/b": true };
  assert.equal(unreadAfter(map, "/a", null, null), map);
  assert.equal(unreadAfter(map, "/a", chatEvent("working", "idle"), null), map);
  assert.equal(unreadAfter(map, "/b", "done", null), map);
});

test("unreadAfter: the open window clears only its own run", () => {
  const map = { "/a": true, "/b": true };
  assert.deepEqual(unreadAfter(map, "/a", null, "/a"), { "/b": true });
  assert.deepEqual(unreadAfter(map, "/a", "done", "/a"), { "/b": true });
  assert.deepEqual(map, { "/a": true, "/b": true });
});

test("main: the open window clears unread, the poll marks it, and the row and its key read it", () => {
  const open = main.slice(main.indexOf("async function openRunWindowNow("), main.indexOf("function closeRunWindow("));
  assert.ok(open.includes("markUnread(f.dir, null, f.dir)"));
  const chat = main.slice(main.indexOf("async chatAlerts("));
  assert.ok(chat.includes('markUnread(f.dir, kind, shared("forge.window")?.run ?? null)'));
  assert.ok(chat.includes('this.dropGone("forge.unread", next)'));
  const keyLine = main.split("\n").find((l) => l.includes("JSON.stringify(next.map("));
  assert.ok(keyLine?.includes('shared("forge.unread")?.[f.dir]'));
  assert.ok(main.includes(".when(unread, (e) => e.text_color(t.foreground))"));
});
