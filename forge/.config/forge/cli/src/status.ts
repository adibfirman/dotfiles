import { existsSync } from "node:fs";
import { basename, join } from "node:path";
import { cycleDirs, cycleEvents, isLegacyLines, legacyPhaseOf, loadState, newestNotice, parseEvents, readLines, type Run } from "./append";
import { replay, running, type State } from "./events";
import { queued } from "./spawn";
import { coordinators, followups, liveDriver, specs } from "./agents";
import { listRefs } from "./refs";
import { isWorkspace, reposWithHead, runMeta, runOptions } from "./repos";
import { needsOf } from "./checks";
import { coordinatorOf } from "./registry";

/** The step of each role that works in a phase, as the status shows it. */
const ROLE_STEP: Record<string, string> = {
  grill: "GRILLING", "find-proof": "ANSWERS", "law-generate": "LAWS", "law-proof": "PROOFS",
  brief: "BRIEF", implement: "CODE", check: "CHECK", commit: "COMMIT",
};

/**
 * The setup triage nodes (target setup) of a run from before the install step was removed. They are not steps any more.
 * If the old file still marks one running, it must not make the run look busy. The events are not changed.
 */
function oldSetupNodes(cycleDir: string): Set<string> {
  return new Set(cycleEvents(cycleDir).filter((e) => e.kind === "node_add" && e.data?.target === "setup" && e.node !== undefined).map((e) => e.node as string));
}

/** The running nodes that are not old setup triage nodes. */
const liveRunning = (state: State, oldSetup: Set<string>) => running(state).filter((n) => !oldSetup.has(n.id));

/**
 * The step the run is in, for a person who reads the status: OLD (the newest cycle is from the old flow), a step of
 * the phase (the role that runs now, or the phase's first step when none runs), DONE, or STOPPED (the newest comment
 * is a "blocked:" note, and no agent and no driver is live).
 */
export function stepOf(run: Run, state: State, cycleDir: string, legacy = false): string {
  if (legacy) return "OLD";
  if (state.phase === "done") return "DONE";
  const oldSetup = oldSetupNodes(cycleDir);
  const busy = liveRunning(state, oldSetup).length > 0 || liveDriver(run) !== undefined;
  const comments = cycleEvents(cycleDir).filter((e) => e.kind === "comment");
  if (!busy && /^blocked:/i.test(String(comments[comments.length - 1]?.data?.text ?? ""))) return "STOPPED";
  const active = [...state.nodes.values()].filter((n) => n.phase === state.phase && !oldSetup.has(n.id) && (n.status === "running" || n.status === "pending"));
  const now = active.find((n) => n.status === "running") ?? active[0];
  if (now?.role && ROLE_STEP[now.role]) return ROLE_STEP[now.role];
  if (state.phase === "grill") return existsSync(join(cycleDir, "grill", "SPEC.md")) ? "RECAP" : "GRILLING";
  if (state.phase === "verify") return existsSync(join(cycleDir, "verify", "laws.md")) ? "PROOFS" : "LAWS";
  return existsSync(join(cycleDir, "exec", "plan.md")) ? "CODE" : "BRIEF";
}

/** The current cycle as plain JSON, rebuilt from events.jsonl alone. */
export function status(run: Run) {
  const { state, cycleDir, legacy } = loadState(run);
  // Why this cycle exists: its cycle_open (start phase, reason, and the follow-up it handles, if any).
  const open: Record<string, any> = cycleEvents(cycleDir)[0]?.data ?? {};
  const fu = open.followup ? followups(run).find((f) => f.id === open.followup) : null;
  return {
    cycleOpen: { start: open.start ?? null, slug: open.slug ?? null, reason: open.reason ?? null, followup: fu ? { id: fu.id, source: fu.source, text: fu.text } : null },
    ticket: run.ticket,
    run: run.dir,
    worktree: run.worktree,
    cycle: state.cycle,
    cycleDir: basename(cycleDir),
    cyclePath: cycleDir,
    phase: state.phase,
    step: stepOf(run, state, cycleDir, legacy),
    oldFlow: legacy, // the newest cycle is from the old flow: it is at rest, and a follow-up continues the run
    oldPhase: legacy ? legacyPhaseOf(cycleEvents(cycleDir)) : null, // the phase the old cycle reached
    paused: state.paused,
    cap: state.cap,
    retryCap: state.retryCap,
    blocked: [...state.nodes.values()].filter((n) => n.blocked).map((n) => n.id),
    notice: newestNotice(cycleDir), // the newest notice of the cycle: a node failed 4, 8, 12, ... times (D8)
    running: liveRunning(state, oldSetupNodes(cycleDir)).length,
    nodes: [...state.nodes.values()].map((n) => ({
      id: n.id, phase: n.phase, gen: n.gen, status: n.status, sameErr: n.sameErr, fails: n.fails,
      ...(n.blocked ? { blocked: true } : {}),
      ...(n.skipped ? { skipped: true } : {}),
      ...(n.wave !== undefined ? { wave: n.wave } : {}),
      ...(n.files.length ? { files: n.files } : {}),
      ...(n.role ? { role: n.role } : {}),
    })),
    queue: queued(cycleDir).map((q) => ({ node: q.node, role: q.role })),
    coordinators: coordinators(run).map((c) => ({ role: c.role, id: c.id })),
    coordinator: coordinatorOf(run.dir, { dir: basename(cycleDir) }), // the newest one, with its terminal
    followups: followups(run),
    spec: specs(run),
    mode: isWorkspace(run) ? "workspace" : "repo",
    ...runOptions(run),
    chat: runMeta(run).chat ?? null,
    main: run.main,
    needs: needsOf(run),
    repos: isWorkspace(run) ? reposWithHead(run).map((r) => ({ name: r.name, base: r.base, branch: r.branch, worktree: r.worktree, head: r.head, remote: r.remote })) : [],
    refs: listRefs(run).map((e) => ({ n: e.n, file: e.file, title: e.title, kind: e.kind, binary: e.binary })),
  };
}

