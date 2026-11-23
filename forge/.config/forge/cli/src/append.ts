import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync, appendFileSync, realpathSync } from "node:fs";
import { basename, dirname, join } from "node:path";
import { spawnSync } from "node:child_process";
import { retryCapFor } from "./config";
import { apply, emptyState, hashLine, idx, Refused, replay, running, WORK, type Data, type Event, type Kind, type Phase, type State } from "./events";

export { Refused };

/** The refusal for any event (or a new cycle) that would change an old cycle. */
const OLD_FLOW_REFUSAL = "this cycle is from the old flow: send a follow-up to continue";

function projectCapOf(main: string): number | null {
  try {
    const cap = JSON.parse(readFileSync(join(main, ".forge", "config.json"), "utf8")).cap;
    return Number.isInteger(cap) && cap >= 1 && cap <= 8 ? cap : null;
  } catch {
    return null;
  }
}

export interface Run {
  dir: string;        // <main>/.forge/tickets/<ticket>
  ticket: string;
  main: string;       // main checkout
  worktree: string;   // where agents run
}

export const pad = (n: number) => String(n).padStart(3, "0");
export const slugify = (s: string) =>
  s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").split("-").slice(0, 5).join("-") || "cycle";

function git(cwd: string, args: string[]): string | null {
  const r = spawnSync("git", args, { cwd, encoding: "utf8" });
  return r.status === 0 ? r.stdout.trim() : null;
}

/** The main checkout of the repo that holds cwd (also when cwd is a linked worktree). */
export function mainCheckout(cwd: string): string {
  const common = git(cwd, ["rev-parse", "--path-format=absolute", "--git-common-dir"]);
  if (!common) throw new Refused(`not inside a git repo: ${cwd}`);
  return dirname(realpathSync(common));
}

export function loadRun(dir: string): Run {
  const file = join(dir, "run.json");
  if (!existsSync(file)) throw new Refused(`no forge run at ${dir} (run.json missing)`);
  const meta = JSON.parse(readFileSync(file, "utf8"));
  return { dir, ticket: meta.ticket, main: meta.main, worktree: meta.worktree };
}

/** --run flag, then $FORGE_RUN, then the ticket from the branch name, then the only ticket. */
/** The nearest folder at or above cwd that holds .forge/tickets (a workspace root). */
function forgeRoot(cwd: string): string | null {
  for (let d = cwd; ; d = dirname(d)) {
    if (existsSync(join(d, ".forge", "tickets"))) return d;
    if (dirname(d) === d) return null;
  }
}

export function findRun(flag: string | undefined, cwd = process.cwd()): Run {
  const given = flag ?? process.env.FORGE_RUN;
  if (given) return loadRun(given);
  let main: string;
  try {
    main = mainCheckout(cwd);
    if (!existsSync(join(main, ".forge", "tickets"))) main = forgeRoot(cwd) ?? main;
  } catch {
    const root = forgeRoot(cwd);
    if (!root) throw new Refused(`no forge run here: ${cwd} is not in a git repo or a forge workspace`);
    main = root;
  }
  const tickets = join(main, ".forge", "tickets");
  const names = existsSync(tickets) ? readdirSync(tickets).filter((n) => existsSync(join(tickets, n, "run.json"))) : [];
  const branch = git(cwd, ["rev-parse", "--abbrev-ref", "HEAD"]) ?? "";
  const fromBranch = names.find((n) => branch.split("/").pop()?.toLowerCase() === n.toLowerCase());
  if (fromBranch) return loadRun(join(tickets, fromBranch));
  if (names.length === 1) return loadRun(join(tickets, names[0]));
  throw new Refused(names.length ? `several forge runs (${names.join(", ")}): pass --run <dir>` : `no forge run under ${tickets}`);
}

export function cycleDirs(run: Run): string[] {
  const root = join(run.dir, "cycles");
  if (!existsSync(root)) return [];
  return readdirSync(root).filter((n) => /^\d{3}-/.test(n)).sort().map((n) => join(root, n));
}

