import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const read = (name) => readFileSync(new URL(`../${name}`, import.meta.url), "utf8");
const main = read("main.js");
const calls = main.split("\n").filter((l) => l.includes("openRunWindow(") && !l.includes("function openRunWindow"));

test("R134 R170 R171 no forge-runs file calls pane.focus or agent.focus", () => {
  const needles = ['run("pane' + '.focus"', 'run("agent' + '.focus"'];
  for (const name of ["main.js", "window.js", "mark.js"]) {
    const text = read(name);
    for (const n of needles) assert.ok(!text.includes(n), `${name} holds ${n}`);
  }
  for (const word of ["focusLater", "focusTarget", "openFocus", "focusStillValid", "viewCx"]) {
    assert.ok(!main.includes(word), `main.js holds ${word}`);
  }
});

test("R156 R157 runJob uses the open slot", () => {
  assert.ok(main.includes("claimOpen(slot"));
  assert.ok(main.includes("releaseOpen(slot, gen)"));
  assert.ok(main.includes("isCurrentOpen(slot, gen)"));
  assert.ok(!main.includes("let opening"));
});

test("R139 R140 R172 the open calls pass no focus", () => {
  for (const l of calls) assert.ok(!l.includes("focus"), l);
  const timer = calls.filter((l) => l.includes("timer: true"));
  assert.equal(timer.length, 1);
  const rows = calls.filter((l) => l.includes("openRunWindow(f)"));
  assert.equal(rows.length, 2);
  const picked = calls.filter((l) => l.includes("forge.open") || l.includes("o.tab"));
  assert.equal(picked.length, 2);
  for (const l of picked) assert.ok(l.includes('o.tab ?? "graph"'));
});

test("R174 R183 row uses rowMark and the key holds the chat state", () => {
  assert.ok(main.includes("rowMark(f, this.working.has(f.dir), t)"));
  assert.ok(main.includes("this.working = working"));
  const keyLine = main.split("\n").find((l) => l.includes("JSON.stringify(next.map("));
  assert.ok(keyLine?.includes("this.working.has(f.dir)]"));
  const chat = main.slice(main.indexOf("async chatAlerts("));
  assert.ok(chat.indexOf("chatWorking(term.status)") > chat.indexOf("const term = terminals().find"));
});

test("R175 R177 R178 both rows turn the spinner", () => {
  const turn = ".when(spin, (e) => e.spin(900))";
  assert.ok(main.includes(`ico(mark, 14)${turn}`));
  assert.ok(main.includes(`ico(mark, 12)${turn}`));
  assert.equal(main.split(turn).length - 1, 2);
});

test("loadForge updates this.forge before awaiting notices and checks pending opens", () => {
  const m = main.match(/\n  loadForge\(cx\) \{([\s\S]*?)\n  \}/);
  assert.ok(m, "loadForge body found");
  const body = m[1];
  const setAt = body.indexOf("this.forge = next;");
  const openAt = body.indexOf("this.openRequested(cx);");
  const noticesAt = body.indexOf("await this.notices(next);");
  assert.ok(setAt >= 0 && openAt > setAt && noticesAt > openAt);
});

test("scheduleOpen waits 60 ms on this view before opening the modal dialog", () => {
  const m = main.match(/\n  scheduleOpen\(cx\) \{([\s\S]*?)\n  \}/);
  assert.ok(m, "scheduleOpen body found");
  const body = m[1];
  assert.ok(body.includes("cx.spawn(async (cx) =>"));
  assert.ok(body.includes("await cx.sleep(60);"));
  assert.ok(main.includes("if (!checking()) this.scheduleOpen(cx);"));
});
