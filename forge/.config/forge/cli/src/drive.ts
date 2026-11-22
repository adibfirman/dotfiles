import { appendFileSync, mkdirSync } from "node:fs";
import { join } from "node:path";
import { appendEvent, currentCycleDir, cycleEvents, loadState, readLines, Refused, type Run } from "./append";
import { bend } from "./bend";
import { execNext, grillNext, verifyNext, type Act } from "./core";
import { ctxOf, noteIn, nudgeNode, runAct, setupStep, setupWaiting, stopCause, stopRun, writeReportFile, type ActDeps, type Ctx, type Phase, type PhaseView } from "./acts";
import { closeEarlierCoordinators } from "./agents";
import { agentCheckOf, execView, grillView, verifyView } from "./snapshot";
import { isLive } from "./spawn";

// `forge drive`: the program that runs the flow. Each round it runs the setup step, takes the snapshot of the phase
// (snapshot.ts), asks the core (core.ts), and runs each action (acts.ts). It never writes events.jsonl itself.
// The round process and the stop rules are the same as before; the phases now run one after the other.

export type DriveDeps = ActDeps;

const WAIT_STEP_MS = 5_000;
const WAIT_MS = 60_000;          // one round waits at most this long for an answer; the loop then runs the next round
const NO_PROGRESS_ROUNDS = 5;     // the same actions this many rounds in a row, with no event added
const REFUSED_STEP_MS = 5_000;   // a refused round is tried again after this pause
const REFUSED_ROUNDS = 60;       // 60 x 5 s = 5 minutes of refused rounds in a row, with no event added

function withDefaults(deps?: Partial<DriveDeps>): DriveDeps {
  return {
    ...deps,
    live: deps?.live ?? isLive,
    agent: agentCheckOf(deps ?? {}),
    check: deps?.check ?? ((dir: string) => bend(dir).verdict),
    sleep: deps?.sleep ?? ((ms: number) => Bun.sleepSync(ms)),
    log: deps?.log ?? ((line: string) => console.log(line)),
  };
}

export const eventCount = (run: Run): number => readLines(join(currentCycleDir(run), "events.jsonl")).length;

/** The folder of the log: the phase folder of the cycle, or the cycle folder when the state cannot be read. */
function logDirOf(run: Run, cycleDir: string): string {
  try {
    return join(cycleDir, loadState(run).state.phase);
  } catch {
    return cycleDir;
  }
}

/** Add one line to coord-log.md of the phase and to the log. */
function coordLog(run: Run, d: DriveDeps, line: string): void {
  const dir = logDirOf(run, currentCycleDir(run));
  mkdirSync(dir, { recursive: true });
  appendFileSync(join(dir, "coord-log.md"), `- ${new Date().toISOString()} ${line}\n`);
  d.log(line);
}

/** The snapshot of one phase. */
function viewOf(run: Run, d: DriveDeps, phase: Phase): PhaseView {
  if (phase === "grill") return grillView(run, d);
  if (phase === "verify") return verifyView(run, d);
  return execView(run, d);
}

/** The snapshot of one phase and the core's actions for it. */
function decide(run: Run, d: DriveDeps, phase: Phase): { view: PhaseView; acts: Act[] } {
  if (phase === "grill") {
    const view = grillView(run, d);
    return { view, acts: grillNext(view.snap) };
  }
  if (phase === "verify") {
    const view = verifyView(run, d);
    return { view, acts: verifyNext(view.snap) };
  }
  const view = execView(run, d);
  return { view, acts: execNext(view.snap) };
}

/** Wait until a running node has an answer, the event count changes, or the wait of the round is over. */
function waitForOutput(run: Run, d: DriveDeps, waitMs: number, phase: Phase): void {
  const before = eventCount(run);
  const steps = Math.ceil(waitMs / WAIT_STEP_MS);
  for (let i = 0; i < steps; i++) {
    d.sleep(WAIT_STEP_MS);
    if (eventCount(run) !== before) return;
    let view: PhaseView;
    try {
      view = viewOf(run, d, phase);
    } catch (e) {
      if (e instanceof Refused) return;
      throw e;
    }
    if (view.snap.nodes.some((n) => n.status === "Running" && n.outcome.kind !== "Waiting")) return;
  }
}

