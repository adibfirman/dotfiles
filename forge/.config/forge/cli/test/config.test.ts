import { expect, test } from "bun:test";
import { readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { loadState } from "../src/append";
import { deny, force, settings, setCap, setModels, undeny, unforce } from "../src/config";
import { main } from "../src/main";
import { claudeArgs } from "../src/spawn";
import { currentCycleDir } from "../src/append";
import { add, setup, toExec } from "./helpers";

test("settings: defaults, then project overrides marked as project", () => {
  const env = setup();
  let s = settings(env.repo);
  expect(s.models["grill-coord"]).toEqual({ value: "opus", from: "default" });
  expect(s.models["unit"]).toEqual({ value: "sonnet", from: "default" });
  expect(s.cap).toEqual({ value: 4, from: "default" });
  expect(s.sources.grill.deny).toContain("Bash(git push:*)");
  setModels(env.repo, ["unit=opus", "grill-coord=haiku"]);
  setCap(env.repo, 2);
  s = settings(env.repo);
  expect(s.models["unit"]).toEqual({ value: "opus", from: "project" });
  expect(s.cap).toEqual({ value: 2, from: "project" });
  setModels(env.repo, ["unit=default"]);
  expect(settings(env.repo).models["unit"].from).toBe("default");
  expect(readFileSync(join(env.repo, ".forge", "models.md"), "utf8")).toContain("- grill-coord: haiku");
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
  expect(() => setModels(env.repo, ["unit=gpt"])).toThrow(/opus, sonnet, haiku, or default/);
  expect(() => setCap(env.repo, 9)).toThrow(/1 to 8/);
});

test("the project cap applies from the next cycle", () => {
  const env = setup({ cap: 4 });
  setCap(env.repo, 2);
  expect(loadState(env.run).state.cap).toBe(4); // this cycle keeps its cap
  toExec(env.run);
  add(env.run, "phase_done");
  add(env.run, "cycle_open", undefined, { start: "exec", slug: "next" });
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

  const { args } = claudeArgs(run, "exec", "unit", "u1", currentCycleDir(run));
  const denied = args.slice(args.indexOf("--disallowedTools") + 1, args.indexOf("--add-dir"));
  expect(denied).not.toContain("Bash(git push:*)");
  expect(denied).toContain("Bash(git push --force:*)");
  const settingsFile = JSON.parse(readFileSync(args[args.indexOf("--settings") + 1], "utf8"));
  expect(settingsFile.permissions.deny).not.toContain("Bash(git push:*)");
  // Another phase still has the full floor.
  const grill = claudeArgs(run, "grill", "fact-finder", "f1", currentCycleDir(run)).args;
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
  process.env.FORGE_NODE = "exec-coord-1";
  try {
    expect(await quietMain(["config", "force", "exec", "bash", "git push", "--main", env.repo])).toBe(1);
    expect(await quietMain(["config", "coord", "program", "--main", env.repo])).toBe(1);
    expect(settings(env.repo).sources.exec.forced).toEqual([]);
    expect(settings(env.repo).coord.value).toBe("agent");
    expect(await quietMain(["config", "sources-file", "--main", env.repo])).toBe(0);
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
    expect(await quietMain(["config", "coord", "program", "--main", env.repo])).toBe(0);
    expect(settings(env.repo).coord.value).toBe("program");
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
      writeFileSync(ctx, "---\nticket: none\n---\nCap check.\n");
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
