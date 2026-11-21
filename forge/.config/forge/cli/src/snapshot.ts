import { existsSync, readFileSync, readdirSync, statSync } from "node:fs";
import { join } from "node:path";
import type { Proof, Role, Snap, SnapNode, Status } from "./core";
import { loadState, readLines, type Run } from "./append";
import { gateOwner } from "./gate";
import { Refused, type Event, type NodeState } from "./events";
import { bend } from "./bend";
import { fixMarks, outcomeOf, specInvariants, type NodeFiles, type Outcome } from "./facts";
import { isLive, nodeSpawnId, spawnInfo } from "./spawn";

// The state of the verify phase as one value (design section 6). The core decides from this value. Nothing here
// writes a file or starts a program: the machine check and the terminal check are passed in through Deps.

export interface VerifyNode { id: string; n: number; role: string; slug?: string; target?: string; gen: number }
export interface VerifyView {
  snap: Snap;
  nodes: VerifyNode[];                       // in snapshot order; n is the core id (from 1)
  invariants: { slug: string; sentence: string }[];   // index = the core's invariant index
  specPath: string;                          // the working spec
  cycleDir: string;
}
export interface Deps {
  live: (terminal: string) => boolean;                       // default: isLive
  check: (dir: string) => "PASS" | "FAIL" | "ERROR";         // default: (dir) => bend(dir).verdict
}

type FileRole = NodeFiles["role"];

const isFileRole = (r: string | undefined): r is FileRole =>
  r === "proof-writer" || r === "spec-fix" || r === "approver" || r === "triage";

const CORE_ROLE: Record<FileRole, Role> = { "proof-writer": "Prove", "spec-fix": "Fix", approver: "Approve", triage: "Triage" };
const STATUS: Record<NodeState["status"], Status> = { pending: "Pending", running: "Running", failed: "Failed", done: "Finished" };

// The outcomes that the program stores in the node_done event of a node it judged (drive.ts, judgeDone).
const JUDGED = ["Pass", "FixOk", "NeedsGrill", "Approved", "SendFix", "Regrill", "Retry", "GiveUp"];

interface Entry {
  id: string;            // the node id
  n: number;             // the core id, from 1
  fixNo?: number;        // spec-fix: its place among the spec-fix nodes of the cycle, from 1
  role: FileRole;
  slug?: string;         // proof-writer: its invariant
  target?: string;       // triage: the node id it names
  node: NodeState;
}

const str = (v: unknown): string | undefined => (typeof v === "string" ? v : undefined);

