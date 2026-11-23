import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import type { Run } from "./append";
import { runChecks } from "./checks";
import { agentPath } from "./env";
import { codeWorktrees } from "./repos";

// Setup: the install and the test baseline. It runs once per worktree before any agent works. No model runs here.

export interface ExecResult { code: number; out: string }

export interface SetupDeps {
  /** Runs a shell command in cwd and returns its exit code and output. */
  exec: (command: string, cwd: string) => ExecResult;
  /** The project setting `setup` from `<main>/.forge/config.json`, or null. The caller reads it and passes it in. */
  projectSetup?: string | null;
}

export interface SetupState { ok: boolean; command: string | null; tries: number; at: string }
export interface InstallResult { ok: boolean; command: string | null; tail: string }
export interface TestResult { repo: string; kind: "test" | "typecheck"; command: string; code: number; out: string }

const INSTALL_LIMIT_MS = 15 * 60 * 1000;
const TAIL_LINES = 20;

/**
 * The environment of a command that the program runs itself: a copy of the program's own environment, agent variables
 * included. PATH is the agent PATH (env.ts): the driver starts with no user shell, so its own PATH has no nvm, pyenv, or goenv.
 */
export function programEnv(): NodeJS.ProcessEnv {
  return { ...process.env, PATH: agentPath() };
}

/** The default exec: `sh -c` with a 15 minute limit, in programEnv. A run over the limit counts as a failure. */
export function defaultExec(command: string, cwd: string): ExecResult {
  const r = spawnSync("sh", ["-c", command], { cwd, encoding: "utf8", env: programEnv(), timeout: INSTALL_LIMIT_MS, maxBuffer: 64 * 1024 * 1024 });
  return { code: r.status ?? 1, out: `${r.stdout ?? ""}${r.stderr ?? ""}` };
}

/** The install command of one worktree: the project setting first, else the first lockfile rule that matches. */
export function installCommand(worktree: string, projectSetup: string | null): string | null {
  const setting = projectSetup?.trim();
  if (setting) return setting;
  const has = (file: string) => existsSync(join(worktree, file));
  if (has("pnpm-lock.yaml")) return "pnpm install --frozen-lockfile";
  if (has("bun.lock") || has("bun.lockb")) return "bun install --frozen-lockfile";
  if (has("yarn.lock")) return "yarn install --frozen-lockfile";
  if (has("package-lock.json")) return "npm ci";
  if (has("go.mod")) return "go mod download";
  return null;
}

const setupFile = (run: Run) => join(run.dir, "setup.json");

/** The saved setup state of a run, or null when none is saved yet. */
export function readSetup(run: Run): SetupState | null {
  const file = setupFile(run);
  return existsSync(file) ? (JSON.parse(readFileSync(file, "utf8")) as SetupState) : null;
}

export function writeSetup(run: Run, value: SetupState): void {
  writeFileSync(setupFile(run), JSON.stringify(value, null, 2) + "\n");
}

function tailOf(out: string): string {
  return out.trimEnd().split("\n").slice(-TAIL_LINES).join("\n");
}

/**
 * Runs the install in each code worktree of the run. A given command wins over every worktree's own command.
 * Stops at the first failed install. A worktree with no command is skipped.
 */
export function runInstall(run: Run, deps: SetupDeps, command?: string): InstallResult {
  let last: string | null = null;
  for (const worktree of codeWorktrees(run)) {
    const cmd = command ?? installCommand(worktree, deps.projectSetup ?? null);
    if (!cmd) continue;
    last = cmd;
    const r = deps.exec(cmd, worktree);
    if (r.code !== 0) return { ok: false, command: cmd, tail: tailOf(r.out) };
  }
  return { ok: true, command: last, tail: "" };
}

/**
 * Runs the test and typecheck commands of each check repo of the run, each in its folder (`testDir`, `typecheckDir`,
 * under the worktree). Saves each output in outDir as `<repo>-<kind>.txt`, and writes outFile: a JSON list of
 * { repo, kind, command, code, out }. A missing command gives no entry.
 */
export function runTests(run: Run, deps: SetupDeps, outFile: string, outDir: string): TestResult[] {
  mkdirSync(outDir, { recursive: true });
  const list: TestResult[] = [];
  for (const check of runChecks(run)) {
    for (const kind of ["test", "typecheck"] as const) {
      const command = check[kind];
      if (!command) continue;
      const dir = kind === "test" ? check.testDir : check.typecheckDir;
      const folder = join(check.worktree, dir);
      // A folder that is missing in the worktree fails the check with code 1; the command does not run.
      const r: ExecResult = existsSync(folder) ? deps.exec(command, folder) : { code: 1, out: `forge: the folder ${dir} does not exist in ${check.worktree}` };
      const out = join(outDir, `${check.repo}-${kind}.txt`);
      writeFileSync(out, r.out);
      list.push({ repo: check.repo, kind, command, code: r.code, out });
    }
  }
  writeFileSync(outFile, JSON.stringify(list, null, 2) + "\n");
  return list;
}