export function currentCycleDir(run: Run): string {
  const dirs = cycleDirs(run);
  if (!dirs.length) throw new Refused(`forge run ${run.ticket} has no cycle yet`);
  return dirs[dirs.length - 1];
}

export function readLines(file: string): string[] {
  return existsSync(file) ? readFileSync(file, "utf8").split("\n").filter(Boolean) : [];
}

/**
 * A cycle of the old flow: its cycle_open has no data.flow of 2. Its events are not replayed by the rules of
 * events.ts. A cycle that has no line yet is a new-flow cycle.
 */
export function isLegacyLines(lines: string[]): boolean {
  if (!lines.length) return false;
  return parseEvents(lines)[0]?.data?.flow !== 2;
}

export const isLegacyDir = (dir: string) => isLegacyLines(readLines(join(dir, "events.jsonl")));

/**
 * The events that parse. A line that is not JSON, or is not an object, is skipped. Every reader of a cycle file
 * uses this, so an old cycle with a damaged line still reads. The replay of a new cycle stays strict (replay).
 */
export function parseEvents(lines: string[]): Event[] {
  return lines.flatMap((l) => {
    try {
      const v = JSON.parse(l);
      return v !== null && typeof v === "object" ? [v as Event] : [];
    } catch {
      return [];
    }
  });
}

/** The events of a cycle file, read with parseEvents. */
export function cycleEvents(cycleDir: string): Event[] {
  return parseEvents(readLines(join(cycleDir, "events.jsonl")));
}

/** The newest notice of a cycle (a comment with data.notice), or null when it has none. */
export function newestNotice(cycleDir: string): { text: string; ts: string } | null {
  const e = cycleEvents(cycleDir).filter((x) => x.kind === "comment" && x.data?.notice === true).pop();
  return e === undefined ? null : { text: String(e.data?.text ?? ""), ts: e.ts };
}

const PHASE_ORDER = ["grill", "gate", "verify", "exec", "done"];

/**
 * The phase that an old cycle reached: the phase the last event names, or the phase after it when the last event
 * ends a phase (phase_done or approved). Null when no event names a phase.
 */
export function legacyPhaseOf(events: { kind?: unknown; phase?: unknown }[]): string | null {
  let phase: string | null = null;
  for (const e of events) if (typeof e.phase === "string") phase = e.phase;
  const last = events[events.length - 1];
  if (last && (last.kind === "phase_done" || last.kind === "approved") && phase !== null) {
    const i = PHASE_ORDER.indexOf(phase);
    if (i >= 0 && i + 1 < PHASE_ORDER.length) phase = PHASE_ORDER[i + 1];
  }
  return phase;
}

/** The state of an old cycle: at rest in phase done, with no nodes and no pause. The cap and the retry cap come from its cycle_open. */
function legacyState(lines: string[]): State {
  const open: any = parseEvents(lines)[0] ?? {};
  const s = emptyState();
  s.cycle = Number(open.cycle) || 0;
  s.slug = typeof open.data?.slug === "string" ? open.data.slug : "";
  s.phase = "done";
  if (typeof open.data?.cap === "number" && open.data.cap > 0) s.cap = open.data.cap;
  if (typeof open.data?.retryCap === "number" && open.data.retryCap > 0) s.retryCap = open.data.retryCap;
  s.lastHash = hashLine(lines[lines.length - 1]);
  s.count = lines.length;
  return s;
}

export function loadState(run: Run): { state: State; cycleDir: string; legacy: boolean } {
  const cycleDir = currentCycleDir(run);
  const lines = readLines(join(cycleDir, "events.jsonl"));
  const legacy = isLegacyLines(lines);
  const state = legacy ? legacyState(lines) : replay(lines);
  // The chain cannot see an edit to the last line; HEAD keeps its hash.
  const headFile = join(run.dir, "HEAD");
  const head = existsSync(headFile) ? JSON.parse(readFileSync(headFile, "utf8")) : null;
  if (head?.dir === basename(cycleDir) && head.last && head.last !== state.lastHash)
    throw new Refused(`events.jsonl: the last line differs from what forge wrote (HEAD ${String(head.last).slice(0, 12)}…)`);
  return { state, cycleDir, legacy };
}

