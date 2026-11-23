import { expect, test } from "bun:test";
import { mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { agentPath } from "../src/env";
import { setCheck } from "../src/config";
import { defaultExec, runTests, type ExecResult } from "../src/setup";
import { setup } from "./helpers";

/** A fake exec: records each call and answers with the given code and output. */
const fake = (code = 0, out = "") => {
  const calls: [string, string][] = [];
  const exec = (command: string, cwd: string): ExecResult => {
    calls.push([command, cwd]);
    return { code, out };
  };
  return { calls, exec };
};

test("tests: each test and typecheck run gives a list entry, with its output saved", () => {
  const env = setup();
  writeFileSync(join(env.repo, "package.json"), JSON.stringify({ scripts: { test: "vitest run", typecheck: "tsc --noEmit" } }));
  const d = fake(0, "all good");
  const outFile = join(env.root, "tests.json");
  const outDir = join(env.root, "tests");
  const list = runTests(env.run, { exec: d.exec }, outFile, outDir);
  expect(list).toEqual([
    { repo: "repo", kind: "test", command: "npm test", code: 0, out: join(outDir, "repo-test.txt") },
    { repo: "repo", kind: "typecheck", command: "npm run typecheck", code: 0, out: join(outDir, "repo-typecheck.txt") },
  ]);
  expect(JSON.parse(readFileSync(outFile, "utf8"))).toEqual(list);
  expect(readFileSync(list[0].out, "utf8")).toBe("all good");
});

test("tests: the project test command runs in its folder under the worktree", () => {
  const env = setup();
  mkdirSync(join(env.repo, "app"), { recursive: true });
  setCheck(env.repo, "test", "./check.sh", "app");
  const d = fake();
  const list = runTests(env.run, { exec: d.exec }, join(env.root, "tests-app.json"), join(env.root, "tests-app"));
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

test("tests: a repo with no test command gives an empty list", () => {
  const env = setup();
  const d = fake();
  const outFile = join(env.root, "tests.json");
  expect(runTests(env.run, { exec: d.exec }, outFile, join(env.root, "tests"))).toEqual([]);
  expect(d.calls).toHaveLength(0);
  expect(JSON.parse(readFileSync(outFile, "utf8"))).toEqual([]);
});
