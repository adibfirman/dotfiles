import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../main.js", import.meta.url), "utf8");

test("R170 go writes dir and at in forge.open and no focus field", () => {
  const line = src.split("\n").find((l) => l.includes('setShared("forge.open"'));
  assert.ok(line, "setShared forge.open line exists");
  assert.ok(line.includes("dir: f.dir"));
  assert.ok(line.includes("at: Date.now()"));
  assert.ok(!line.includes("focus"));
  const paneFocus = "pane" + ".focus";
  const agentFocus = "agent" + ".focus";
  assert.ok(!src.includes(paneFocus), "no pane focus call");
  assert.ok(!src.includes(agentFocus), "no agent focus call");
});

test("R132 R133 submit and row click both call go", () => {
  const submit = src.split("\n").find((l) => l.includes('this.input.on("submit"'));
  const click = src.split("\n").find((l) => l.includes(".on_click("));
  assert.ok(submit && submit.includes("this.go("));
  assert.ok(click && click.includes("this.go("));
});

test("R112 R113 close does not write forge.open", () => {
  const m = src.match(/\n  close\(\) \{([\s\S]*?)\n  \}/);
  assert.ok(m, "close() body found");
  assert.ok(!m[1].includes("setShared"));
});

test("R101 the late input focus is skipped after a pick", () => {
  assert.ok(src.includes("if (!this.closed) this.input.focus()"));
});

test("go writes forge.open before closing and ignores repeat calls", () => {
  const m = src.match(/\n  go\(f, _cx\) \{([\s\S]*?)\n  \}/);
  assert.ok(m, "go() body found");
  const body = m[1];
  assert.ok(body.includes("if (!f || this.closed) return;"), "go guards repeat calls");
  const writeAt = body.indexOf('setShared("forge.open"');
  const closeAt = body.indexOf("this.close()");
  assert.ok(writeAt >= 0 && closeAt >= 0 && writeAt < closeAt, "setShared runs before this.close()");
});

test("onKey handles enter so Enter works before input focus settles", () => {
  const m = src.match(/const onKey = \(e, cx\) => \{([\s\S]*?)\n    \};/);
  assert.ok(m, "onKey body found");
  assert.ok(m[1].includes('if (e.key === "enter")'));
  assert.ok(m[1].includes("this.go(rows[this.at], cx)"));
});

test("the row title is bright for an unread run and dim for a read run", () => {
  assert.ok(src.includes('const unread = shared("forge.unread");'));
  assert.ok(src.includes('const openRun = shared("forge.window")?.run;'));
  assert.ok(src.includes(".text_color(isUnread(f, unread, openRun) ? t.foreground : t.muted)"));
});