/** Wait while `busy` is true, up to the wait of the round. */
function waitWhile(d: DriveDeps, waitMs: number, busy: () => boolean): void {
  const steps = Math.ceil(waitMs / WAIT_STEP_MS);
  for (let i = 0; i < steps && busy(); i++) d.sleep(WAIT_STEP_MS);
}

/** After the last phase: a follow-up that no cycle handled starts the route agent, the oldest first. */
function followUp(run: Run, d: DriveDeps): void {
  if (!d.followups || !d.startRoute) return;
  const next = d.followups(run).find((f) => !f.handled);
  if (next !== undefined) d.startRoute(run, next);
}

interface Round { acts: Act[]; why: RoundWhy; refused: number; lastRefusal?: string }
type RoundWhy = "continue" | "stop" | "run ended";

/**
 * The first round of this driver in a cycle: the route agents and the earlier drivers of the run are closed. The comment
 * with data.closed records it, so a later round of the same driver does nothing here. Only a driver process (FORGE_NODE)
 * does it, and never in an old-flow cycle.
 */
function closeOnceInCycle(run: Run, cycleDir: string, legacy: boolean): void {
  const self = process.env.FORGE_NODE;
  if (self === undefined || legacy) return;
  const again = cycleEvents(cycleDir).some((e) => e.kind === "comment" && e.data?.driver === self && Array.isArray(e.data?.closed));
  if (again) return;
  const closed = closeEarlierCoordinators(run, self);
  appendEvent(run, { kind: "comment", data: { text: `driver ${self} closed: ${closed.join(", ") || "none"}`, driver: self, closed } });
}

/** One round: the setup step, the snapshot, the core, then each action. A Refused action is logged and counted, not thrown. */
function runRound(run: Run, d: DriveDeps, waitMs: number): Round {
  const { state, cycleDir, legacy } = loadState(run);
  if (state.phase === "done") {
    followUp(run, d);
    return { acts: [], why: "run ended", refused: 0 };
  }
  const phase = state.phase as Phase;
  closeOnceInCycle(run, cycleDir, legacy);
  const setup = setupStep(run, d, cycleDir);
  if (setup.status === "stopped") {
    stopRun(run, cycleDir, setup.reason);
    return { acts: [{ kind: "Stop" }], why: "stop", refused: 0 };
  }
  if (setup.status === "wait") {
    waitWhile(d, waitMs, () => setupWaiting(run));
    return { acts: [{ kind: "Wait" }], why: "continue", refused: 0 };
  }
  const { view, acts } = decide(run, d, phase);
  // An idle agent with no answer gets its one message in this try (snapshot.ts nudgesOf).
  for (const n of view.nudges ?? []) nudgeNode(run, d.log, cycleDir, n.id, n.gen, n.path, n.text);
  const c: Ctx = ctxOf(run, d, phase, view);
  let refused = 0;
  let lastRefusal: string | undefined;
  for (const act of acts) {
    try {
      if (act.kind === "Wait") waitForOutput(run, d, waitMs, phase);
      else if (act.kind === "Stop") stopRun(run, cycleDir, stopCause(run, cycleDir, c.phase));
      else runAct(c, act);
    } catch (e) {
      if (!(e instanceof Refused)) throw e;
      refused++;
      lastRefusal = e.message;
      noteIn(c.phaseDir, d.log, "refused", undefined, `${act.kind}: ${e.message}`);
    }
  }
  return { acts, why: acts.some((a) => a.kind === "Stop") ? "stop" : "continue", refused, lastRefusal };
}

/** Run one round and return the actions that ran. */
export function driveStep(run: Run, deps?: Partial<DriveDeps>): Act[] {
  return runRound(run, withDefaults(deps), WAIT_MS).acts;
}

/** What one round did, and what the loop needs to decide the next step. */
export interface RoundResult { why: RoundWhy; key: string; events: number; refused: string | null; waited: boolean }

const WHY: readonly string[] = ["continue", "stop", "run ended"];