/** One writer at a time: a lock folder, taken over after 30 s. */
export function withLock<T>(run: Run, fn: () => T): T {
  const lock = join(run.dir, ".lock");
  const until = Date.now() + 10_000;
  for (;;) {
    try {
      mkdirSync(lock);
      break;
    } catch {
      if (existsSync(lock) && Date.now() - statSync(lock).mtimeMs > 30_000) rmSync(lock, { recursive: true, force: true });
      else if (Date.now() > until) throw new Refused("another forge command holds the lock (.lock)");
      else Bun.sleepSync(25);
    }
  }
  try {
    return fn();
  } finally {
    rmSync(lock, { recursive: true, force: true });
  }
}

function writeHead(run: Run, state: State, cycleDir: string) {
  writeFileSync(join(run.dir, "HEAD"), JSON.stringify({ cycle: state.cycle, dir: basename(cycleDir), phase: state.phase, paused: state.paused, blocked: [...state.nodes.values()].filter((n) => n.blocked).map((n) => n.id), events: state.count, last: state.lastHash }) + "\n");
}

function write(file: string, state: State, e: Event) {
  const err = apply(state, e);
  if (err) throw new Refused(err);
  const line = JSON.stringify(e);
  appendFileSync(file, line + "\n");
  state.lastHash = hashLine(line);
  state.count++;
}

export interface AppendInput { kind: Kind; node?: string; data?: Data }

/** Validate one event against the current cycle and add it. The CLI sets ts, cycle, phase, gen, and prev. */
export function appendEvent(run: Run, input: AppendInput): { state: State; cycleDir: string; event: Event } {
  return withLock(run, () => {
    if (input.kind === "cycle_open") return reopen(run, input.data ?? {});
    const { state, cycleDir, legacy } = loadState(run);
    // An old cycle is never changed. Only a follow-up continues it, through appendLegacyFollowup (forge followup).
    if (legacy) throw new Refused(input.kind === "followup" ? `${OLD_FLOW_REFUSAL} (use forge followup)` : OLD_FLOW_REFUSAL);
    if (input.kind === "followup") {
      // Follow-ups get an id that later events point at with data.followup when they handle it.
      const n = readLines(join(cycleDir, "events.jsonl")).filter((l) => JSON.parse(l).kind === "followup").length + 1;
      input = { ...input, data: { ...input.data, id: `${state.cycle}-${n}` } };
    }
    const event: Event = {
      ts: new Date().toISOString(), cycle: state.cycle, phase: state.phase, kind: input.kind,
      ...(input.node ? { node: input.node, gen: state.nodes.get(input.node)?.gen ?? 0 } : {}),
      ...(input.data ? { data: input.data } : {}),
      prev: state.lastHash,
    };
    write(join(cycleDir, "events.jsonl"), state, event);
    writeHead(run, state, cycleDir);
    return { state, cycleDir, event };
  });
}

/** Open the first cycle of a run. */
export function openFirstCycle(run: Run, cap: number) {
  return withLock(run, () => {
    if (cycleDirs(run).length) throw new Refused(`forge run ${run.ticket} already has a cycle`);
    return openCycle(run, 1, "grill", "initial", cap, "start");
  });
}

/**
 * Whether an earlier cycle of the run has its laws (verify/laws.md) and reached phase exec or done. Only then
 * can a new cycle start at exec: its code work builds on laws that were already proven.
 */
function execStartAllowed(run: Run): boolean {
  return cycleDirs(run).some((dir) => {
    if (isLegacyDir(dir)) return false; // an old cycle has no laws of this flow
    if (!existsSync(join(dir, "verify", "laws.md"))) return false;
    try {
      const phase = replay(readLines(join(dir, "events.jsonl"))).phase;
      return phase === "exec" || phase === "done";
    } catch {
      return false;
    }
  });
}

/**
 * A follow-up or a finding that changes earlier work.
 * Rules: no agent running, start at or before the current phase (or the run is done), and start = exec only
 * when execStartAllowed.
 */
