import { appendFileSync, copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { basename, join } from "node:path";
import { spawnSync } from "node:child_process";
import { mainCheckout, openFirstCycle, Refused, slugify, type Run } from "./append";
import { register } from "./registry";
import { childRepos, updateMeta } from "./repos";
import { envCap, GRILL_MODES } from "./config";

const herdrBin = () => process.env.FORGE_HERDR ?? "herdr";

/** The grill mode must be one of GRILL_MODES. */
export function checkGrillOption(grill: string) {
  if (!(GRILL_MODES as readonly string[]).includes(grill)) throw new Refused(`--grill must be ${GRILL_MODES.join(" or ")}, not "${grill}"`);
}

/** Record the run's grill mode: "auto" or "me". */
export function setRunOptions(run: Run, grill: string) {
  checkGrillOption(grill);
  updateMeta(run, { grill });
}

/** A run id must fit in 80 characters. */
function checkRunId(id: string): string {
  if (id.length > 80) throw new Refused("the branch name is too long for a run name");
  return id;
}

/** A run id from a branch name: lower case, each run of other characters as one dash, no word cut. */
function runIdOf(branch: string): string {
  const id = branch.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
  if (!id) throw new Refused(`branch "${branch}" gives an empty run id`);
  return checkRunId(id);
}

/** Refuse a start whose run folder exists already. The message names the branch that made that run. */
function checkNoRun(dir: string, ticket: string) {
  const file = join(dir, "run.json");
  if (!existsSync(file)) return;
  let branch = "unknown";
  try {
    branch = JSON.parse(readFileSync(file, "utf8")).branch ?? "none";
  } catch {
    /* a run.json that does not parse: the message names no branch */
  }
  throw new Refused(`forge run ${ticket} exists already, made from branch "${branch}": use forge status, or add a follow-up`);
}

/**
 * The branch named by the front matter: null for `branch: none` or no branch line. A `ticket:` line is refused,
 * and so is a name that git does not accept as a branch name.
 */
function branchOf(fm: Record<string, string>): string | null {
  if (fm.ticket !== undefined) throw new Refused("use branch: <name> in the front matter");
  const name = fm.branch ?? "none";
  if (name === "none") return null;
  if (spawnSync("git", ["check-ref-format", "--branch", name], { encoding: "utf8" }).status !== 0) throw new Refused(`branch "${name}" is not a valid git branch name`);
  return name;
}

/** The `- item` lines under `key:` in the front matter (refs: one URL or path per line). */
export function frontMatterList(text: string, key: string): string[] {
  const m = /^---\n([\s\S]*?)\n---/.exec(text);
  const lines = m?.[1].split("\n") ?? [];
  const at = lines.findIndex((l) => new RegExp(`^${key}:\\s*$`).test(l.trim()));
  if (at < 0) return [];
  const out: string[] = [];
  for (const l of lines.slice(at + 1)) {
    const item = /^\s*-\s+(.+?)\s*$/.exec(l);
    if (!item) break;
    out.push(item[1]);
  }
  return out;
}

/** `key: value` lines between the first two `---` lines. */
export function frontMatter(text: string): Record<string, string> {
  const m = /^---\n([\s\S]*?)\n---/.exec(text);
  const out: Record<string, string> = {};
  for (const line of m?.[1].split("\n") ?? []) {
    const kv = /^([a-z_]+):\s*(.*?)\s*(#.*)?$/.exec(line.trim());
    if (kv) out[kv[1]] = kv[2];
  }
  return out;
}

function git(cwd: string, args: string[]) {
  const r = spawnSync("git", args, { cwd, encoding: "utf8" });
  return { ok: r.status === 0, out: (r.stdout ?? "").trim(), err: (r.stderr ?? "").trim() };
}

function worktreeFor(main: string, branch: string): string | null {
  const list = git(main, ["worktree", "list", "--porcelain"]).out.split("\n\n");
  for (const block of list) {
    const path = /^worktree (.+)$/m.exec(block)?.[1];
    if (path && block.includes(`branch refs/heads/${branch}`)) return path;
  }
  return null;
}

/**
 * The worktree on branch: the one that exists, else a new one from herdr. base: the start point of a new branch
 * (init). Without base (restore), herdr puts the worktree on the branch as it is, so its commits stay.
 * made is true only when this call made the worktree: a worktree that was there already is not forge's.
 */
export function ticketWorktree(main: string, branch: string, base?: string): { path: string; made: boolean } {
  git(main, ["worktree", "prune"]); // forget worktrees whose folder is gone
  const found = worktreeFor(main, branch);
  if (found) return { path: found, made: false };
  const r = spawnSync(herdrBin(), ["worktree", "create", "--cwd", main, "--branch", branch, ...(base ? ["--base", base] : []), "--no-focus", "--json"], { encoding: "utf8", env: process.env });
  if (r.status !== 0) throw new Refused(`herdr worktree create failed: ${(r.stderr || r.stdout || "").trim()}`);
  const path = worktreeFor(main, branch);
  if (!path) throw new Refused(`herdr made no worktree for branch ${branch}`);
  return { path, made: true };
}

function hideForge(main: string) {
  const common = git(main, ["rev-parse", "--path-format=absolute", "--git-common-dir"]).out;
  const exclude = join(common, "info", "exclude");
  mkdirSync(join(common, "info"), { recursive: true });
  const text = existsSync(exclude) ? readFileSync(exclude, "utf8") : "";
  if (!text.split("\n").includes(".forge/")) appendFileSync(exclude, (text && !text.endsWith("\n") ? "\n" : "") + ".forge/\n");
}

/**
 * Workspace mode: cwd is not a git repo but holds repos. The run lives at cwd/.forge/; repos join with
 * forge repo add (or repos: in the context), each in its own worktree.
 */
function initWorkspace(contextFile: string, fm: Record<string, string>, root: string, cap: number): Run {
  const repos = childRepos(root);
  if (!repos.length) throw new Refused(`${root} is not a git repo and holds no git repos. Run git init there, or start forge inside a repo.`);
  const branch = branchOf(fm);
  if (!branch) throw new Refused("a workspace run needs branch: <name> in the front matter");
  const ticket = runIdOf(branch);
  const dir = join(root, ".forge", "tickets", ticket);
  checkNoRun(dir, ticket);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "run.json"), JSON.stringify({ ticket, mode: "workspace", branch, base: null, main: root, worktree: root, repos: [], created: new Date().toISOString() }, null, 2) + "\n");
  const run: Run = { dir, ticket, main: root, worktree: root };
  const { cycleDir } = openFirstCycle(run, cap);
  copyFileSync(contextFile, join(cycleDir, "context.md"));
  register(run, readFileSync(contextFile, "utf8"), null);
  return run;
}