function isRoundResult(v: unknown): v is RoundResult {
  if (typeof v !== "object" || v === null) return false;
  const r = v as Record<string, unknown>;
  return typeof r.why === "string" && WHY.includes(r.why) && typeof r.key === "string" && typeof r.events === "number"
    && (r.refused === null || typeof r.refused === "string") && typeof r.waited === "boolean";
}

/**
 * The result of one round process, from its exit code and its output. The last line of the output is the RoundResult.
 * A non-zero exit code, or a last line that is not a RoundResult, makes the round refused.
 */
export function parseRound(code: number | null, output: string, events: number): RoundResult {
  const text = output.trimEnd();
  if (code === 0) {
    try {
      const v: unknown = JSON.parse(text.split("\n").pop() ?? "");
      if (isRoundResult(v)) return v;
    } catch {
      /* not JSON: refused below */
    }
  }
  return { why: "continue", key: "", events, refused: `round process failed: ${code}: ${text.slice(-200)}`, waited: false };
}

/** One round: the setup step, the snapshot, the core's answer, then the actions. A Wait answer polls for up to waitMs. Never decides "no progress". */
export function driveRound(run: Run, deps?: Partial<DriveDeps>, waitMs = WAIT_MS): RoundResult {
  const d = withDefaults(deps);
  let round: Round;
  try {
    round = runRound(run, d, waitMs);
  } catch (e) {
    // The snapshot could not be read: the round counts as refused, and it is tried again.
    if (!(e instanceof Refused)) throw e;
    coordLog(run, d, `refused: ${e.message}`);
    round = { acts: [], why: "continue", refused: 1, lastRefusal: e.message };
  }
  const refused = round.refused > 0 ? round.lastRefusal ?? "refused" : null;
  // A refused round is tried again after a pause.
  if (refused !== null) d.sleep(REFUSED_STEP_MS);
  return {
    why: round.why,
    key: JSON.stringify(round.acts),
    events: eventCount(run),
    refused,
    waited: round.acts.length > 0 && round.acts.every((a) => a.kind === "Wait"),
  };
}

// The loop keeps only its counters in memory. The CLI runs each round in a new process, so a fix to drive.ts,
// snapshot.ts, facts.ts, write.ts, acts.ts, core.ts, or core.mjs on disk takes effect at the next round.
/** Run rounds until one answers stop or run ended, or the loop makes no progress. `round` runs one round. */
export function driveLoop(run: Run, round: () => RoundResult, deps?: Partial<DriveDeps>): { rounds: number; why: string } {
  const d = withDefaults(deps);
  let rounds = 0;
  let same = 0;
  let refusedRounds = 0;
  let lastRefusal = "";
  let lastKey: string | null = null;
  const stop = (reason: string) => {
    const line = `blocked: forge drive made no progress: ${reason}`;
    appendEvent(run, { kind: "comment", data: { text: line } });
    writeReportFile(currentCycleDir(run), `forge drive made no progress: ${reason}`);
    coordLog(run, d, line);
    return { rounds, why: "no progress" };
  };
  for (;;) {
    const before = eventCount(run);
    const r = round();
    if (r.why === "run ended") return { rounds, why: "run ended" };
    rounds++;
    if (r.why === "stop") return { rounds, why: "stop" };
    const added = r.events > before;
    // A refused round is tried again. It is no progress only when REFUSED_ROUNDS rounds in a row add no event.
    if (r.refused !== null && !added) {
      refusedRounds++;
      lastRefusal = r.refused;
      same = 0;
      lastKey = null;
      if (refusedRounds >= REFUSED_ROUNDS) return stop(lastRefusal);
      continue;
    }
    refusedRounds = 0;
    // A round whose only answer is Wait never counts: a node ends by its own output or its terminal.
    if (r.waited) {
      same = 0;
      lastKey = null;
      continue;
    }
    same = !added && r.key === lastKey ? same + 1 : 0;
    lastKey = r.key;
    if (same >= NO_PROGRESS_ROUNDS) return stop(r.key);
  }
}

/** Run rounds in this process until the core says Stop, the run ends, or the loop makes no progress. */
export function drive(run: Run, deps?: Partial<DriveDeps>): { rounds: number; why: string } {
  return driveLoop(run, () => driveRound(run, deps), deps);
}