/**
 * Every cycle of the run, oldest first, for the one-graph view: why it opened (start, slug, reason, the
 * follow-up it handles), where it came from (from: cycle, phase, and node when known), the phase it reached,
 * and each node's final state. Old cycles are never changed, so this is the whole history.
 */
export function history(run: Run) {
  const fus = followups(run);
  return cycleDirs(run).map((dir) => {
    const lines = readLines(join(dir, "events.jsonl"));
    if (isLegacyLines(lines)) return legacyHistory(dir, lines, fus);
    const state = replay(lines);
    const open = JSON.parse(lines[0] ?? "{}").data ?? {};
    const fu = open.followup ? fus.find((f) => f.id === open.followup) : null;
    return {
      cycle: state.cycle, dir: basename(dir), legacy: false, start: open.start ?? null, slug: open.slug ?? null, reason: open.reason ?? null,
      from: open.from ?? null, followup: fu ? { id: fu.id, source: fu.source, text: fu.text } : null,
      phase: state.phase,
      nodes: [...state.nodes.values()].map((n) => ({
        id: n.id, phase: n.phase, gen: n.gen, status: n.status, fails: n.fails,
        ...(n.blocked ? { blocked: true } : {}), ...(n.skipped ? { skipped: true } : {}),
        ...(n.wave !== undefined ? { wave: n.wave } : {}), ...(n.role ? { role: n.role } : {}),
        ...(n.files.length ? { files: n.files } : {}),
      })),
    };
  });
}

/**
 * One cycle of the old flow for history. No rule of events.ts applies: a line that is not JSON is skipped, and
 * the status of each node is its last event. The phase is the last phase the events name; when the last event
 * ends a phase, it is the phase after that one.
 */
function legacyHistory(dir: string, lines: string[], fus: ReturnType<typeof followups>) {
  const events = parseEvents(lines);
  const open: Record<string, any> = events[0]?.data ?? {};
  const fu = open.followup ? fus.find((f) => f.id === open.followup) : null;
  const phase = legacyPhaseOf(events);
  const nodes = new Map<string, { id: string; status: string; role: string | null; wave: number | null }>();
  for (const e of events) {
    if (typeof e.node !== "string") continue;
    const cur = nodes.get(e.node) ?? { id: e.node, status: "pending", role: null, wave: null };
    if (e.kind === "node_add") {
      cur.role = typeof e.data?.role === "string" ? e.data.role : null;
      cur.wave = typeof e.data?.wave === "number" ? e.data.wave : null;
    }
    if (e.kind === "node_start" || e.kind === "node_retry" || e.kind === "node_evolve") cur.status = e.kind === "node_start" ? "running" : "pending";
    if (e.kind === "node_done" || e.kind === "node_skip") cur.status = "done";
    if (e.kind === "node_fail") cur.status = "failed";
    if (e.kind === "node_block") cur.status = "blocked";
    nodes.set(e.node, cur);
  }
  return {
    cycle: Number(events[0]?.cycle) || 0, dir: basename(dir), legacy: true,
    start: open.start ?? null, slug: open.slug ?? null, reason: open.reason ?? null, from: open.from ?? null,
    followup: fu ? { id: fu.id, source: fu.source, text: fu.text } : null,
    phase,
    nodes: [...nodes.values()],
  };
}
