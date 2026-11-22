import { expect, test } from "bun:test";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { loadState } from "../src/append";
import { deny, force, settings, setCap, setCheck, setFixRounds, setModels, setRetryCap, setSetupTries, undeny, unforce } from "../src/config";
import { main } from "../src/main";
import { claudeArgs } from "../src/spawn";
import { currentCycleDir } from "../src/append";
import { add, setup, toExec } from "./helpers";

test("settings: defaults, then project overrides marked as project", () => {
  const env = setup();
  let s = settings(env.repo);
  expect(s.models["grill"]).toEqual({ value: "opus", from: "default" });
  expect(s.models["implement"]).toEqual({ value: "sonnet", from: "default" });
  expect(s.cap).toEqual({ value: 4, from: "default" });
  expect(s.sources.grill.deny).toContain("Bash(git push:*)");
  setModels(env.repo, ["implement=opus", "grill=haiku"]);
  setCap(env.repo, 2);
  s = settings(env.repo);
  expect(s.models["implement"]).toEqual({ value: "opus", from: "project" });
  expect(s.cap).toEqual({ value: 2, from: "project" });
  setModels(env.repo, ["implement=default"]);
  expect(settings(env.repo).models["implement"].from).toBe("default");
  expect(readFileSync(join(env.repo, ".forge", "models.md"), "utf8")).toContain("- grill: haiku");
});

test("deny and undeny: project entries per phase; notes and bad phases refused", () => {
  const env = setup();
  expect(deny(env.repo, "exec", "kubectl delete")).toBe("Bash(kubectl delete:*)");
  deny(env.repo, "exec", "kubectl delete"); // no duplicate
  deny(env.repo, "grill", "claude.ai Sentry");
  let s = settings(env.repo);
  expect(s.project.exec).toEqual(["kubectl delete"]);
  expect(s.sources.exec.deny).toContain("Bash(kubectl delete:*)");
  expect(s.sources.grill.deny).toContain("mcp__claude_ai_Sentry");
  expect(s.sources.grill.deny).not.toContain("Bash(kubectl delete:*)");
  expect(() => deny(env.repo, "exec", "kubectl/helm not allowed")).toThrow(/not a command prefix/);
  expect(() => deny(env.repo, "deploy", "x")).toThrow(/phase must be/);
  undeny(env.repo, "exec", "kubectl delete");
  s = settings(env.repo);
  expect(s.project.exec).toEqual([]);
  expect(s.sources.exec.deny).not.toContain("Bash(kubectl delete:*)");
});

test("bad values are refused", () => {
  const env = setup();
  expect(() => setModels(env.repo, ["nobody=opus"])).toThrow(/unknown role/);
  expect(() => setModels(env.repo, ["implement=gpt"])).toThrow(/opus, sonnet, haiku, or default/);
  expect(() => setCap(env.repo, 9)).toThrow(/1 to 8/);
});

test("limits: each setter takes its range; settings shows the 5 values in force", () => {
  const env = setup();
  expect(settings(env.repo).limits).toEqual({ cap: 4, grillRounds: 3, fixRounds: 2, retryCap: 4, setupTries: 2 });
  setCap(env.repo, 2);
  setFixRounds(env.repo, 0);
  setRetryCap(env.repo, 8);
  setSetupTries(env.repo, 5);
  expect(settings(env.repo).limits).toEqual({ cap: 2, grillRounds: 3, fixRounds: 0, retryCap: 8, setupTries: 5 });
  expect(() => setFixRounds(env.repo, 6)).toThrow("fix-rounds must be 0 to 5");
  expect(() => setFixRounds(env.repo, -1)).toThrow("fix-rounds must be 0 to 5");
  expect(() => setRetryCap(env.repo, 0)).toThrow("retry-cap must be 1 to 8");
  expect(() => setRetryCap(env.repo, 9)).toThrow("retry-cap must be 1 to 8");
  expect(() => setSetupTries(env.repo, 6)).toThrow("setup-tries must be 0 to 5");
  expect(() => setSetupTries(env.repo, 1.5)).toThrow("setup-tries must be 0 to 5");
  expect(settings(env.repo).limits).toEqual({ cap: 2, grillRounds: 3, fixRounds: 0, retryCap: 8, setupTries: 5 });
});

