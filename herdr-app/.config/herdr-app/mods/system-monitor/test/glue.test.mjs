// Source-scan checks of the Herdr glue. main.js imports herdr modules node cannot load, so it is read, not run.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";

const dir = new URL("..", import.meta.url);
const main = readFileSync(new URL("main.js", dir), "utf8");
const jsFiles = readdirSync(dir).filter((f) => f.endsWith(".js"));

test("no .js file of the mod uses the file reader (D20)", () => {
  const word = "read" + "TextFile";
  assert.ok(jsFiles.includes("main.js"));
  for (const f of jsFiles) {
    assert.ok(!readFileSync(new URL(f, dir), "utf8").includes(word), `${f} contains ${word}`);
  }
});

// Index of the bracket that closes the one at `open`, or -1.
function closeOf(src, open, openCh, closeCh) {
  let depth = 0;
  for (let i = open; i < src.length; i++) {
    if (src[i] === openCh) depth++;
    else if (src[i] === closeCh && --depth === 0) return i;
  }
  return -1;
}

// Line comments removed, so words in comments do not count.
const code = main.replace(/^\s*\/\/.*$/gm, "");

test("exec is called once, only inside run, with timeout: 4000 (sample-ends, D15)", () => {
  const calls = [...code.matchAll(/\bexec\s*\(/g)];
  assert.equal(calls.length, 1, "exec must be called exactly once");
  const helper = code.match(/const\s+run\s*=\s*\([^)]*\)\s*=>\s*(exec\s*\()/);
  assert.ok(helper, "the exec call must be the body of the run helper");
  const start = helper.index + helper[0].length - helper[1].length;
  assert.equal(start, calls[0].index, "the one exec call is not the run helper's");
  const end = closeOf(code, code.indexOf("(", start), "(", ")");
  assert.ok(end > 0, "unclosed exec call");
  assert.match(code.slice(start, end + 1), /(?<![\w$])timeout:\s*4000(?!\d)/);
});

test("exec is referenced only by its import and the run helper (no aliasing)", () => {
  const refs = [...code.matchAll(/(?<![\w$.])exec(?![\w$])/g)].map((m) => m.index);
  assert.equal(refs.length, 2, "exec may appear only in the import and in run");
  assert.match(code.slice(0, refs[0]), /import\s*\{[^}]*$/);
  assert.equal(refs[1], [...code.matchAll(/\bexec\s*\(/g)][0].index);
});

test("every await is on run(...), hc(...) or Promise.all/allSettled (sample-ends)", () => {
  const awaits = [...code.matchAll(/\bawait\b/g)];
  assert.ok(awaits.length >= 1);
  for (const m of awaits) {
    const rest = code.slice(m.index + 5);
    assert.match(rest, /^\s+(run\s*\(|hc\s*\(|Promise\.(all|allSettled)\s*\()/, `await at offset ${m.index} is not bounded`);
  }
});

test("poll returns early on a failed tryEnter, before cx.spawn (no-overlap)", () => {
  const guard = code.search(/if\s*\(\s*!this\.gate\.tryEnter\(\)\s*\)\s*return\b/);
  assert.ok(guard >= 0, "poll must early-return when tryEnter fails");
  assert.equal([...code.matchAll(/this\.gate\.tryEnter\b/g)].length, 1);
  const spawn = code.indexOf("cx.spawn", guard);
  assert.ok(spawn > guard, "the gate check must come before cx.spawn");
});

test("the poll gate is left in a finally block (no-overlap)", () => {
  const blocks = [...code.matchAll(/\bfinally\s*\{/g)].map((m) => {
    const open = m.index + m[0].length - 1;
    return code.slice(open, closeOf(code, open, "{", "}"));
  });
  assert.ok(blocks.some((b) => /this\.gate\.leave\(\)/.test(b)), "no finally block leaves this.gate");
});

// Body of the class method `name`, from its opening brace to the matching one.
function bodyOf(name) {
  const m = code.match(new RegExp(`\\n  ${name}\\([^)]*\\)\\s*\\{`));
  assert.ok(m, `method ${name} not found`);
  const open = m.index + m[0].length - 1;
  const close = closeOf(code, open, "{", "}");
  assert.ok(close > 0, `unclosed method ${name}`);
  return code.slice(open, close + 1);
}

// Text of the finally block(s) of `src`.
const finallyBlocks = (src) => [...src.matchAll(/\bfinally\s*\{/g)].map((m) => {
  const open = m.index + m[0].length - 1;
  return src.slice(open, closeOf(src, open, "{", "}"));
});

test("open and cleanup take the open gate before cx.spawn and leave it in a finally (one-btop)", () => {
  for (const name of ["open", "cleanup"]) {
    const body = bodyOf(name);
    const gate = body.search(/if\s*\(\s*!this\.openGate\.tryEnter\(\)\s*\)\s*return\b/);
    assert.ok(gate >= 0, `${name} must early-return when openGate.tryEnter fails`);
    const spawn = body.indexOf("cx.spawn");
    assert.ok(spawn > gate, `${name}: the gate check must come before cx.spawn`);
    assert.ok(finallyBlocks(body).some((b) => /this\.openGate\.leave\(\)/.test(b)), `${name} must leave openGate in a finally`);
  }
});

test("open kills the recorded terminal, then starts btop with home(), then opens the window (one-btop)", () => {
  const body = bodyOf("open");
  const kill = body.search(/hc\(\s*\[\s*"kill"\s*,\s*old\.terminal\s*\]\s*\)/);
  const start = body.search(/hc\(\s*btopRunArgs\(/);
  const overlay = body.indexOf("openOverlay(");
  assert.ok(kill >= 0, "no kill of the recorded terminal");
  assert.ok(start > kill, "the start must come after the kill");
  assert.ok(overlay > start, "openOverlay must come after the start");
  assert.match(body, /btopRunArgs\(\s*metric\s*,\s*home\(\)\s*\)/);
  const call = body.slice(overlay, closeOf(body, body.indexOf("(", overlay), "(", ")") + 1);
  assert.match(call, /kind:\s*"window"/);
  assert.match(call, /width:\s*0\.8(?!\d)/);
  assert.match(call, /height:\s*0\.8(?!\d)/);
  assert.doesNotMatch(call, /(?<![\w$])key\s*:/);
});

test("init: the bar copy returns first; the cleanup follows poll, a checking() check and startMs (fresh-survives)", () => {
  const body = bodyOf("init");
  const ret = body.search(/if\s*\(\s*props\(\)\?\.overlay\s*\)\s*return\b/);
  const poll = body.indexOf("this.poll(");
  const cleanup = body.search(/this\.cleanup\(/);
  assert.ok(ret >= 0, "init must return for props()?.overlay");
  assert.ok(poll > ret, "the overlay return must come before this.poll(");
  assert.ok(cleanup > ret, "the overlay return must come before the cleanup");
  assert.match(body, /if\s*\(\s*!checking\(\)\s*\)\s*this\.cleanup\(/);
  const clean = bodyOf("cleanup");
  const start = clean.search(/this\.startMs\s*=\s*Date\.now\(\)/);
  const gate = clean.indexOf("this.openGate.tryEnter()");
  assert.ok(start >= 0 && gate > start, "this.startMs must be set before openGate.tryEnter()");
});

test("cleanup lists by label, gets each terminal, kills only orphans, clears only an unchanged record (fresh-survives)", () => {
  const body = bodyOf("cleanup");
  const ls = body.search(/hc\(\s*\[\s*"ls"/);
  assert.ok(ls >= 0, "no hc ls");
  const lsCall = body.slice(ls, closeOf(body, body.indexOf("(", ls), "(", ")") + 1);
  assert.match(lsCall, /"--label"/);
  assert.match(lsCall, /\bLABEL\b/);
  const get = body.search(/hc\(\s*\[\s*"get"/);
  assert.ok(get > ls, "hc get must come after hc ls");
  assert.match(body, /if\s*\(\s*isOrphan\([^)]*this\.startMs[^)]*\)\s*\)\s*await\s+hc\(\s*\[\s*"kill"/);
  assert.equal([...body.matchAll(/hc\(\s*\[\s*"kill"/g)].length, 1);
  assert.doesNotMatch(code, /(?<![\w$])isOld\s*\(/);
  assert.match(body, /const\s+before\s*=\s*shared\(KEY\)/);
  assert.match(body, /if\s*\(\s*shared\(KEY\)\?\.terminal\s*===\s*before\?\.terminal\s*\)\s*setShared\(\s*KEY\s*,\s*null\s*\)/);
  assert.ok(body.indexOf("const before") < body.indexOf("this.openGate.tryEnter()"), "the record must be read before tryEnter");
});

test("the bar's x handler closes the window and kills the terminal, and stops the press (one-btop)", () => {
  const body = bodyOf("bar");
  const m = body.match(/\.id\("sm-close"\)/);
  assert.ok(m, "no x button");
  const rest = body.slice(m.index);
  const down = rest.match(/\.on_mouse_down\(\s*"left"\s*,/);
  assert.ok(down, "the x has no on_mouse_down");
  const downCall = rest.slice(down.index, closeOf(rest, rest.indexOf("(", down.index), "(", ")") + 1);
  assert.match(downCall, /stop_propagation\(\)/);
  const click = rest.match(/\.on_click\(/);
  assert.ok(click, "the x has no on_click");
  const clickCall = rest.slice(click.index, closeOf(rest, rest.indexOf("(", click.index), "(", ")") + 1);
  assert.match(clickCall, /closeOverlay\(/);
  assert.match(clickCall, /hc\(\s*\[\s*"kill"/);
  assert.equal(body.match(/stop_propagation/g).length, 1, "only the x stops presses, so the bar drags the window");
});
