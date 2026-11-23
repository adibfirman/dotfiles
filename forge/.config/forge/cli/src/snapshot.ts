import { createHash } from "node:crypto";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { isAbsolute, join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import type { ExecSnap, GrillSnap, Proof, Role, SnapLaw, SnapNode, Status, VerifySnap } from "./core";
import { loadState, readLines, type Run } from "./append";
import { bend, bendBin, lawsAccepted } from "./bend";
import { Refused, type Event, type NodeState } from "./events";
import { changedLines, lawMarks, outcomeOf, planLines, recapProblem, roundQuestions, specInvariants, type Checks, type NodeInput, type Outcome, type PlanLine } from "./facts";
import { projectFixRounds } from "./config";
import { codeWorktrees, runOptions } from "./repos";
import { agentState, isLive, nodeSpawnId, spawnInfo, terminalTurn, type AgentState } from "./spawn";
import { grillMode } from "./agents";

// The state of one phase as one value (design section 5 and 6). The core decides from these values. Nothing here
// writes a file or starts a program. Every check that needs Bend, a terminal, git, or a file is passed in through Deps.

/** A node of the view, with the core id `n` (from 1). */
export interface ViewNode { id: string; n: number; role: string; slug?: string; target?: string; gen: number; wave?: number }

/**
 * The checks that the views need. `live` tells whether a terminal still runs. `agent` tells whether it works, is idle
 * (its turn ended, it waits at the prompt), or is gone. The others are the checks of `Checks`.
 */
export interface Deps extends Checks {
  live: (terminal: string) => boolean;
  agent: (terminal: string) => AgentState;
  /** The turn count of a terminal now. The real check reads it through hc when this is not given. */
  turn?: (terminal: string) => number;
}

/** A running node whose agent is idle and has no answer yet: the driver sends it one message, which is `text`. */
export interface Nudge { id: string; gen: number; terminal: string; path: string; text: string }

export interface GrillView { snap: GrillSnap; nodes: ViewNode[]; cycleDir: string; specPath: string; rounds: number[]; nudges: Nudge[] }
export interface VerifyView { snap: VerifySnap; nodes: ViewNode[]; cycleDir: string; laws: { slug: string; sentence: string }[]; lawsPath: string; specPath: string; nudges: Nudge[] }
export interface ExecView {
  snap: ExecSnap;
  nodes: ViewNode[];
  cycleDir: string;
  plan: PlanLine[] | null;   // null when plan.md is missing or does not parse
  planPath: string;
  laws: { slug: string; sentence: string }[];
  lawsPath: string;
  specPath: string;
  nudges: Nudge[];
}

/** The agent check of the deps: the given `agent`; else, with a given `live`, working or gone from it; else the real check. */
export function agentCheckOf(given: { live?: (terminal: string) => boolean; agent?: (terminal: string) => AgentState }): (terminal: string) => AgentState {
  if (given.agent !== undefined) return given.agent;
  if (given.live !== undefined) {
    const live = given.live;
    return (terminal: string) => (live(terminal) ? "working" : "gone");
  }
  return agentState;
}

/** The text of the message that the driver sends to an idle agent with no answer. */
export const nudgeText = (path: string) =>
  `forge: your output file ${path} is missing or has no STATUS: line. Write it now, with your result, a SUMMARY: line, and STATUS: done or STATUS: failed: <reason> as the last line.`;

/** The text of the message that the driver sends to an idle law-proof agent with no answer: its result file, path. */
export const proofNudgeText = (path: string) =>
  `forge: your result file ${path} is missing or has no VERDICT: line. Write it now, with VERDICT:, MUTATION:, the sections, a SUMMARY: line, and STATUS: done as the last line.`;

/** The detail of the failure of an idle agent that got its message and still has no answer. */
export const IDLE_DETAIL = "the agent ended its turn with no output file";

/** A nudged idle agent that has not answered within this time fails. */
export const NUDGE_LIMIT_MS = 120_000;

/** The nudge of the node's current try: a comment with data.nudged = id after the node's last start, or null. */
export function nudgeOfTry(events: Event[], id: string): { turn: number; at: number } | null {
  let start = -1;
  let nudge = -1;
  events.forEach((e, i) => {
    if (e.kind === "node_start" && e.node === id) start = i;
    if (e.kind === "comment" && e.data?.nudged === id) nudge = i;
  });
  if (nudge <= start) return null;
  const d = events[nudge].data ?? {};
  return { turn: Number(d.turn) || 0, at: Number(d.at) || 0 };
}

/** True when the node got its nudge in its current try. */
export function nudgedThisTry(events: Event[], id: string): boolean {
  return nudgeOfTry(events, id) !== null;
}

/** A nudged idle agent has had its chance when its turn rose after the nudge, or the nudge is 2 minutes old. */
export function nudgeLapsed(nudge: { turn: number; at: number }, turnNow: number, now: number): boolean {
  return turnNow > nudge.turn || now - nudge.at >= NUDGE_LIMIT_MS;
}

type Phase = "grill" | "verify" | "exec";

const CORE_ROLE: Record<string, Role> = {
  grill: "Grill",
  "find-proof": "Find",
  "law-generate": "LawGen",
  "law-proof": "Proof",
  brief: "Brief",
  implement: "Impl",
  check: "Check",
  commit: "Commit",
  triage: "Triage",
};
const STATUS: Record<NodeState["status"], Status> = { pending: "Pending", running: "Running", failed: "Failed", done: "Finished" };
/** The outcome names that the program stores in the node_done event of a node it judged. */
const JUDGED = ["Pass", "More", "Cex", "Fault", "Retry", "GiveUp"];

interface Entry {
  id: string;
  n: number;
  role: string;            // the role name of the node, as node_add gives it
  core: Role;
  slug?: string;           // law-proof: its law
  target?: string;         // triage: the node id it names
  node: NodeState;
  addAt: number;           // the index of its node_add event
}

interface Ctx {
  cycleDir: string;
  phaseDir: string;
  deps: Deps;
  cap: number;
  paused: boolean;
  events: Event[];
  entries: Entry[];
  byId: Map<string, Entry>;
  laws: { slug: string; sentence: string }[];
  grillRounds: number;     // the round limit of the grill phase (mode auto)
}

const readOpt = (file: string): string | null => (existsSync(file) ? readFileSync(file, "utf8") : null);
const filesIn = (dir: string): string[] => (existsSync(dir) ? readdirSync(dir) : []);
const dirsIn = (dir: string): string[] => (existsSync(dir) ? readdirSync(dir, { withFileTypes: true }).filter((d) => d.isDirectory()).map((d) => d.name) : []);

/** Bend's verdict on a LAWS.bend: accepted or not. On a rejection, Bend's output (Bend runs again only then). */
function lawCheckOf(dir: string): { ok: boolean; out: string } {
  if (lawsAccepted(dir)) return { ok: true, out: "" };
  const r = spawnSync(bendBin(), ["LAWS.bend"], {
    cwd: resolve(dir), encoding: "utf8", env: { ...process.env, BEND_NO_TELEMETRY: "1" }, timeout: 10 * 60_000,
  });
  return { ok: false, out: `${r.stdout ?? ""}${r.stderr ?? ""}` };
}

/** The real checks, used when a caller passes none. */
function depsOf(run: Run, given?: Partial<Deps>): Deps {
  const defaults: Deps = {
    live: isLive,
    agent: agentCheckOf(given ?? {}),
    check: (dir: string) => bend(dir).verdict,
    lawCheck: lawCheckOf,
    fileLines: (path: string) => fileLinesIn(run, path),
    isCommit: (hash: string) => codeWorktrees(run).some((w) => spawnSync("git", ["cat-file", "-e", `${hash}^{commit}`], { cwd: w, encoding: "utf8" }).status === 0),
    sha: (path: string) => (existsSync(path) ? createHash("sha256").update(readFileSync(path)).digest("hex") : null),
  };
  return { ...defaults, ...given };
}

/** The number of lines of a file, found in the code worktrees when the path is relative. Null when no file has it. */
function fileLinesIn(run: Run, path: string): number | null {
  const candidates = isAbsolute(path) ? [path] : codeWorktrees(run).map((w) => join(w, path));
  const file = candidates.find((c) => existsSync(c));
  if (file === undefined) return null;
  const text = readFileSync(file, "utf8");
  return text === "" ? 0 : text.split("\n").length - (text.endsWith("\n") ? 1 : 0);
}

/** Load the cycle of a run in one phase. The phase must be the cycle's current phase. */
function load(run: Run, phase: Phase, given?: Partial<Deps>): Ctx {
  const { state, cycleDir } = loadState(run);
  if (state.phase !== phase) throw new Refused(`forge drive runs the ${phase} phase, the cycle is in ${state.phase}`);
  const events = readLines(join(cycleDir, "events.jsonl")).map((l) => JSON.parse(l) as Event);
  const entries: Entry[] = [];
  const byId = new Map<string, Entry>();
  events.forEach((e, addAt) => {
    if (e.kind !== "node_add" || e.node === undefined) return;
    const node = state.nodes.get(e.node);
    if (!node || node.phase !== phase) return;
    if (e.data?.target === "setup") return; // a setup triage of a run from before the install step was removed: skipped, so the old run still loads
    const core = CORE_ROLE[node.role ?? ""];
    if (core === undefined) throw new Refused(`node ${e.node} has no known role: ${node.role ?? "(none)"}`);
    const slug = typeof e.data?.slug === "string" ? e.data.slug : undefined;
    if (core === "Proof" && slug === undefined) throw new Refused(`node ${e.node} is a proof node with no slug`);
    const target = typeof e.data?.target === "string" ? e.data.target : undefined;
    const entry: Entry = { id: e.node, n: entries.length + 1, role: node.role ?? "", core, slug, target, node, addAt };
    entries.push(entry);
    byId.set(entry.id, entry);
  });
  // While a law-generate node runs, the laws are the copy the driver made before its start (verify/laws.r<n>.md),
  // so a half-written laws.md cannot change the list. A running node with no copy has no laws.
  const lastGen = entries.filter((e) => e.core === "LawGen").pop();
  const genCopy = lastGen?.node.status === "running" ? /^laws-r(\d+)$/.exec(lastGen.id) : null;
  const lawsText = lastGen?.node.status === "running"
    ? (genCopy === null ? null : readOpt(join(cycleDir, "verify", `laws.r${genCopy[1]}.md`)))
    : readOpt(join(cycleDir, "verify", "laws.md"));
  const laws = lawsText === null ? [] : specInvariants(lawsText).map((i) => ({ slug: i.slug, sentence: i.sentence }));
  return {
    cycleDir,
    phaseDir: join(cycleDir, phase),
    deps: depsOf(run, given),
    cap: state.cap,
    paused: state.paused,
    events,
    entries,
    byId,
    laws,
    grillRounds: runOptions(run).grillRounds,
  };
}

// The event helpers. An index is the position of an event in events.jsonl; -1 when there is none.

function lastIdx(c: Ctx, pred: (e: Event) => boolean): number {
  for (let i = c.events.length - 1; i >= 0; i--) if (pred(c.events[i])) return i;
  return -1;
}
const startIdx = (c: Ctx, id: string) => lastIdx(c, (e) => e.kind === "node_start" && e.node === id);
// A proof that ended with a gap is done too: its judged event is node_gap (D6).
const doneIdx = (c: Ctx, id: string) => lastIdx(c, (e) => (e.kind === "node_done" || e.kind === "node_gap") && e.node === id);
const doneData = (c: Ctx, id: string): Record<string, unknown> | undefined => {
  const i = doneIdx(c, id);
  return i < 0 ? undefined : c.events[i].data;
};
const msOf = (e: Event) => Date.parse(e.ts);

/** The text of an output file, or null when the file is missing or was written before the node's last start. */
function readFresh(c: Ctx, file: string, id: string): string | null {
  if (!existsSync(file)) return null;
  const at = startIdx(c, id);
  if (at >= 0 && statSync(file).mtimeMs < msOf(c.events[at])) return null;
  return readFileSync(file, "utf8");
}

/** The state of the agent of a running node, or null when the node is not running or has no spawn record. */
function agentOfNode(c: Ctx, e: Entry): AgentState | null {
  if (e.node.status !== "running") return null;
  const info = spawnInfo(c.cycleDir, nodeSpawnId(e.id, e.node.gen));
  return info === null ? null : c.deps.agent(info.terminal);
}

/** The turn count of the terminal of a running node: 0 when it has no spawn record. */
function turnOfNode(c: Ctx, e: Entry): number {
  const info = spawnInfo(c.cycleDir, nodeSpawnId(e.id, e.node.gen));
  return info === null ? 0 : (c.deps.turn ?? terminalTurn)(info.terminal);
}

/** The outcome that the program stored when it judged a done node, or null. */
function judgedOf(c: Ctx, id: string): Outcome | null {
  const o = doneData(c, id)?.outcome;
  if (o === null || typeof o !== "object") return null;
  const kind = (o as { kind?: unknown }).kind;
  if (typeof kind !== "string") return null;
  if (kind === "Broken") {
    const sig = (o as { sig?: unknown }).sig;
    const detail = (o as { detail?: unknown }).detail;
    return typeof sig === "number" ? { kind: "Broken", sig, ...(typeof detail === "string" ? { detail } : {}) } : null;
  }
  return JUDGED.includes(kind) ? ({ kind } as Outcome) : null;
}

/** The outcome of a failed node: the code of its node_fail event (1 is a counterexample), else signature 4. */
function failOutcome(c: Ctx, id: string): Outcome {
  const i = lastIdx(c, (e) => e.kind === "node_fail" && e.node === id);
  const code = i < 0 ? undefined : c.events[i].data?.code;
  const detail = i < 0 ? undefined : c.events[i].data?.detail;
  const extra = typeof detail === "string" ? { detail } : {};
  if (code === 1) return i >= 0 && c.events[i].data?.untestable === true ? { kind: "Cex", untestable: true } : { kind: "Cex" };
  if (typeof code === "number") return { kind: "Broken", sig: code, ...extra };
  return { kind: "Broken", sig: 4, ...extra };
}

/** The outcome of one node (design section 4 and 6). */
function outcomeFor(c: Ctx, e: Entry): Outcome {
  if (e.node.status === "pending") return { kind: "Waiting" };
  if (e.node.skipped) return { kind: "Pass" };
  if (e.node.status === "failed") return failOutcome(c, e.id);
  if (e.node.status === "done") {
    const judged = judgedOf(c, e.id);
    if (judged !== null) return judged;
  }
  const agent = agentOfNode(c, e);
  const input = nodeInput(c, e, agent);
  const base = judgeNode(input, c.deps);
  // An idle agent with no answer: Waiting until the driver's message was sent this try and the nudge has lapsed,
  // then a failure. The grill-me agent waits for the user, so it is never failed for being idle.
  if (base.kind === "Waiting" && agent === "idle" && e.id !== "grill-me") {
    const nudge = nudgeOfTry(c.events, e.id);
    if (nudge !== null && nudgeLapsed(nudge, turnOfNode(c, e), Date.now())) return { kind: "Broken", sig: 6, detail: IDLE_DETAIL };
  }
  return base.kind === "Pass" && unchangedCounterexample(c, e, input.output) ? { kind: "Broken", sig: 3 } : base;
}

/**
 * The outcome of one node's judge. A Refused thrown by a machine check is the outcome of that node alone: Broken 8
 * with the message as the detail. Other errors are not caught.
 */
function judgeNode(input: NodeInput, checks: Checks): Outcome {
  try {
    return outcomeOf(input, checks);
  } catch (err) {
    if (err instanceof Refused) return { kind: "Broken", sig: 8, detail: err.message };
    throw err;
  }
}

/** The running nodes whose agent is idle, has no answer, and got no message yet in this try: the driver nudges them. */
function nudgesOf(c: Ctx): Nudge[] {
  const out: Nudge[] = [];
  for (const e of c.entries) {
    if (e.id === "grill-me" || nudgedThisTry(c.events, e.id) || agentOfNode(c, e) !== "idle") continue;
    if (judgeNode(nodeInput(c, e, "idle"), c.deps).kind !== "Waiting") continue;
    const info = spawnInfo(c.cycleDir, nodeSpawnId(e.id, e.node.gen));
    if (info === null) continue;
    if (e.role === "law-proof" && e.slug !== undefined) {
      const path = join(c.phaseDir, "laws", e.slug, "result.md");
      out.push({ id: e.id, gen: e.node.gen, terminal: info.terminal, path, text: proofNudgeText(path) });
    } else {
      const path = join(c.phaseDir, `${e.id}.md`);
      out.push({ id: e.id, gen: e.node.gen, terminal: info.terminal, path, text: nudgeText(path) });
    }
  }
  return out;
}

/**
 * A fix round (law-generate laws-r<n>, n from 1) must change or weaken every law that has a counterexample. A law whose
 * newest proof failed with a counterexample, and that the round marks `same` or `new`, makes the round fail with
 * signature 3. Without this check the same counterexample would come back.
 */
function unchangedCounterexample(c: Ctx, e: Entry, output: string | null): boolean {
  if (!/^laws-r[1-9]\d*$/.test(e.id) || output === null) return false;
  const marks = lawMarks(output);
  return counterexampleSlugs(c).some((slug) => {
    const mark = marks.get(slug)?.mark;
    return mark === "same" || mark === "new";
  });
}

/** The slugs whose newest proof node failed with a counterexample. */
function counterexampleSlugs(c: Ctx): string[] {
  const slugs = new Set(c.entries.filter((o) => o.core === "Proof" && o.slug !== undefined).map((o) => o.slug as string));
  return [...slugs].filter((slug) => {
    const proofs = c.entries.filter((o) => o.core === "Proof" && o.slug === slug);
    const last = proofs[proofs.length - 1];
    return last.node.status === "failed" && failOutcome(c, last.id).kind === "Cex";
  });
}

/** The slugs whose newest proof node failed as untestable: the model cannot test the law. */
function untestableSlugs(c: Ctx): string[] {
  return counterexampleSlugs(c).filter((slug) => {
    const proofs = c.entries.filter((o) => o.core === "Proof" && o.slug === slug);
    const o = failOutcome(c, proofs[proofs.length - 1].id);
    return o.kind === "Cex" && o.untestable === true;
  });
}

/** The model hash that a done law-generate node stored when it was judged, or null when it stored none. */
function storedModelSha(c: Ctx, id: string): string | null {
  const h = doneData(c, id)?.hashes;
  if (h === null || typeof h !== "object") return null;
  const model = (h as Record<string, unknown>).model;
  return typeof model === "string" && model !== "" ? model : null;
}

/** The input of the judge for one node: its files, read by the rules of the role. `agent` is the state of its agent, or null. */
function nodeInput(c: Ctx, e: Entry, agent: AgentState | null): NodeInput {
  const base = { output: readFresh(c, join(c.phaseDir, `${e.id}.md`), e.id), live: agent !== null && agent !== "gone", idle: agent === "idle" };
  switch (e.role) {
    case "grill": {
      const round = /^grill-r(\d+)$/.exec(e.id);
      // A grill-r<k> node is the last round when k is above the round limit: it must write the recap.
      const last = round !== null && Number(round[1]) > c.grillRounds;
      return { ...base, role: "grill", roundText: round ? readOpt(join(c.phaseDir, `round-${round[1]}.md`)) : null, specText: readOpt(join(c.phaseDir, "SPEC.md")), last };
    }
    case "find-proof": {
      const round = /^find-r(\d+)$/.exec(e.id);
      return { ...base, role: "find-proof", roundText: round ? readOpt(join(c.phaseDir, `round-${round[1]}.md`)) : null };
    }
    case "law-generate": {
      const lawsRoot = join(c.cycleDir, "verify", "laws");
      const prev = c.entries.filter((o) => o.core === "LawGen" && o.addAt < e.addAt && o.node.status === "done").pop();
      const roundOf = /^laws-r(\d+)$/.exec(e.id);
      const round = roundOf ? Number(roundOf[1]) : 0;
      // The copy of laws.md that the driver made before this round started: the changes of the earlier rounds.
      const before = round === 0 ? "" : readOpt(join(c.cycleDir, "verify", `laws.r${round}.md`)) ?? "";
      const modelPath = join(c.cycleDir, "verify", "model", "MODEL.bend");
      const lawFiles = dirsIn(lawsRoot).filter((s) => existsSync(join(lawsRoot, s, "LAWS.bend")));
      return {
        ...base,
        role: "law-generate",
        lawsMd: readOpt(join(c.cycleDir, "verify", "laws.md")),
        specText: readOpt(join(c.cycleDir, "grill", "SPEC.md")),
        modelExists: existsSync(modelPath),
        lawsRoot,
        lawFiles,
        slugsBefore: prev ? [...marksOf(c, prev).keys()] : [],
        round,
        changedBefore: changedLines(before),
        cexSlugs: counterexampleSlugs(c),
        untestableSlugs: untestableSlugs(c),
        modelText: readOpt(modelPath),
        modelSha: c.deps.sha(modelPath),
        prevModelSha: prev ? storedModelSha(c, prev.id) : null,
        lawTexts: lawFiles.map((slug) => ({ slug, text: readOpt(join(lawsRoot, slug, "LAWS.bend")) ?? "" })),
      };
    }
    case "law-proof": {
      const dir = join(c.cycleDir, "verify", "laws", e.slug as string);
      const h = hashesOf(c);
      return {
        ...base,
        role: "law-proof",
        dir,
        modelPath: join(c.cycleDir, "verify", "model", "MODEL.bend"),
        lawsPath: join(dir, "LAWS.bend"),
        stored: { model: h.model, laws: h.laws[e.slug as string] ?? "" },
        result: readFresh(c, join(dir, "result.md"), e.id),
        texts: {
          law: readOpt(join(dir, "LAWS.bend")),
          model: readOpt(join(c.cycleDir, "verify", "model", "MODEL.bend")),
          mutantLaw: readOpt(join(dir, "mutant", "LAWS.bend")),
          mutantModel: readOpt(join(dir, "mutant", "MODEL.bend")),
        },
      };
    }
    case "brief":
      return {
        ...base,
        role: "brief",
        planText: readOpt(join(c.cycleDir, "exec", "plan.md")),
        briefIds: filesIn(join(c.cycleDir, "exec", "briefs")).filter((f) => f.endsWith(".md")).map((f) => f.slice(0, -3)),
      };
    case "implement":
      return { ...base, role: "implement" };
    case "check":
      return { ...base, role: "check", lawSlugs: c.laws.map((l) => l.slug) };
    case "commit":
      return { ...base, role: "commit" };
    case "triage":
      return { ...base, role: "triage" };
    default:
      throw new Refused(`node ${e.id} has no judge rules for role ${e.role}`);
  }
}

/** The marks of a finished law-generate node: its data.marks, else the marks of its output file. */
function marksOf(c: Ctx, e: Entry): Map<string, string> {
  const m = doneData(c, e.id)?.marks;
  if (m !== null && typeof m === "object" && !Array.isArray(m)) return new Map(Object.entries(m as Record<string, string>));
  const text = readOpt(join(c.phaseDir, `${e.id}.md`)) ?? "";
  return new Map([...lawMarks(text)].map(([slug, v]) => [slug, v.mark]));
}

/** The hashes that the newest finished law-generate node stored: the model hash and one hash per law. */
function hashesOf(c: Ctx): { model: string; laws: Record<string, string> } {
  const last = c.entries.filter((o) => o.core === "LawGen" && o.node.status === "done").pop();
  const h = last ? doneData(c, last.id)?.hashes : undefined;
  const obj = h !== null && typeof h === "object" ? (h as Record<string, unknown>) : {};
  const laws = obj.laws !== null && typeof obj.laws === "object" ? (obj.laws as Record<string, string>) : {};
  return { model: typeof obj.model === "string" ? obj.model : "", laws };
}

/**
 * The hashes that the earlier cycle's newest finished law-generate node stored, as the driver copied them into this
 * cycle (a comment with data.keptHashes). Null when that node stored no hashes: then no hash check applies.
 */
function keptHashesOf(c: Ctx): { model: string; laws: Record<string, string> } | null {
  const ev = c.events.filter((e) => e.kind === "comment" && e.data?.keptHashes !== undefined).pop();
  const h = ev?.data?.keptHashes;
  if (h === null || typeof h !== "object") return null;
  const obj = h as Record<string, unknown>;
  const laws = obj.laws !== null && typeof obj.laws === "object" ? (obj.laws as Record<string, string>) : {};
  return { model: typeof obj.model === "string" ? obj.model : "", laws };
}

/** A proof kept from an earlier cycle: laws-r0 and every finished law-generate node mark the law `same`, and its result says PASS. */
function keptProof(c: Ctx, slug: string): Proof | null {
  const r0 = c.byId.get("laws-r0");
  if (r0 === undefined || r0.core !== "LawGen" || r0.node.status !== "done") return null;
  const gens = c.entries.filter((o) => o.core === "LawGen" && o.node.status === "done");
  if (!gens.every((o) => marksOf(c, o).get(slug) === "same")) return null;
  const result = readOpt(join(c.cycleDir, "verify", "laws", slug, "result.md"));
  if (result === null || !/^VERDICT:\s*PASS\s*$/m.test(result)) return null;
  // The files must be the ones the earlier law-generate node stored. Else the proof is not kept.
  const kept = keptHashesOf(c);
  if (kept !== null) {
    const model = c.deps.sha(join(c.cycleDir, "verify", "model", "MODEL.bend"));
    const laws = c.deps.sha(join(c.cycleDir, "verify", "laws", slug, "LAWS.bend"));
    if (model !== kept.model || laws !== (kept.laws[slug] ?? null)) return null;
  }
  return { kind: "Valid", node: 0 };
}

/** The proof of one law: the newest law-proof node of the law, Stale when a later law-generate changed the law. */
function proofOf(c: Ctx, slug: string): Proof {
  const proofs = c.entries.filter((e) => e.core === "Proof" && e.slug === slug);
  const p = proofs[proofs.length - 1];
  if (p === undefined) return keptProof(c, slug) ?? { kind: "NoProof" };
  const start = startIdx(c, p.id);
  const ref = start >= 0 ? start : p.addAt;
  const changed = c.entries.some((o) => {
    if (o.core !== "LawGen" || o.node.status !== "done" || doneIdx(c, o.id) <= ref) return false;
    const mark = marksOf(c, o).get(slug);
    return mark === undefined || mark === "changed" || mark === "weakened";
  });
  if (changed) return { kind: "Stale", node: p.n };
  // A proof stands on the model and the law it was checked against. When either hash differs from the newest law-generate
  // node's, the proof is Stale, whatever the marks say. A done proof with no stored hashes keeps the rule above.
  const proved = p.node.status === "done" ? provedHashesOf(c, p.id) : null;
  if (proved !== null) {
    const now = hashesOf(c);
    if (proved.model !== now.model || proved.law !== (now.laws[slug] ?? "")) return { kind: "Stale", node: p.n };
  }
  return { kind: "Valid", node: p.n };
}

/** The hashes that a done law-proof node stored when it was judged (data.proved), or null when it stored none. */
function provedHashesOf(c: Ctx, id: string): { model: string; law: string } | null {
  const h = doneData(c, id)?.proved;
  if (h === null || typeof h !== "object") return null;
  const obj = h as Record<string, unknown>;
  return typeof obj.model === "string" && typeof obj.law === "string" ? { model: obj.model, law: obj.law } : null;
}

/** A triage node is used when its target started, evolved, or was blocked after the triage ended. */
function triageUsed(c: Ctx, e: Entry): boolean {
  if (e.core !== "Triage" || e.target === undefined) return false;
  const done = doneIdx(c, e.id);
  if (done < 0) return false;
  return c.events.some((ev, i) =>
    i > done && ev.node === e.target && (ev.kind === "node_start" || ev.kind === "node_evolve" || ev.kind === "node_block"));
}

function snapNode(c: Ctx, e: Entry): SnapNode {
  let target = 0;
  if (e.core === "Triage") {
    const t = e.target === undefined ? undefined : c.byId.get(e.target);
    if (t === undefined) throw new Refused(`node ${e.id} is a triage of ${e.target}, which is not a node of this phase`);
    target = t.n;
  }
  const law = e.core === "Proof" ? c.laws.findIndex((l) => l.slug === e.slug) : 0;
  return {
    id: e.n,
    role: e.core,
    law,
    target,
    wave: e.node.wave ?? 0,
    status: STATUS[e.node.status],
    outcome: outcomeFor(c, e),
    fails: e.node.fails,
    same: e.node.sameErr,
    blocked: e.node.blocked,
    used: triageUsed(c, e),
  };
}

/**
 * A proof node whose law is no longer in laws.md. A Finished or Failed one is left out of the snapshot, with any triage
 * node that names it. A Pending or Running one refuses the round: its result has no law to go to.
 */
function goneProof(c: Ctx, e: Entry): boolean {
  if (e.core !== "Proof" || c.laws.some((l) => l.slug === e.slug)) return false;
  if (e.node.status === "pending" || e.node.status === "running") {
    throw new Refused(`proof node ${e.id} is for ${e.slug}, which is not in laws.md; wait for it to end, or remove the run`);
  }
  return true;
}

const snapNodes = (c: Ctx): SnapNode[] => {
  const gone = new Set(c.entries.filter((e) => goneProof(c, e)).map((e) => e.id));
  return c.entries
    .filter((e) => !gone.has(e.id) && !(e.core === "Triage" && e.target !== undefined && gone.has(e.target)))
    .map((e) => snapNode(c, e));
};

const viewNodes = (c: Ctx): ViewNode[] =>
  c.entries.map((e) => ({ id: e.id, n: e.n, role: e.role, slug: e.slug, target: e.target, gen: e.node.gen, wave: e.node.wave }));

/** A recap is valid when the judge of the grill phase accepts it. */
function specOk(text: string | null): boolean {
  return text !== null && recapProblem(text) === null;
}

/** The snapshot of the grill phase (design section 5). */
export function grillView(run: Run, deps?: Partial<Deps>): GrillView {
  const c = load(run, "grill", deps);
  const rounds = filesIn(c.phaseDir)
    .map((name) => /^round-(\d+)\.md$/.exec(name))
    .filter((m): m is RegExpExecArray => m !== null)
    .map((m) => Number(m[1]))
    .filter((k) => roundQuestions(readOpt(join(c.phaseDir, `round-${k}.md`)) ?? "").length > 0)
    .sort((a, b) => a - b);
  // A round is answered when it has no fact question, or when its find node is Finished.
  const answered = rounds.filter((k) => {
    const facts = roundQuestions(readOpt(join(c.phaseDir, `round-${k}.md`)) ?? "").filter((q) => q.kind === "fact");
    return facts.length === 0 || c.byId.get(`find-r${k}`)?.node.status === "done";
  }).length;
  const opts = runOptions(run);
  const snap: GrillSnap = {
    nodes: snapNodes(c),
    cap: c.cap,
    paused: c.paused,
    mode: grillMode(run) === "me" ? "Me" : "Auto",
    asked: rounds.length,
    answered,
    maxRounds: opts.grillRounds,
    spec: specOk(readOpt(join(c.phaseDir, "SPEC.md"))),
  };
  return { snap, nodes: viewNodes(c), cycleDir: c.cycleDir, specPath: join(c.phaseDir, "SPEC.md"), rounds, nudges: nudgesOf(c) };
}

/** The snapshot of the verify phase (design section 5). */
export function verifyView(run: Run, deps?: Partial<Deps>): VerifyView {
  const c = load(run, "verify", deps);
  const gens = c.entries.filter((e) => e.core === "LawGen");
  const newest = gens[gens.length - 1];
  const lawsOk = newest !== undefined && newest.node.status === "done" && c.laws.length > 0
    && c.laws.every((l) => c.deps.lawCheck(join(c.phaseDir, "laws", l.slug)).ok);
  const laws: SnapLaw[] = c.laws.map((l, idx) => ({ idx, proof: proofOf(c, l.slug) }));
  const snap: VerifySnap = {
    nodes: snapNodes(c),
    laws,
    lawsOk,
    cap: c.cap,
    paused: c.paused,
    genRounds: gens.filter((e) => /^laws-r[1-9]\d*$/.test(e.id)).length,
  };
  return { snap, nodes: viewNodes(c), cycleDir: c.cycleDir, laws: c.laws, lawsPath: join(c.phaseDir, "laws.md"), specPath: join(c.cycleDir, "grill", "SPEC.md"), nudges: nudgesOf(c) };
}

/** The snapshot of the exec phase (design section 5). */
export function execView(run: Run, deps?: Partial<Deps>): ExecView {
  const c = load(run, "exec", deps);
  const implDone = c.entries
    .filter((e) => e.core === "Impl" && e.node.status === "done" && doneIdx(c, e.id) >= 0)
    .map((e) => msOf(c.events[doneIdx(c, e.id)]));
  const newestImpl = implDone.length ? Math.max(...implDone) : null;
  const tests = filesIn(c.phaseDir)
    .filter((name) => /^tests-r\d+\.json$/.test(name))
    .some((name) => newestImpl === null || statSync(join(c.phaseDir, name)).mtimeMs >= newestImpl);
  const checks = c.entries.filter((e) => e.core === "Check");
  const newestCheck = checks[checks.length - 1];
  const passed = newestCheck !== undefined && newestCheck.node.status === "done" && outcomeFor(c, newestCheck).kind === "Pass"
    && !c.entries.some((e) => e.core === "Impl" && e.node.status === "done" && doneIdx(c, e.id) > doneIdx(c, newestCheck.id));
  const commits = c.entries.filter((e) => e.core === "Commit");
  const commit = commits[commits.length - 1];
  const report = commit !== undefined && commit.node.status === "done" && doneIdx(c, commit.id) >= 0
    && existsSync(join(c.cycleDir, "report.md"))
    && c.events.some((ev, i) => i > doneIdx(c, commit.id) && ev.kind === "comment" && ev.data?.report === true);
  const snap: ExecSnap = {
    nodes: snapNodes(c),
    cap: c.cap,
    paused: c.paused,
    planned: c.events.some((ev) => ev.kind === "comment" && ev.data?.planned === true),
    tests,
    faults: checks.filter((e) => e.node.status === "done" && outcomeFor(c, e).kind === "Fault").length,
    fixRounds: c.entries.filter((e) => /^fix-r[1-9]\d*$/.test(e.id)).length,
    maxFix: projectFixRounds(run.main),
    passed,
    report,
  };
  const planText = readOpt(join(c.cycleDir, "exec", "plan.md"));
  return {
    snap,
    nodes: viewNodes(c),
    cycleDir: c.cycleDir,
    plan: planText === null ? null : planLines(planText),
    planPath: join(c.phaseDir, "plan.md"),
    laws: c.laws,
    lawsPath: join(c.cycleDir, "verify", "laws.md"),
    specPath: join(c.cycleDir, "grill", "SPEC.md"),
    nudges: nudgesOf(c),
  };
}