/** The snapshot of the verify phase of the current cycle (design section 6). */
export function verifyView(run: Run, deps?: Partial<Deps>): VerifyView {
  const live = deps?.live ?? isLive;
  const check = deps?.check ?? ((dir: string) => bend(dir).verdict);

  const { state, cycleDir } = loadState(run);
  if (state.phase !== "verify") throw new Refused(`forge drive runs the verify phase, the cycle is in ${state.phase}`);
  const events = readLines(join(cycleDir, "events.jsonl")).map((l) => JSON.parse(l) as Event);
  const lastIndex = (pred: (e: Event) => boolean): number => {
    for (let i = events.length - 1; i >= 0; i--) if (pred(events[i])) return i;
    return -1;
  };
  const verifyDir = join(cycleDir, "verify");
  const readOpt = (file: string): string | null => (existsSync(file) ? readFileSync(file, "utf8") : null);

  // The verify nodes, in node_add order. A node with another role is ignored.
  const entries: Entry[] = [];
  for (const e of events) {
    if (e.kind !== "node_add" || !e.node) continue;
    const node = state.nodes.get(e.node);
    const role = str(e.data?.role);
    if (!node || node.phase !== "verify" || !isFileRole(role)) continue;
    const slug = str(e.data?.slug);
    const target = str(e.data?.target);
    if (role === "proof-writer" && slug === undefined) throw new Refused(`node ${e.node} is a proof node with no slug`);
    if (role === "triage" && target === undefined) throw new Refused(`node ${e.node} is a triage node with no target`);
    const fixNo = role === "spec-fix" ? entries.filter((x) => x.role === "spec-fix").length + 1 : undefined;
    entries.push({
      id: e.node,
      n: entries.length + 1,
      fixNo,
      role,
      slug: role === "proof-writer" ? slug : undefined,
      target: role === "triage" ? target : undefined,
      node,
    });
  }
  const byId = new Map(entries.map((e) => [e.id, e] as const));

  // The slugs of the spec before a fix: the newest verify/SPEC.r<k>.md, else grill/SPEC.draft.md.
  const grillDraft = join(cycleDir, "grill", "SPEC.draft.md");
  const rounds = existsSync(verifyDir)
    ? readdirSync(verifyDir).map((n) => /^SPEC\.r(\d+)\.md$/.exec(n)).filter((m): m is RegExpExecArray => m !== null).map((m) => Number(m[1]))
    : [];
  const newestRound = rounds.length ? Math.max(...rounds) : 0;
  const beforeText = readOpt(newestRound > 0 ? join(verifyDir, `SPEC.r${newestRound}.md`) : grillDraft);
  // The slugs of the spec before fix k: its own copy verify/SPEC.r<k>.md. The newest copy only when that copy is missing.
  const slugsBefore = (k: number): string[] => {
    const text = readOpt(join(verifyDir, `SPEC.r${k}.md`)) ?? beforeText;
    return text === null ? [] : specInvariants(text).map((i) => i.slug);
  };

  // The working spec and its invariants. While a spec fix runs, the invariants come from the copy saved before it
  // (verify/SPEC.r<k>.md), so a half-written draft cannot break the snapshot.
  const verifyDraft = join(verifyDir, "SPEC.draft.md");
  const specPath = existsSync(verifyDraft) ? verifyDraft : grillDraft;
  const fixRunning = entries.some((e) => e.role === "spec-fix" && e.node.status === "running");
  const listPath = fixRunning && newestRound > 0 ? join(verifyDir, `SPEC.r${newestRound}.md`) : specPath;
  const listText = readOpt(listPath);
  const invariants = listText === null ? [] : specInvariants(listText);

  const invIdx = (e: Entry): number => {
    const i = invariants.findIndex((v) => v.slug === e.slug);
    if (i < 0) throw new Refused(`node ${e.id} proves ${e.slug}, which is not an invariant of ${specPath}`);
    return i;
  };
  const targetNum = (e: Entry): number => {
    const t = entries.find((o) => o.id === e.target);
    if (!t) throw new Refused(`node ${e.id} is a triage of ${e.target}, which is not a verify node`);
    return t.n;
  };

  // The files of one node, for outcomeOf. A running node reads a file only when it was written at or after its last start:
  // a file from an earlier try is not its answer.
  const lastStartOf = (id: string): number | null => {
    const i = lastIndex((ev) => ev.kind === "node_start" && ev.node === id);
    return i < 0 ? null : Date.parse(events[i].ts);
  };
  const freshRead = (file: string, e: Entry): string | null => {
    if (e.node.status !== "running") return readOpt(file);
    const at = lastStartOf(e.id);
    if (at === null || !existsSync(file) || statSync(file).mtimeMs >= at) return readOpt(file);
    return null;
  };
  // The draft of a spec fix counts only when it was written at or after the last start of that fix.
  const draftFresh = (e: Entry): boolean => {
    if (!existsSync(verifyDraft)) return false;
    const at = lastStartOf(e.id);
    return at === null || statSync(verifyDraft).mtimeMs >= at;
  };
  const isLiveNode = (e: Entry): boolean => {
    if (e.node.status !== "running") return false;
    const info = spawnInfo(cycleDir, nodeSpawnId(e.id, e.node.gen));
    return info !== null && live(info.terminal);
  };
  const filesOf = (e: Entry): NodeFiles => {
    const base = { role: e.role, output: freshRead(join(verifyDir, `${e.id}.md`), e), live: isLiveNode(e) };
    if (e.role === "proof-writer") {
      const modelDir = join(verifyDir, "models", e.slug as string);
      return { ...base, slug: e.slug, modelDir, result: freshRead(join(modelDir, "result.md"), e) };
    }
    if (e.role === "spec-fix") return { ...base, specDraftExists: draftFresh(e), slugsBefore: slugsBefore(e.fixNo ?? 0) };
    return base;
  };

  // The outcome of a node (design section 4 for the files, section 6 for failed and skipped nodes).
  const failOutcome = (id: string): Outcome => {
    const i = lastIndex((ev) => ev.kind === "node_fail" && ev.node === id);
    const code = i < 0 ? undefined : events[i].data?.code;
    if (code === 1) return { kind: "Cex" };
    if (typeof code === "number") return { kind: "Broken", sig: code };
    return { kind: "Broken", sig: 4 };
  };
  // The outcome stored when the program judged a done node: data.outcome of its last node_done event, or null.
  const judgedOutcome = (id: string): Outcome | null => {
    const i = lastIndex((ev) => ev.kind === "node_done" && ev.node === id);
    const name = i < 0 ? undefined : events[i].data?.outcome;
    return typeof name === "string" && JUDGED.includes(name) ? ({ kind: name } as Outcome) : null;
  };
  // A running node is read from its files. A done node is read from its event; its files are read only when the event has no outcome.
  const outcomeFor = (e: Entry): Outcome => {
    if (e.node.status === "pending") return { kind: "Waiting" };
    if (e.node.status === "failed") return failOutcome(e.id);
    if (e.role === "proof-writer" && e.node.skipped) return { kind: "Pass" };
    if (e.node.status === "done") {
      const judged = judgedOutcome(e.id);
      if (judged !== null) return judged;
    }
    return outcomeOf(filesOf(e), check);
  };

  const triageUsed = (e: Entry): boolean => {
    if (e.target === undefined) return false;
    const done = lastIndex((ev) => ev.kind === "node_done" && ev.node === e.id);
    if (done < 0) return false;
    return events.some((ev, i) =>
      i > done && ev.node === e.target && (ev.kind === "node_start" || ev.kind === "node_evolve" || ev.kind === "node_block"));
  };

  const snapNodes: SnapNode[] = entries.map((e) => ({
    id: e.n,
    role: CORE_ROLE[e.role],
    inv: e.role === "proof-writer" ? invIdx(e) : 0,
    target: e.role === "triage" ? targetNum(e) : 0,
    status: STATUS[e.node.status],
    outcome: outcomeFor(e),
    fails: e.node.fails,
    same: e.node.sameErr,
    blocked: e.node.blocked,
    used: triageUsed(e),
  }));

  // The marks of a judged fix: the marks in its node_done event, else the marks of its output file.
  const marksOf = (ev: Event): ReadonlyMap<string, string> => {
    const m = ev.data?.marks;
    if (m !== null && typeof m === "object" && !Array.isArray(m)) return new Map(Object.entries(m as Record<string, string>));
    return fixMarks(readOpt(join(verifyDir, `${ev.node}.md`)) ?? "");
  };

  // The proof of one invariant: its newest Prove node, and whether a later fix made it stale.
  const proofOf = (slug: string): Proof => {
    const p = [...entries].reverse().find((e) => e.role === "proof-writer" && e.slug === slug);
    if (!p) return { kind: "NoProof" };
    const start = lastIndex((ev) => ev.kind === "node_start" && ev.node === p.id);
    if (start < 0) return { kind: "Valid", node: p.n };
    let fix: Event | undefined;
    for (let i = start + 1; i < events.length; i++) {
      const ev = events[i];
      if (ev.kind === "node_done" && ev.node !== undefined && byId.get(ev.node)?.role === "spec-fix") fix = ev;
    }
    if (fix === undefined) return { kind: "Valid", node: p.n };
    const mark = marksOf(fix).get(slug);
    const stale = p.node.status === "failed" || mark === undefined || mark === "changed" || mark === "weakened";
    return stale ? { kind: "Stale", node: p.n } : { kind: "Valid", node: p.n };
  };
  const invs = invariants.map((inv, idx) => ({ idx, proof: proofOf(inv.slug) }));

  // The verdict: the newest finished approver, unless a spec fix was added after its end.
  const approvers = entries.filter((e) => e.role === "approver" && e.node.status === "done");
  const newestApprover = approvers[approvers.length - 1];
  let verdict: Outcome | null = null;
  if (newestApprover) {
    const end = lastIndex((ev) => (ev.kind === "node_done" || ev.kind === "node_skip") && ev.node === newestApprover.id);
    const fixAfter = events.some((ev, i) => i > end && ev.kind === "node_add" && ev.data?.role === "spec-fix");
    if (!fixAfter) verdict = outcomeFor(newestApprover);
  }

  // The fix rounds: the nodes fix-r1, fix-r2, ... (fix-r0 is the fix of a gate comment, not a round).
  const fixRounds = events.filter((ev) => ev.kind === "node_add" && /^fix-r[1-9]\d*$/.test(ev.node ?? "")).length;

  const lastDone = lastIndex((ev) => ev.kind === "node_done");
  const lastWritten = lastIndex((ev) => ev.kind === "comment" && ev.data?.written === true);
  const written = lastDone >= 0 && lastWritten > lastDone;

  const owner: "Me" | "Agent" = gateOwner(run).owner === "agent" ? "Agent" : "Me";

  const snap: Snap = { nodes: snapNodes, invs, cap: state.cap, paused: state.paused, owner, verdict, fixRounds, written };
  return {
    snap,
    nodes: entries.map((e) => ({ id: e.id, n: e.n, role: e.role, slug: e.slug, target: e.target, gen: e.node.gen })),
    invariants,
    specPath,
    cycleDir,
  };
}
