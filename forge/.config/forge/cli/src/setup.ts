import { existsSync, mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import type { Run } from "./append";
import { runChecks } from "./checks";
import { agentPath } from "./env";

// The test runs: the test and typecheck commands of each check repo, run by the program after the code changes.
// No model runs here. The program never installs dependencies: the user installs them by hand.

export interface ExecResult { code: number; out: string }
export interface ExecDeps {
  /** Runs a shell command in cwd and returns its exit code and output. */
  exec: (command: string, cwd: string) => ExecResult;
}
export interface TestResult { repo: string; kind: "test" | "typecheck"; command: string; code: number; out: string }

const TEST_LIMIT_MS = 15 * 60 * 1000;

/**
 * The environment of a command that the program runs itself: a copy of the program's own environment, agent variables
 * included. PATH is the agent PATH (env.ts): the driver starts with no user shell, so its own PATH has no nvm, pyenv, or goenv.
 */
export function programEnv(): NodeJS.ProcessEnv {
  return { ...process.env, PATH: agentPath() };
}

/** The default exec: `sh -c` with a 15 minute limit, in programEnv. A run over the limit counts as a failure. */
export function defaultExec(command: string, cwd: string): ExecResult {
  const r = spawnSync("sh", ["-c", command], { cwd, encoding: "utf8", env: programEnv(), timeout: TEST_LIMIT_MS, maxBuffer: 64 * 1024 * 1024 });
  return { code: r.status ?? 1, out: `${r.stdout ?? ""}${r.stderr ?? ""}` };
}

/**
 * Runs the test and typecheck commands of each check repo of the run, each in its folder (`testDir`, `typecheckDir`,
 * under the worktree). Saves each output in outDir as `<repo>-<kind>.txt`, and writes outFile: a JSON list of
 * { repo, kind, command, code, out }. A missing command gives no entry.
 */
export function runTests(run: Run, deps: ExecDeps, outFile: string, outDir: string): TestResult[] {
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
