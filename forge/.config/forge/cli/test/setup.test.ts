import { expect, test } from "bun:test";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { agentPath } from "../src/env";
import { setCheck } from "../src/config";
import { defaultExec, installCommand, readSetup, runInstall, runTests, writeSetup, type ExecResult } from "../src/setup";
import { setup } from "./helpers";

const dirWith = (...files: string[]) => {
  const dir = mkdtempSync(join(tmpdir(), "forge-setup-"));
  for (const f of files) writeFileSync(join(dir, f), "");
  return dir;
};

/** A fake exec: records each call and answers with the given code and output. */
const fake = (code = 0, out = "") => {
  const calls: [string, string][] = [];
  const exec = (command: string, cwd: string): ExecResult => {
    calls.push([command, cwd]);
    return { code, out };
  };
  return { calls, exec };
};

test("install: each lockfile gives its install command", () => {
  const table: [string, string][] = [
    ["pnpm-lock.yaml", "pnpm install --frozen-lockfile"],
    ["bun.lock", "bun install --frozen-lockfile"],
    ["bun.lockb", "bun install --frozen-lockfile"],
    ["yarn.lock", "yarn install --frozen-lockfile"],
    ["package-lock.json", "npm ci"],
    ["go.mod", "go mod download"],
  ];
  for (const [file, cmd] of table) expect(installCommand(dirWith(file), null)).toBe(cmd);
});

test("install: the project setting wins over the lockfile; no lockfile gives null", () => {
  expect(installCommand(dirWith("pnpm-lock.yaml"), "make setup")).toBe("make setup");
  expect(installCommand(dirWith(), null)).toBeNull();
});

test("install: no lockfile runs nothing and is ok", () => {
  const env = setup();
  const d = fake();
  expect(runInstall(env.run, { exec: d.exec })).toEqual({ ok: true, command: null, tail: "" });
  expect(d.calls).toHaveLength(0);
});

test("install: a failed install gives ok false, its command, and the last 20 lines of its output", () => {
  const env = setup();
  writeFileSync(join(env.repo, "pnpm-lock.yaml"), "");
  const out = Array.from({ length: 30 }, (_, i) => `line ${i + 1}`).join("\n");
  const d = fake(1, out);
  const r = runInstall(env.run, { exec: d.exec });
  expect(r.ok).toBe(false);
  expect(r.command).toBe("pnpm install --frozen-lockfile");
  expect(r.tail.split("\n")).toHaveLength(20);
  expect(r.tail.endsWith("line 30")).toBe(true);
});

test("install: the project setting runs; a given command wins over it", () => {
  const env = setup();
  writeFileSync(join(env.repo, "pnpm-lock.yaml"), "");
  const a = fake();
  expect(runInstall(env.run, { exec: a.exec, projectSetup: "make setup" })).toEqual({ ok: true, command: "make setup", tail: "" });
  expect(a.calls[0][0]).toBe("make setup");
  const b = fake();
  expect(runInstall(env.run, { exec: b.exec, projectSetup: "make setup" }, "npm ci")).toEqual({ ok: true, command: "npm ci", tail: "" });
  expect(b.calls[0][0]).toBe("npm ci");
});

test("setup file: nothing saved gives null; a saved state reads back as written", () => {
  const env = setup();
  expect(readSetup(env.run)).toBeNull();
  const state = { ok: true, command: "npm ci", tries: 1, at: "2026-11-22T00:00:00.000Z" };
  writeSetup(env.run, state);
  expect(readSetup(env.run)).toEqual(state);
});

test("baseline: each test and typecheck run gives a list entry, with its output saved", () => {
  const env = setup();
  writeFileSync(join(env.repo, "package.json"), JSON.stringify({ scripts: { test: "vitest run", typecheck: "tsc --noEmit" } }));
  const d = fake(0, "all good");
  const outFile = join(env.root, "baseline.json");
  const outDir = join(env.root, "baseline");
  const list = runTests(env.run, { exec: d.exec }, outFile, outDir);
  expect(list).toEqual([
    { repo: "repo", kind: "test", command: "npm test", code: 0, out: join(outDir, "repo-test.txt") },
    { repo: "repo", kind: "typecheck", command: "npm run typecheck", code: 0, out: join(outDir, "repo-typecheck.txt") },
  ]);
  expect(JSON.parse(readFileSync(outFile, "utf8"))).toEqual(list);
  expect(readFileSync(list[0].out, "utf8")).toBe("all good");
});

test("baseline: the project test command runs in its folder under the worktree", () => {
  const env = setup();
  mkdirSync(join(env.repo, "app"), { recursive: true });
  setCheck(env.repo, "test", "./check.sh", "app");
  const d = fake();
  const list = runTests(env.run, { exec: d.exec }, join(env.root, "baseline-app.json"), join(env.root, "baseline-app"));
  expect(d.calls).toEqual([["./check.sh", join(env.run.worktree, "app")]]);
  expect(list).toHaveLength(1);
  expect(list[0]).toMatchObject({ kind: "test", command: "./check.sh" });
});

test("a check folder that is missing in the worktree gives code 1 with the folder message, and the command does not run", () => {
  const env = setup();
  mkdirSync(join(env.repo, "app"), { recursive: true });
  setCheck(env.repo, "test", "./check.sh", "app");
  rmSync(join(env.repo, "app"), { recursive: true, force: true });
  const d = fake();
  const list = runTests(env.run, { exec: d.exec }, join(env.root, "missing-app.json"), join(env.root, "missing-app"));
  expect(d.calls).toEqual([]);
  expect(list).toHaveLength(1);
  expect(list[0]).toMatchObject({ kind: "test", code: 1 });
  expect(readFileSync(list[0].out, "utf8")).toBe(`forge: the folder app does not exist in ${env.run.worktree}`);
});

test("a command the program runs keeps the agent variables: FORGE_NODE and FORGE_RUN are in its environment", () => {
  const saved = { node: process.env.FORGE_NODE, run: process.env.FORGE_RUN };
  process.env.FORGE_NODE = "impl-01-a";
  process.env.FORGE_RUN = join(tmpdir(), "some-run");
  try {
    const r = defaultExec('echo "node=${FORGE_NODE:-unset} run=${FORGE_RUN:-unset}"', tmpdir());
    expect(r.out.trim()).toBe(`node=impl-01-a run=${process.env.FORGE_RUN}`);
  } finally {
    if (saved.node === undefined) delete process.env.FORGE_NODE;
    else process.env.FORGE_NODE = saved.node;
    if (saved.run === undefined) delete process.env.FORGE_RUN;
    else process.env.FORGE_RUN = saved.run;
  }
});

test("a command of the program runs with the agent PATH, not the PATH the program started with", () => {
  const before = process.env.PATH;
  process.env.PATH = "/usr/bin:/bin";
  try {
    const r = defaultExec('printf %s "$PATH"', tmpdir());
    expect(r.code).toBe(0);
    expect(r.out).toBe(agentPath());
    expect(r.out).not.toBe("/usr/bin:/bin");
  } finally {
    process.env.PATH = before;
  }
});

test("baseline: a repo with no test command gives an empty list", () => {
  const env = setup();
  const d = fake();
  const outFile = join(env.root, "baseline.json");
  expect(runTests(env.run, { exec: d.exec }, outFile, join(env.root, "baseline"))).toEqual([]);
  expect(d.calls).toHaveLength(0);
  expect(JSON.parse(readFileSync(outFile, "utf8"))).toEqual([]);
});
