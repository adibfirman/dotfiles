import { existsSync, mkdirSync, readFileSync, realpathSync, writeFileSync } from "node:fs";
import { createHash } from "node:crypto";
import { homedir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { appendEvent, loadState, readLines, Refused, withLock, type Run } from "./append";
import { startBlock } from "./events";
import { refsIndexPath } from "./refs";
import { codeWorktrees, isWorkspace, repoWorktree } from "./repos";
import { deniedBy, denyFloor, denyRules, effectiveDeny, expandPath, forgeHome, mergeSources, modelFor, ruleOf, scriptDenies, withWrappers } from "./sources";
import { projectForced } from "./config";
import { agentPath } from "./env";
import { lessonsFile } from "./checks";

const hcBin = () => process.env.FORGE_HC ?? "hc";
/** Not a node: the driver (forge drive, a program) and the route agent (one follow-up). Started by forge coord and forge followup. */
export const isCoordinator = (role: string) => role === "drive" || role === "route";

/** The roles that load MCP servers and claude.ai connectors: they look things up. Every other agent starts with none. */
export const MCP_ROLES: readonly string[] = ["find-proof", "implement"];

/**
 * Tools no forge agent has. An agent starts with the user's own claude config, whose rules say to delegate to
 * subagents and to ask the user. In a forge run nobody answers a question, and only forge starts agents.
 * The role brief may start read-only search subagents, so it keeps Agent and Task.
 */
export const FORGE_MODE_DENY: readonly string[] = ["Agent", "Task", "AskUserQuestion"];

function read(file: string): string {
  return existsSync(file) ? readFileSync(file, "utf8") : "";
}

export function hc(args: string[]) {
  const r = spawnSync(hcBin(), args, { encoding: "utf8", env: process.env });
  return { code: r.status ?? 1, out: (r.stdout ?? "").trim(), err: (r.stderr ?? "").trim() };
}

/** hc names: 1-32 of a-z 0-9 - _, unique among live terminals. */
export function terminalName(ticket: string, cycle: number, id: string, gen: number): string {
  const full = `f-${ticket}-${cycle}-${id}-g${gen}`.toLowerCase().replace(/[^a-z0-9_-]+/g, "-");
  if (full.length <= 32) return full;
  return `${full.slice(0, 23)}-${createHash("sha256").update(full).digest("hex").slice(0, 8)}`;
}

const abs = (p: string) => `//${p.replace(/^\//, "")}`;

/** The role prompt: roles/_common.md, then roles/<role>.md. */
function promptFile(home: string, role: string, spawnDir: string, id: string): string {
  const roleFile = join(home, "roles", `${role}.md`);
  if (!existsSync(roleFile)) throw new Refused(`no role prompt: ${roleFile}`);
  const parts = [join(home, "roles", "_common.md"), roleFile];
  const file = join(spawnDir, `${id}-prompt.md`);
  writeFileSync(file, parts.filter(existsSync).map((p) => readFileSync(p, "utf8").trim()).join("\n\n---\n\n") + "\n");
  return file;
}

export interface ClaudeCommand { args: string[]; model: string; mcpConfig: string; outDir: string; dirs: string[] }

/**
 * The deny rules an agent of this role and phase gets in this folder (no files written). Agents run in bypass
 * mode: everything not denied runs. Deny = the floor minus what this repo lifted for the phase (never NEVER_LIFT),
 * plus HARD_DENY, the scripts that reach outside in the run's root and in the node's folder, and the `- deny:` entries of the SOURCES layers.
 * Each Bash rule also covers the same command behind rtk (withWrappers).
 */
export function toolRules(run: Run, phase: string, role: string, cwd = run.worktree) {
  const home = forgeHome();
  const sections = [phase, "all", ...(isCoordinator(role) ? ["coordinator"] : []), role];
  const src = mergeSources([read(join(home, "SOURCES.md")), read(join(run.main, ".forge", "SOURCES.md"))], sections);
  const forced = projectForced(run.main, phase);
  const floor = effectiveDeny(denyFloor(join(home, "deny-floor.json")), forced.flatMap((f) => f.lifts));
  const deny = withWrappers([...new Set([...floor, ...scriptDenies(run.worktree), ...scriptDenies(cwd), ...denyRules(src)])]);
  return { deny, src };
}

/** The roles that run git or the repo's checks: in a workspace run they need a repo worktree. */
const CODE_ROLES: readonly string[] = ["implement", "commit", "check"];

/**
 * The folder a node works in, and whose deny rules apply: its repo's worktree when it names a repo; else, in a
 * workspace run, for a code role (implement, commit, check) with exactly one code worktree, that worktree; else the
 * run's own worktree (the workspace root for the other roles, which need no repo).
 */
export function nodeWorktree(run: Run, role: string, repo: string | undefined): string {
  const named = repoWorktree(run, repo);
  if (named) return named;
  if (isWorkspace(run) && CODE_ROLES.includes(role)) {
    const repos = codeWorktrees(run);
    if (repos.length === 1) return repos[0];
  }
  return run.worktree;
}

/**
 * Whether a node's agent may run one shell command now: true unless a deny rule covers it. A coordinator checks
 * this before it treats a "needs <tool>" node as blocked (the user may have lifted the rule since).
 */
export function allowedFor(run: Run, nodeId: string, command: string) {
  const { state } = loadState(run);
  const node = state.nodes.get(nodeId);
  if (!node) throw new Refused(`unknown node ${nodeId}`);
  const role = node.role ?? "implement";
  const cwd = nodeWorktree(run, role, node.repo);
  const { deny } = toolRules(run, node.phase, role, cwd);
  const cmd = command.trim().replace(/\s+/g, " ");
  const denied = deny.find((d) => deniedBy(ruleOf(cmd), [d]));
  return { node: nodeId, command: cmd, allowed: !denied, ...(denied ? { deniedBy: denied } : {}) };
}

/** Every MCP server in ~/.claude/mcp-servers.json: the MCP_ROLES agents load all of them (and the claude.ai connectors). */
function mcpRegistry(): Record<string, unknown> {
  const file = process.env.FORGE_MCP_REGISTRY ?? join(homedir(), ".claude", "mcp-servers.json");
  return existsSync(file) ? JSON.parse(readFileSync(file, "utf8")).mcpServers ?? {} : {};
}

export function claudeArgs(run: Run, phase: string, role: string, id: string, cycleDir: string, cwd = run.worktree): ClaudeCommand {
  const home = forgeHome();
  const spawnDir = join(cycleDir, ".spawn");
  mkdirSync(spawnDir, { recursive: true });
  const prompt = promptFile(home, role, spawnDir, id);
  const { deny: rules, src } = toolRules(run, phase, role, cwd);

  const outDir = isCoordinator(role) ? cycleDir : join(cycleDir, phase);
  mkdirSync(outDir, { recursive: true });
  const stateDeny = ["**/events.jsonl", "**/queue.jsonl", "run.json", "HEAD"].map((f) => `Edit(${abs(join(run.dir, f))})`);
  stateDeny.push(`Edit(${abs(join(run.dir, "setup.json"))})`, `Edit(${abs(join(run.main, ".forge", "config.json"))})`);
  const modeDeny = role === "brief" ? FORGE_MODE_DENY.filter((t) => t !== "Agent" && t !== "Task") : FORGE_MODE_DENY;
  const deny = [...rules, ...stateDeny, ...modeDeny];

  // MCP_ROLES run without --strict-mcp-config, so the claude.ai connectors load too; the floor denies the ones
  // that post or write. Every other role gets an empty config and --strict-mcp-config: no server, no connector.
  const withMcp = MCP_ROLES.includes(role);
  const mcpConfig = join(spawnDir, `${id}-mcp.json`);
  writeFileSync(mcpConfig, JSON.stringify({ mcpServers: withMcp ? mcpRegistry() : {} }, null, 2) + "\n");

  const dirs = [...new Set([run.dir, outDir, ...[...src.read, ...src.write].map((p) => expandPath(p, cwd))])].filter((d) => d !== cwd);
  const model = modelFor(role, [read(join(home, "models.md")), read(join(run.main, ".forge", "models.md"))]);

  const settings = join(spawnDir, `${id}-settings.json`);
  const path = agentPath();
  writeFileSync(settings, JSON.stringify({
    permissions: { deny, defaultMode: "bypassPermissions" },
    skipDangerousModePermissionPrompt: true,
    enableAllProjectMcpServers: withMcp,
    attribution: { commit: "", pr: "" }, includeCoAuthoredBy: false,
    env: { FORGE_RUN: run.dir, FORGE_NODE: id, PATH: path },
  }, null, 2) + "\n");

  // --setting-sources user: the user's own settings, hooks, skills, and CLAUDE.md load, as in their normal claude.
  // The role prompt has the line "FORGE MODE: on" (roles/_common.md); ~/.claude/instructions/forge-mode.md says which user rules are off.
  const args = [
    "--setting-sources", "user",
    "--mcp-config", mcpConfig, ...(withMcp ? [] : ["--strict-mcp-config"]),
    "--disallowedTools", ...deny,
    "--add-dir", ...dirs,
    "--permission-mode", "bypassPermissions",
    "--settings", settings,
    "--append-system-prompt-file", prompt,
    "--model", model,
  ];
  return { args, model, mcpConfig, outDir, dirs };
}

export interface TrustResult { trusted: boolean; stuck: boolean; screen: string }

// The start dialogs (their buttons), to tell "a dialog is still open" from "claude is still loading".
const DIALOG = /No, exit|Yes, add it|Yes, I trust this folder|Yes, I accept|Allow external CLAUDE\.md file imports/;

const realOf = (p: string) => {
  try {
    return realpathSync(p);
  } catch {
    return p;
  }
};

/** After keys, wait up to 3 s for the screen to change, so one dialog never gets two answers. */
function waitChange(terminal: string, before: string) {
  const until = Date.now() + 3_000;
  while (Date.now() < until) {
    if (hc(["read", "--lines", "0", terminal]).out !== before) return;
    Bun.sleepSync(200);
  }
}

/**
 * Claude asks at start: to trust a new folder ("Yes, I trust this folder"), to add each untrusted --add-dir
 * folder ("Adding a new directory", Claude Code 2.1.326+), and to accept bypass mode. The folder dialogs
 * default to "No, exit". forge answers yes (down, enter) for the worktree it made and for the folders it passed
 * in --add-dir (dirs), never for another folder. Waits up to FORGE_TRUST_WAIT_MS (default 20 s) for claude's
 * prompt. stuck: a dialog is still open (a folder forge did not pass, or the time ran out on one).
 */
export function acceptTrust(terminal: string, dirs: string[] = []): TrustResult {
  const allowed = new Set(dirs.map(realOf));
  const until = Date.now() + Number(process.env.FORGE_TRUST_WAIT_MS ?? 20_000);
  let trusted = false;
  let screen = "";
  const answer = (keys: string[]) => {
    hc(["keys", terminal, ...keys]);
    waitChange(terminal, screen);
  };
  while (Date.now() < until) {
    screen = hc(["read", "--lines", "0", terminal]).out;
    const added = /Adding a new directory:\s*\n\s*([^\n]+?)\s*\n/.exec(screen);
    if (added) {
      if (!allowed.has(realOf(added[1]))) return { trusted, stuck: true, screen };
      answer(["down", "enter"]);
      continue;
    }
    if (/Yes, I trust this folder/.test(screen)) {
      answer(["down", "enter"]);
      trusted = true;
      continue;
    }
    // Bypass mode asks once to accept it when the setting that skips the question is not loaded: "Yes, I accept".
    if (/Yes, I accept/.test(screen)) {
      answer(["down", "enter"]);
      continue;
    }
    // A project CLAUDE.md that imports outside files asks first; its default ("No, disable external imports") is the safe answer.
    if (/Allow external CLAUDE\.md file imports/.test(screen)) {
      answer(["enter"]);
      continue;
    }
    if (/^\s*❯ \s*$/m.test(screen) || /esc to interrupt|⏺/.test(screen)) return { trusted, stuck: false, screen };
    Bun.sleepSync(500);
  }
  return { trusted, stuck: DIALOG.test(screen), screen };
}

export interface Launched { terminal: string; name: string; model: string; trusted: boolean; stuck: boolean; recovered: boolean }

/** Run claude in a new hc terminal. Writes .spawn/<id>.json with the address. */
export function launch(run: Run, opts: { role: string; id: string; name: string; phase: string; cycle: number; cycleDir: string; task: string; label: string; cwd?: string; onFail?: (sig: string, detail: string) => void }): Launched {
  const cwd = opts.cwd ?? run.worktree;
  const { args, model, dirs } = claudeArgs(run, opts.phase, opts.role, opts.id, opts.cycleDir, cwd);
  // A coordinator outlives whoever started it, and its end types no note into that terminal (the Agents list
  // finds forge terminals by their forge= label, and forge-runs posts its own notifications). A node stays a
  // child of its coordinator, which hears from it.
  const r = hc([
    "run", "--bg", "--json", "--name", opts.name, "--cwd", cwd, "--label", `forge=${opts.label}`,
    ...(isCoordinator(opts.role) ? ["--outlive-parent", "--no-notify"] : []),
    "claude", ...args, opts.task,
  ]);
  if (r.code !== 0) {
    opts.onFail?.("spawn: hc run failed", (r.err || r.out).slice(0, 500));
    throw new Refused(`hc run failed for ${opts.id}: ${r.err || r.out}`);
  }
  let info: Record<string, any> = {};
  try {
    info = JSON.parse(r.out);
  } catch {
    /* hc printed text: keep the name as the address */
  }
  const terminal = String(info.id ?? info.terminal ?? info.address ?? opts.name);
  const { trusted, stuck, screen } = acceptTrust(terminal, dirs);
  // A dialog forge did not answer: the agent cannot start. Fail the node, so its coordinator sees it.
  if (stuck) opts.onFail?.("spawn: dialog not answered", screen.slice(-500));
  let recovered = false;
  if (!stuck && info.first_message?.sent === false) {
    // hc manual: read first; send again only when the task did not arrive.
    if (!hc(["read", "--lines", "80", terminal]).out.includes(opts.task.slice(0, 40))) recovered = hc(["send", terminal, opts.task]).code === 0;
  }
  writeFileSync(join(opts.cycleDir, ".spawn", `${opts.id}.json`), JSON.stringify({ role: opts.role, name: opts.name, terminal, model, hc: info, trusted, stuck, recovered }, null, 2) + "\n");
  return { terminal, name: opts.name, model, trusted, stuck, recovered };
}

/** Run a forge command in a new hc terminal, as a coordinator: it outlives its parent and sends no note. Writes .spawn/<id>.json like launch. */
export function launchProgram(run: Run, opts: { role: string; id: string; name: string; cycleDir: string; label: string; argv: string[] }): Launched {
  // hc run has no environment option, so /usr/bin/env sets FORGE_NODE: the program's forge commands then run as an agent's shell.
  const program = [process.execPath, join(import.meta.dir, "main.ts"), ...opts.argv, "--run", run.dir];
  const r = hc([
    "run", "--bg", "--json", "--name", opts.name, "--cwd", run.worktree, "--label", `forge=${opts.label}`,
    "--outlive-parent", "--no-notify",
    "/usr/bin/env", `FORGE_NODE=${opts.id}`, ...program,
  ]);
  if (r.code !== 0) throw new Refused(`hc run failed for ${opts.id}: ${r.err || r.out}`);
  let info: Record<string, any> = {};
  try {
    info = JSON.parse(r.out);
  } catch {
    /* hc printed text: keep the name as the address */
  }
  const terminal = String(info.id ?? info.terminal ?? info.address ?? opts.name);
  const model = "program";
  mkdirSync(join(opts.cycleDir, ".spawn"), { recursive: true });
  writeFileSync(join(opts.cycleDir, ".spawn", `${opts.id}.json`), JSON.stringify({ role: opts.role, name: opts.name, terminal, model }, null, 2) + "\n");
  return { terminal, name: opts.name, model, trusted: false, stuck: false, recovered: false };
}

export function spawnInfo(cycleDir: string, id: string): { terminal: string; name: string; role: string } | null {
  const f = join(cycleDir, ".spawn", `${id}.json`);
  return existsSync(f) ? JSON.parse(readFileSync(f, "utf8")) : null;
}

/** Live means hc still runs it. A missing terminal or an exit code means it is gone. */
export function isLive(terminal: string): boolean {
  const r = hc(["get", terminal, "--json"]);
  if (r.code !== 0) return false;
  try {
    const d = JSON.parse(r.out);
    return d.state === "live" && (d.exit_code === null || d.exit_code === undefined);
  } catch {
    return false;
  }
}

/**
 * What an agent's terminal does now. `working`: the agent runs. `idle`: the agent ended its turn and waits at its
 * prompt. `gone`: the terminal is closed, or it exited. A live terminal whose turn is 0 is still starting, so it is
 * working. A live terminal with a turn of 1 or more is idle when its status is done, idle, blocked, or error.
 */
export type AgentState = "working" | "idle" | "gone";

const IDLE_STATUSES: readonly unknown[] = ["done", "idle", "blocked", "error"];
const HC_GET_TRIES = 3;
const HC_GET_PAUSE_MS = 200;

function pause(ms: number): void {
  Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
}

/** One `hc get` read. The shape is null when the call failed or its output is not a JSON object. */
function readTerminal(terminal: string): { state?: unknown; exit_code?: unknown; turn?: unknown; status?: { state?: unknown } } | null {
  const r = hc(["get", terminal, "--json"]);
  if (r.code !== 0) return null;
  try {
    const d: unknown = JSON.parse(r.out);
    return d !== null && typeof d === "object" ? d : null;
  } catch {
    return null;
  }
}

/** The turn count of a terminal now. 0 when hc cannot read it or the terminal has no turn yet. */
export function terminalTurn(terminal: string): number {
  const t = Number(readTerminal(terminal)?.turn);
  return Number.isFinite(t) ? t : 0;
}

export function agentState(terminal: string): AgentState {
  for (let attempt = 1; ; attempt++) {
    const d = readTerminal(terminal);
    if (d) {
      if (d.state !== "live" || (d.exit_code !== null && d.exit_code !== undefined)) return "gone";
      if (!(Number(d.turn) >= 1)) return "working";
      return IDLE_STATUSES.includes(d.status?.state) ? "idle" : "working";
    }
    if (attempt >= HC_GET_TRIES) return "gone";
    pause(HC_GET_PAUSE_MS);
  }
}

/** Save the screen next to the spawn file, then end the terminal. */
export function closeTerminal(cycleDir: string, id: string): boolean {
  const info = spawnInfo(cycleDir, id);
  if (!info || !isLive(info.terminal)) return false;
  const screen = hc(["read", "--lines", "400", info.terminal]).out;
  writeFileSync(join(cycleDir, ".spawn", `${id}-${Date.now()}.screen.txt`), screen + "\n");
  return hc(["kill", info.terminal]).code === 0;
}

export const nodeSpawnId = (node: string, gen: number) => `${node}-g${gen}`;

function taskText(run: Run, cycle: number, phase: string, node: string, gen: number, task: string, outDir: string, reportTo: string | undefined): string {
  const out = join(outDir, `${node}.md`);
  const report = reportTo ? `When you are done or stuck, report by running exactly one of these commands, alone:\nhc send ${reportTo} "${node}: done"\nhc send ${reportTo} "${node}: failed: <short reason>"` : "When you are done or stuck, say so on screen.";
  const refs = refsIndexPath(run);
  const refLine = refs ? `\nReferences for this run: ${refs} (read it first; open only the refs you need).` : "";
  const lessons = lessonsFile(run.main);
  const lessonLine = existsSync(lessons) ? `\nLessons from earlier blocks in this repo: ${lessons} (read it first, and follow it).` : "";
  return `${task}\n\n---\nforge: run ${run.ticket}, cycle ${cycle}, phase ${phase}, node ${node} (generation ${gen}).${refLine}${lessonLine}\nWrite your full output to ${out}. ${report}`;
}

export interface SpawnResult { status: "started" | "queued" | "failed"; node: string; terminal?: string; name?: string; reason?: string; trusted?: boolean; stuck?: boolean; recovered?: boolean }

const queueable = (msg: string) => /^cap reached|^wave \d+ waits/.test(msg);

/** Start one node, or queue it when the cap or the wave order blocks it. Other blocks are refusals. */
export function spawnNode(run: Run, role: string, nodeId: string, task: string, reportTo = process.env.HC_TERMINAL_ID): SpawnResult {
  if (isCoordinator(role)) throw new Refused(`${role} is not a node role: use forge coord`);
  const { state, cycleDir } = loadState(run);
  const node = state.nodes.get(nodeId);
  if (!node) throw new Refused(`unknown node ${nodeId}: add it first with forge append node_add`);
  const block = startBlock(state, node);
  if (block) {
    if (!queueable(block)) throw new Refused(block);
    enqueue(run, cycleDir, { role, node: nodeId, task, reportTo });
    return { status: "queued", node: nodeId, reason: block };
  }
  // Workspace runs: a node with a repo works in that repo's worktree. A code role without one works in the only repo
  // of a one-repo run. With more repos the code roles must name their repo: the workspace root has no git.
  if (node.repo) {
    if (!repoWorktree(run, node.repo)) throw new Refused(`node ${nodeId} names repo ${node.repo}, which is not in this run: forge repo add ${node.repo}`);
  } else if (isWorkspace(run) && CODE_ROLES.includes(role)) {
    const repos = codeWorktrees(run).length;
    if (repos === 0) throw new Refused(`in a workspace run, a ${role} node needs a repo worktree: this run has none (forge repo add <name>)`);
    if (repos !== 1) throw new Refused(`in a workspace run, a ${role} node needs data.repo (one repo per node)`);
  }
  const cwd = nodeWorktree(run, role, node.repo);
  const id = nodeSpawnId(nodeId, node.gen);
  const name = terminalName(run.ticket, state.cycle, nodeId, node.gen);
  // A retry reuses the name: end the old terminal first.
  closeTerminal(cycleDir, id);

  // Reserve the slot first, so a refused start never leaves an agent running.
  // Another spawn can take the last slot between our check and this append: queue instead.
  try {
    appendEvent(run, { kind: "node_start", node: nodeId, data: { role, name } });
  } catch (e) {
    if (e instanceof Refused && queueable(e.message)) {
      enqueue(run, cycleDir, { role, node: nodeId, task, reportTo });
      return { status: "queued", node: nodeId, reason: e.message };
    }
    throw e;
  }
  const outDir = join(cycleDir, state.phase);
  const l = launch(run, {
    role, id, name, phase: state.phase, cycle: state.cycle, cycleDir,
    task: taskText(run, state.cycle, state.phase, nodeId, node.gen, task, outDir, reportTo),
    label: `${run.ticket}/${state.cycle}/${nodeId}`,
    cwd,
    onFail: (sig, detail) => appendEvent(run, { kind: "node_fail", node: nodeId, data: { sig, detail } }),
  });
  return { status: "started", node: nodeId, terminal: l.terminal, name: l.name, trusted: l.trusted, stuck: l.stuck, recovered: l.recovered };
}

interface Queued { role: string; node: string; task: string; reportTo?: string }

function enqueue(run: Run, cycleDir: string, q: Queued) {
  withLock(run, () => {
    const file = join(cycleDir, "queue.jsonl");
    const items = readLines(file).map((l) => JSON.parse(l) as Queued).filter((i) => i.node !== q.node);
    items.push(q);
    writeFileSync(file, items.map((i) => JSON.stringify(i)).join("\n") + "\n");
  });
}

export function queued(cycleDir: string): Queued[] {
  return readLines(join(cycleDir, "queue.jsonl")).map((l) => JSON.parse(l));
}

/** Start every queued node that can start now, in queue order. Called after events that free a slot. */
export function drainQueue(run: Run): SpawnResult[] {
  const results: SpawnResult[] = [];
  for (;;) {
    const { state, cycleDir } = loadState(run);
    const ready = queued(cycleDir).find((i) => {
      const n = state.nodes.get(i.node);
      return n && !startBlock(state, n);
    });
    if (!ready) break;
    withLock(run, () => {
      const rest = queued(cycleDir).filter((i) => i.node !== ready.node);
      writeFileSync(join(cycleDir, "queue.jsonl"), rest.map((i) => JSON.stringify(i)).join("\n") + (rest.length ? "\n" : ""));
    });
    try {
      results.push(spawnNode(run, ready.role, ready.node, ready.task, ready.reportTo));
    } catch (e) {
      if (!(e instanceof Refused)) throw e;
      results.push({ status: "failed", node: ready.node, reason: e.message });
    }
  }
  return results;
}
