import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const main = readFileSync(new URL("../main.js", import.meta.url), "utf8");

test("R187 R188 R189 R190 chat and node alerts pass the event to tell", () => {
  assert.ok(main.includes("this.tell(f, chatToast(kind))"));
  assert.ok(main.includes("this.tell(f, ev)"));
});

test("R191 R192 R193 R194 announce and notices use runToast", () => {
  for (const s of ['runToast("needs")', 'runToast("done")', 'runToast("stopped")', 'runToast("notice", text)']) {
    assert.ok(main.includes(s), `main.js lacks ${s}`);
  }
  for (const s of ["needs you: open the run window\", \"error\"", "done, push and create the PR"]) {
    assert.ok(!main.includes(s), `main.js still holds ${s}`);
  }
});

test("R195 main.js builds no title from the run title", () => {
  const needle = "`${f.title || f.ticket}: ";
  const hits = main.split("\n").filter((l) => l.includes(needle));
  assert.deepEqual(hits, []);
});

test("R209 tell keeps the action and the sound", () => {
  assert.ok(main.includes("toastArgs(f, ev, ev.level, space)"));
  assert.ok(main.includes("this.ding(ev.sound)"));
});

test("R212 the rename failed notify is unchanged", () => {
  assert.ok(main.includes('title: "Forge: rename failed", body:'));
});