test("the retry cap of a new cycle: the repo setting, or FORGE_RETRY_CAP when it is set", () => {
  const env = setup();
  setRetryCap(env.repo, 6);
  toExec(env.run);
  add(env.run, "phase_done");
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "next" });
  expect(loadState(env.run).state.retryCap).toBe(6);
  toExec(env.run);
  add(env.run, "phase_done");
  process.env.FORGE_RETRY_CAP = "3";
  try {
    add(env.run, "cycle_open", undefined, { start: "grill", slug: "third" });
  } finally {
    delete process.env.FORGE_RETRY_CAP;
  }
  expect(loadState(env.run).state.retryCap).toBe(3);
});

test("fix-rounds, retry-cap, setup-tries: the CLI sets them; an agent's shell is refused", async () => {
  const env = setup();
  expect(await main(["config", "fix-rounds", "3", "--main", env.repo])).toBe(0);
  expect(await main(["config", "retry-cap", "5", "--main", env.repo])).toBe(0);
  expect(await main(["config", "setup-tries", "0", "--main", env.repo])).toBe(0);
  expect(settings(env.repo).limits).toMatchObject({ fixRounds: 3, retryCap: 5, setupTries: 0 });
  process.env.FORGE_NODE = "drive-1";
  try {
    expect(await main(["config", "fix-rounds", "1", "--main", env.repo])).toBe(1);
    expect(await main(["config", "retry-cap", "1", "--main", env.repo])).toBe(1);
    expect(await main(["config", "setup-tries", "1", "--main", env.repo])).toBe(1);
  } finally {
    delete process.env.FORGE_NODE;
  }
  expect(settings(env.repo).limits).toMatchObject({ fixRounds: 3, retryCap: 5, setupTries: 0 });
});

test("the project cap applies from the next cycle", () => {
  const env = setup({ cap: 4 });
  setCap(env.repo, 2);
  expect(loadState(env.run).state.cap).toBe(4); // this cycle keeps its cap
  toExec(env.run);
  add(env.run, "phase_done");
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "next" });
  expect(loadState(env.run).state.cap).toBe(2);
});

test("force (Lift for this repo): lifts the floor rule for this repo and phase only; never-lift rules refused; force push stays denied", () => {
  const env = setup();
  const run = env.run;
  expect(() => force(env.repo, "exec", "bash", "pnpm lint")).toThrow("nothing to lift");
  const f = force(env.repo, "exec", "bash", "git push");
  expect(f).toEqual({ key: "bash", value: "git push", rule: "Bash(git push:*)", lifts: ["Bash(git push:*)"] });
  const s = settings(env.repo);
  expect(s.sources.exec.deny).not.toContain("Bash(git push:*)");
  expect(s.sources.grill.deny).toContain("Bash(git push:*)");
  expect(s.sources.exec.forced).toHaveLength(1);

  const { args } = claudeArgs(run, "exec", "implement", "u1", currentCycleDir(run));
  const denied = args.slice(args.indexOf("--disallowedTools") + 1, args.indexOf("--add-dir"));
  expect(denied).not.toContain("Bash(git push:*)");
  expect(denied).toContain("Bash(git push --force:*)");
  const settingsFile = JSON.parse(readFileSync(args[args.indexOf("--settings") + 1], "utf8"));
  expect(settingsFile.permissions.deny).not.toContain("Bash(git push:*)");
  // Another phase still has the full floor.
  const grill = claudeArgs(run, "grill", "find-proof", "f1", currentCycleDir(run)).args;
  expect(grill.slice(grill.indexOf("--disallowedTools") + 1)).toContain("Bash(git push:*)");

  expect(() => force(env.repo, "exec", "tools", "Edit(~/.claude/**)")).toThrow("never lift");
  unforce(env.repo, "exec", "bash", "git push");
  expect(settings(env.repo).sources.exec.deny).toContain("Bash(git push:*)");
});