function reopen(run: Run, data: Data) {
  const { state, legacy } = loadState(run);
  if (legacy) throw new Refused(OLD_FLOW_REFUSAL); // an old run continues only through a follow-up
  const start = data.start as Phase;
  if (!WORK.includes(start)) throw new Refused("cycle_open needs data.start: grill or exec");
  if (running(state).length) throw new Refused(`wait for the phase boundary: ${running(state).map((n) => n.id).join(", ")} still running`);
  if (state.phase !== "done" && idx(start) > idx(state.phase))
    throw new Refused(`start ${start} is later than the current phase ${state.phase}: add it to this cycle as a followup event`);
  if (start === "exec" && !execStartAllowed(run)) throw new Refused("a cycle can start at exec only after an earlier cycle has verify/laws.md and reached exec or done");
  const slug = slugify(typeof data.slug === "string" ? data.slug : "followup");
  const reason = typeof data.reason === "string" ? data.reason : "";
  const followup = typeof data.followup === "string" ? { followup: data.followup } : {};
  // Where the loop back came from, for the one-graph view: always the cycle and the phase it was in, and the
  // node that caused it when the opener names one (a counterexample's TLA+ node, a failed gate node).
  const named = (data.from as { node?: unknown } | undefined)?.node;
  if (named !== undefined && (typeof named !== "string" || !state.nodes.has(named)))
    throw new Refused(`from.node ${JSON.stringify(named)} is not a node of cycle ${state.cycle}`);
  const from = { cycle: state.cycle, phase: state.phase, ...(typeof named === "string" ? { node: named } : {}) };
  // The project cap (forge config cap) applies from the next cycle.
  const cap = projectCapOf(run.main) ?? state.cap;
  return openCycle(run, state.cycle + 1, start, slug, cap, reason, { ...followup, from });
}

function openCycle(run: Run, cycle: number, start: Phase, slug: string, cap: number, reason: string, extra: Data = {}) {
  const cycleDir = join(run.dir, "cycles", `${pad(cycle)}-${slug}`);
  mkdirSync(cycleDir, { recursive: true });
  const state = emptyState();
  // The retry cap applies from this cycle: FORGE_RETRY_CAP when set, else the repo's setting (forge config retry-cap).
  // flow 2 marks a cycle of this flow; a cycle without it is an old one. nocap: no node but a proof is blocked by its
  // failure count (events.ts, D8). A cycle without the flag keeps the count rule.
  const event: Event = {
    ts: new Date().toISOString(), cycle, phase: start, kind: "cycle_open",
    data: { start, slug, cap, retryCap: retryCapFor(run.main), reason, flow: 2, nocap: true, ...extra }, prev: state.lastHash,
  };
  write(join(cycleDir, "events.jsonl"), state, event);
  writeHead(run, state, cycleDir);
  return { state, cycleDir, event };
}

/**
 * A follow-up on a run whose newest cycle is old: a new cycle opens at grill, with the follow-up text as its
 * request. The follow-up event goes into the new cycle, so the old files stay unchanged. The new cycle's
 * cycle_open names the follow-up, which marks it handled. Its from names the real last phase of the old cycle.
 */
export function appendLegacyFollowup(run: Run, data: Data) {
  return withLock(run, () => {
    const { state: old, cycleDir: oldDir } = loadState(run);
    const text = typeof data.text === "string" ? data.text.trim() : "";
    if (!text) throw new Refused("followup needs data.text");
    const cycle = old.cycle + 1;
    const id = `${cycle}-1`;
    const cap = projectCapOf(run.main) ?? old.cap;
    const from = { cycle: old.cycle, phase: legacyPhaseOf(parseEvents(readLines(join(oldDir, "events.jsonl")))) };
    const { state, cycleDir } = openCycle(run, cycle, "grill", slugify(text), cap, text, { followup: id, from });
    const event: Event = {
      ts: new Date().toISOString(), cycle, phase: "grill", kind: "followup",
      data: { ...data, text, id }, prev: state.lastHash,
    };
    write(join(cycleDir, "events.jsonl"), state, event);
    writeHead(run, state, cycleDir);
    return { state, cycleDir, event };
  });
}