/**
 * Start a run from context.md: worktree for the ticket, .forge/tickets/<ticket>/, cycle 001 at grill.
 * here: run in cwd's checkout as it is (no new worktree); the ticket key still names the run.
 */
export function init(contextFile: string, cwd = process.cwd(), cap = envCap() ?? 4, here = false): Run {
  if (!existsSync(contextFile)) throw new Refused(`context file not found: ${contextFile}`);
  const fm = frontMatter(readFileSync(contextFile, "utf8"));
  if (fm.base?.startsWith("-")) throw new Refused(`base "${fm.base}" starts with -`);
  if (!git(cwd, ["rev-parse", "--git-dir"]).ok) return initWorkspace(contextFile, fm, cwd, cap);
  const main = mainCheckout(cwd);
  const named = branchOf(fm);
  // Every refusal that can come from the name comes before the worktree is made.
  const local = `local-${slugify(basename(contextFile).replace(/\.md$/, "").replace(/^\./, ""))}`;
  const ticket = named ? runIdOf(named) : checkRunId(local);
  const dir = join(main, ".forge", "tickets", ticket);
  checkNoRun(dir, ticket);

  let worktree: string;
  let branch: string | null = null;
  let madeWorktree = false; // true only for a worktree this start makes (see ticketWorktree)
  if (here) {
    worktree = git(cwd, ["rev-parse", "--show-toplevel"]).out || cwd;
    branch = git(worktree, ["rev-parse", "--abbrev-ref", "HEAD"]).out || null;
  } else if (!named) {
    worktree = cwd;
  } else {
    branch = named;
    const made = ticketWorktree(main, named, fm.base ?? "main");
    worktree = made.path;
    madeWorktree = made.made;
  }

  try {
    mkdirSync(dir, { recursive: true });
    hideForge(main);
    writeFileSync(join(dir, "run.json"), JSON.stringify({ ticket, branch, base: fm.base ?? null, main, worktree, madeWorktree, created: new Date().toISOString() }, null, 2) + "\n");
    const run: Run = { dir, ticket, main, worktree };
    const { cycleDir } = openFirstCycle(run, cap);
    copyFileSync(contextFile, join(cycleDir, "context.md"));
    // branch: none runs on the current branch, so record it for the PR lookup.
    register(run, readFileSync(contextFile, "utf8"), branch ?? git(worktree, ["rev-parse", "--abbrev-ref", "HEAD"]).out ?? null);
    return run;
  } catch (e) {
    // A step after the worktree failed: remove the worktree this start made and the run folder, then refuse with the cause.
    if (madeWorktree) git(main, ["worktree", "remove", worktree]);
    rmSync(dir, { recursive: true, force: true });
    throw e;
  }
}