/** main() with its console output hidden. */
const quietMain = async (argv: string[]) => {
  const log = console.log, err = console.error;
  console.log = console.error = () => {};
  try { return await main(argv); } finally { console.log = log; console.error = err; }
};

test("forge config: an agent's shell cannot change a setting; a read still works", async () => {
  const env = setup();
  const was = process.env.FORGE_NODE;
  process.env.FORGE_NODE = "impl-01-a";
  try {
    expect(await quietMain(["config", "force", "exec", "bash", "git push", "--main", env.repo])).toBe(1);
    expect(await quietMain(["config", "grill", "me", "--main", env.repo])).toBe(1);
    expect(settings(env.repo).sources.exec.forced).toEqual([]);
    expect(settings(env.repo).grill.value).toBe("auto");
    expect(await quietMain(["config", "sources-file", "--main", env.repo])).toBe(1);
    expect(await quietMain(["settings", "--main", env.repo])).toBe(0);
  } finally {
    if (was === undefined) delete process.env.FORGE_NODE;
    else process.env.FORGE_NODE = was;
  }
});

test("forge config: without FORGE_NODE the user's changes still work", async () => {
  const env = setup();
  const was = process.env.FORGE_NODE;
  delete process.env.FORGE_NODE;
  try {
    expect(await quietMain(["config", "grill", "me", "--main", env.repo])).toBe(0);
    expect(settings(env.repo).grill.value).toBe("me");
    expect(await quietMain(["config", "force", "exec", "bash", "git push", "--main", env.repo])).toBe(0);
    expect(settings(env.repo).sources.exec.forced).toHaveLength(1);
  } finally {
    if (was !== undefined) process.env.FORGE_NODE = was;
  }
});

test("setCap: 0, -1, and 1.5 are refused", () => {
  const env = setup();
  for (const n of [0, -1, 1.5]) expect(() => setCap(env.repo, n)).toThrow(/1 to 8/);
});

test("FORGE_CAP: only a whole number from 1 to 8 is used; anything else gives the repo cap, else 4", async () => {
  const env = setup();
  const was = process.env.FORGE_CAP;
  const cwd = process.cwd();
  try {
    for (const bad of ["0", "-1", "9", "1.5", "abc"]) {
      process.env.FORGE_CAP = bad;
      expect(settings(env.repo).cap).toEqual({ value: 4, from: "default" });
    }
    process.env.FORGE_CAP = "3";
    expect(settings(env.repo).cap).toEqual({ value: 3, from: "default" });
    // A new run takes the same value: init reads FORGE_CAP in main.
    const values: [string, string, number][] = [["0", "capa", 4], ["abc", "capb", 4], ["3", "capc", 3]];
    for (const [value, name, want] of values) {
      process.env.FORGE_CAP = value;
      const ctx = join(env.root, `${name}.md`);
      writeFileSync(ctx, "---\nbranch: none\n---\nCap check.\n");
      process.chdir(env.repo);
      expect(await quietMain(["init", ctx])).toBe(0);
      const run = { dir: join(env.repo, ".forge", "tickets", `local-${name}`), ticket: `local-${name}`, main: env.repo, worktree: env.repo };
      expect(loadState(run).state.cap).toBe(want);
    }
  } finally {
    process.chdir(cwd);
    if (was === undefined) delete process.env.FORGE_CAP;
    else process.env.FORGE_CAP = was;
  }
});

test("FORGE_RETRY_CAP: the same check as FORGE_CAP; a value that is not 1 to 8 gives the repo setting", () => {
  const env = setup();
  setRetryCap(env.repo, 6);
  const was = process.env.FORGE_RETRY_CAP;
  try {
    for (const bad of ["0", "9", "abc", ""]) {
      process.env.FORGE_RETRY_CAP = bad;
      expect(settings(env.repo).limits.retryCap).toBe(6);
    }
    process.env.FORGE_RETRY_CAP = "3";
    expect(settings(env.repo).limits.retryCap).toBe(3);
    process.env.FORGE_RETRY_CAP = "abc";
    toExec(env.run);
    add(env.run, "phase_done");
    add(env.run, "cycle_open", undefined, { start: "grill", slug: "bad-env" });
    expect(loadState(env.run).state.retryCap).toBe(6);
  } finally {
    if (was === undefined) delete process.env.FORGE_RETRY_CAP;
    else process.env.FORGE_RETRY_CAP = was;
  }
});

