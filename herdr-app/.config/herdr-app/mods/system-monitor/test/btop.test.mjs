import test, { after } from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import {
  chmodSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
  existsSync,
} from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  LABEL,
  SCRIPT,
  barTitle,
  btopRunArgs,
  isOld,
  isOrphan,
} from "../btop.js";

const temps = [];
after(() => {
  for (const d of temps) rmSync(d, { recursive: true, force: true });
});

function setup() {
  const home = mkdtempSync(join(tmpdir(), "btop-test-"));
  temps.push(home);
  const bin = join(home, "fakebin");
  mkdirSync(bin);
  const fake = join(bin, "btop");
  writeFileSync(fake, '#!/bin/sh\necho ran >&2\nfor a in "$@"; do printf "%s\\n" "$a"; done\n');
  chmodSync(fake, 0o755);
  return { home, bin };
}

function runScript(home, bin, metric, sort) {
  const r = spawnSync("sh", ["-c", SCRIPT, "sh", metric, sort], {
    env: { HOME: home, PATH: `${bin}:/usr/bin:/bin` },
    encoding: "utf8",
  });
  return { args: r.stdout.split("\n").filter(Boolean), r };
}

function count(text, line) {
  return text.split("\n").filter((l) => l === line).length;
}

test("btopRunArgs builds the hc run array", () => {
  assert.equal(LABEL, "system-monitor=btop");
  const a = btopRunArgs("cpu", "/tmp/home-x");
  assert.deepEqual(a.slice(0, 3), ["run", "--bg", "--json"]);
  for (const f of ["--no-notify", "--no-parent", "--rm"]) assert.ok(a.includes(f));
  assert.equal(a[a.indexOf("--label") + 1], LABEL);
  assert.equal(a[a.indexOf("--cwd") + 1], "/tmp/home-x");
  const d = a.indexOf("--");
  assert.deepEqual(a.slice(d, d + 3), ["--", "sh", "-c"]);
  assert.ok(!a.includes(undefined));
  assert.ok(!a.includes("--keep"));
  assert.ok(!a.some((x) => /herdr\.(space|tab)/.test(String(x)) && x !== SCRIPT));
  assert.deepEqual(a.slice(-2), ["cpu", "cpu lazy"]);
  assert.deepEqual(btopRunArgs("mem", "/h").slice(-2), ["mem", "memory"]);
});

test("script writes a config copy and passes it to btop", () => {
  const { home, bin } = setup();
  const userDir = join(home, ".config", "btop");
  mkdirSync(userDir, { recursive: true });
  const user = join(userDir, "btop.conf");
  const body =
    'shown_boxes = "cpu mem net proc"\nproc_sorting = "memory"\nsave_config_on_exit = true\ntheme = "x"\n';
  writeFileSync(user, body);
  const { args } = runScript(home, bin, "cpu", "cpu lazy");
  const conf = join(home, ".cache", "herdr-app", "btop-cpu.conf");
  assert.deepEqual(args, ["-c", conf]);
  const copy = readFileSync(conf, "utf8");
  assert.equal(count(copy, 'theme = "x"'), 1);
  assert.equal(count(copy, 'shown_boxes = "proc"'), 1);
  assert.equal(count(copy, 'proc_sorting = "cpu lazy"'), 1);
  assert.equal(count(copy, "save_config_on_exit = false"), 1);
  assert.equal(copy.split("\n").filter((l) => /^(shown_boxes|proc_sorting|save_config_on_exit)/.test(l)).length, 3);
  assert.equal(readFileSync(user, "utf8"), body);
});

test("script handles a missing user config and an unwritable cache", () => {
  const a = setup();
  const { args } = runScript(a.home, a.bin, "mem", "memory");
  const conf = join(a.home, ".cache", "herdr-app", "btop-mem.conf");
  assert.deepEqual(args, ["-c", conf]);
  assert.equal(
    readFileSync(conf, "utf8"),
    'shown_boxes = "proc"\nproc_sorting = "memory"\nsave_config_on_exit = false\n',
  );

  const b = setup();
  writeFileSync(join(b.home, ".cache"), "not a dir");
  const out = runScript(b.home, b.bin, "cpu", "cpu lazy");
  assert.deepEqual(out.args, []);
  assert.ok(out.r.stderr.endsWith("ran\n"));
  assert.ok(!existsSync(join(b.home, ".cache", "herdr-app")));
});

test("barTitle", () => {
  assert.equal(barTitle("cpu"), "Processes by CPU");
  assert.equal(barTitle("mem"), "Processes by memory");
});

test("isOld and isOrphan", () => {
  assert.equal(isOld({ created_ms: 99 }, 100), true);
  for (const t of [{ created_ms: 100 }, { created_ms: 101 }, {}, null, { created_ms: "99" }]) {
    assert.equal(isOld(t, 100), false);
  }
  const L = { "system-monitor": "btop" };
  assert.equal(isOrphan({ created_ms: 99, labels: L }, 100), true);
  for (const t of [
    { created_ms: 99 },
    { created_ms: 99, labels: {} },
    { created_ms: 99, labels: { "system-monitor": "top" } },
    { created_ms: 99, labels: { other: "btop" } },
    { created_ms: 100, labels: L },
    null,
  ]) {
    assert.equal(isOrphan(t, 100), false);
  }
});