test("limits.cap shows the FORGE_CAP value in force when it is valid, else the repo cap", () => {
  const env = setup();
  setCap(env.repo, 2);
  const was = process.env.FORGE_CAP;
  try {
    process.env.FORGE_CAP = "3";
    expect(settings(env.repo).limits.cap).toBe(3);
    process.env.FORGE_CAP = "9";
    expect(settings(env.repo).limits.cap).toBe(2);
  } finally {
    if (was === undefined) delete process.env.FORGE_CAP;
    else process.env.FORGE_CAP = was;
  }
});

test("forge config: a value must be a plain decimal integer; 0x3, 2.5, 1e1, and an empty value are refused", async () => {
  const env = setup();
  const before = settings(env.repo).limits;
  expect(await quietMain(["config", "retry-cap", "0x3", "--main", env.repo])).toBe(1);
  expect(await quietMain(["config", "retry-cap", "", "--main", env.repo])).toBe(1);
  expect(await quietMain(["config", "fix-rounds", "2.5", "--main", env.repo])).toBe(1);
  expect(await quietMain(["config", "grill-rounds", "1e1", "--main", env.repo])).toBe(1);
  expect(await quietMain(["config", "setup-tries", "0x1", "--main", env.repo])).toBe(1);
  expect(await quietMain(["config", "cap", "", "--main", env.repo])).toBe(1);
  expect(settings(env.repo).limits).toEqual(before);
  expect(await quietMain(["config", "grill-rounds", "7", "--main", env.repo])).toBe(0);
  expect(settings(env.repo).limits.grillRounds).toBe(7);
});

test("check commands: a test command with its folder, a typecheck command at the root; --dir with .. is refused; --clear removes", async () => {
  const env = setup();
  mkdirSync(join(env.repo, "app"));
  expect(await quietMain(["config", "test", "pnpm test", "--dir", "app", "--main", env.repo])).toBe(0);
  expect(() => setCheck(env.repo, "test", "pnpm test", "nope")).toThrow("the folder nope does not exist");
  expect(settings(env.repo).test).toEqual({ value: { command: "pnpm test", dir: "app" }, from: "project" });
  expect(await quietMain(["config", "typecheck", "tsc --noEmit", "--main", env.repo])).toBe(0);
  expect(settings(env.repo).typecheck).toEqual({ value: { command: "tsc --noEmit", dir: "." }, from: "project" });
  expect(await quietMain(["config", "test", "pnpm test", "--dir", "../other", "--main", env.repo])).toBe(1);
  expect(await quietMain(["config", "test", "pnpm test", "--dir", "/abs", "--main", env.repo])).toBe(1);
  expect(await quietMain(["config", "test", "echo $(whoami)", "--main", env.repo])).toBe(1);
  expect(settings(env.repo).test.value).toEqual({ command: "pnpm test", dir: "app" });
  expect(await quietMain(["config", "test", "--clear", "--main", env.repo])).toBe(0);
  expect(settings(env.repo).test).toEqual({ value: null, from: "default" });
  // The API refuses the same folders, with the reason.
  expect(() => setCheck(env.repo, "test", "pnpm test", "a/../../b")).toThrow("--dir must be a folder inside the worktree");
});

test("check commands: an agent's shell cannot set them", async () => {
  const env = setup();
  process.env.FORGE_NODE = "impl-01-a";
  try {
    expect(await quietMain(["config", "test", "pnpm test", "--main", env.repo])).toBe(1);
    expect(await quietMain(["config", "typecheck", "--clear", "--main", env.repo])).toBe(1);
  } finally {
    delete process.env.FORGE_NODE;
  }
  expect(settings(env.repo).test.value).toBeNull();
});
