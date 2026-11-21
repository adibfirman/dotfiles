import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { cycleDirs, loadState, readLines, type Run } from "./append";
import type { Data, Event } from "./events";
import { runMeta, runOptions, updateMeta, type RepoEntry } from "./repos";

// The gate of a run: the user's (the default), or an approver agent's (forge init --gate agent). The approver
// runs as the last node of verify (approve-r<k>, role approver) and writes verify/approve-r<k>.md with its
// verdict on the first line. An agent gate goes back to the user by the rules in gateOwner.

/** How many times the approver may send a spec back (FIX or REGRILL) in one run before the gate is the user's. */
export const GATE_SEND_BACKS = 2;

export type Verdict = "APPROVE" | "FIX" | "REGRILL";

/** The data of the newest node_done event of each node of a cycle. A node judged by the program stores its outcome there. */
function judgedData(cycleDir: string): Map<string, Data> {
  const out = new Map<string, Data>();
  for (const l of readLines(join(cycleDir, "events.jsonl"))) {
    const e = JSON.parse(l) as Event;
    if (e.kind === "node_done" && e.node) out.set(e.node, e.data ?? {});
  }
  return out;
}

const OUTCOME_VERDICT: Record<string, Verdict> = { Approved: "APPROVE", SendFix: "FIX", Regrill: "REGRILL" };

/**
 * The approver outputs of one cycle, oldest first: the node id, the file, and the verdict. The verdict is the outcome
 * stored in the node_done event of the node, when it has one; else the VERDICT on the first line of the file.
 */
export function approverVerdicts(cycleDir: string): { node: string; file: string; verdict: Verdict | null }[] {
  const dir = join(cycleDir, "verify");
  if (!existsSync(dir)) return [];
  const judged = judgedData(cycleDir);
  const round = (name: string) => Number(/^approve-r(\d+)\.md$/.exec(name)![1]);
  return readdirSync(dir).filter((n) => /^approve-r\d+\.md$/.test(n)).sort((a, b) => round(a) - round(b)).map((n) => {
    const node = n.replace(/\.md$/, "");
    const stored = judged.get(node)?.outcome;
    const first = readFileSync(join(dir, n), "utf8").split("\n")[0] ?? "";
    const fromFile = (/^VERDICT:\s*(APPROVE|FIX|REGRILL)\s*$/.exec(first)?.[1] as Verdict | undefined) ?? null;
    const fromEvent = typeof stored === "string" ? OUTCOME_VERDICT[stored] : undefined;
    return { node, file: join(dir, n), verdict: fromEvent ?? fromFile };
  });
}

/** The marks a spec-fix node stored in its node_done event, or null when the event has none. */
function storedMarks(data: Data | undefined): Record<string, unknown> | null {
  const m = data?.marks;
  return m !== null && typeof m === "object" && !Array.isArray(m) ? (m as Record<string, unknown>) : null;
}

/**
 * The invariants a spec-fix node of this cycle marked weakened. A judged fix counts by the marks in its node_done
 * event; a fix without marks in its event counts by its file (`- <slug>: weakened` in verify/fix-*.md), as before.
 */
export function weakenedInvariants(cycleDir: string): string[] {
  const dir = join(cycleDir, "verify");
  const judged = judgedData(cycleDir);
  const slugs = new Set<string>();
  for (const data of judged.values()) {
    for (const [slug, mark] of Object.entries(storedMarks(data) ?? {})) if (mark === "weakened") slugs.add(slug);
  }
  if (!existsSync(dir)) return [...slugs];
  for (const n of readdirSync(dir).filter((x) => /^fix-.*\.md$/.test(x))) {
    if (storedMarks(judged.get(n.replace(/\.md$/, ""))) !== null) continue;
    for (const m of readFileSync(join(dir, n), "utf8").matchAll(/^- ([a-z0-9][a-z0-9-]*): weakened\b/gm)) slugs.add(m[1]);
  }
  return [...slugs];
}

/** The weakened invariants an approver output accepts: the `- <slug>: accept` lines of its `## Weakened` section. */
export function acceptedWeakenings(file: string): string[] {
  return acceptedIn(readFileSync(file, "utf8"));
}

/** The accepted weakened invariants of an approver output text. */
export function acceptedIn(text: string): string[] {
  const lines = text.split("\n");
  const start = lines.findIndex((l) => /^## Weakened\s*$/.test(l));
  if (start < 0) return [];
  const slugs: string[] = [];
  for (const l of lines.slice(start + 1)) {
    if (/^## /.test(l)) break;
    const m = /^- ([a-z0-9][a-z0-9-]*): accept\b/.exec(l);
    if (m) slugs.push(m[1]);
  }
  return slugs;
}

/** The accepted weakened invariants an approver node stored in its node_done event, or null when the event has none. */
export function storedAccepted(cycleDir: string, node: string): string[] | null {
  const a = judgedData(cycleDir).get(node)?.accepted;
  return Array.isArray(a) ? a.map(String) : null;
}

/**
 * Who holds the gate of the current cycle, and why it is the user's when the run asked for an agent gate: the
 * approver sent the spec back GATE_SEND_BACKS times in this run, the newest approver output says APPROVE but
 * does not accept every weakened invariant, the user skipped a node of the cycle, or an agent added a repo that
 * the user did not confirm yet. A weakened invariant that no approver judged yet stays the agent's: the approver
 * reviews it.
 */
export function gateOwner(run: Run): { owner: "me" | "agent"; why: string | null } {
  if (runOptions(run).gate !== "agent") return { owner: "me", why: null };
  const sentBack = cycleDirs(run).flatMap(approverVerdicts).filter((v) => v.verdict === "FIX" || v.verdict === "REGRILL").length;
  if (sentBack >= GATE_SEND_BACKS) return { owner: "me", why: `the approver sent the spec back ${sentBack} times` };
  const { state, cycleDir } = loadState(run);
  const weakened = weakenedInvariants(cycleDir);
  if (weakened.length) {
    const verdicts = approverVerdicts(cycleDir);
    const last = verdicts[verdicts.length - 1];
    const accepted = last?.verdict === "APPROVE" ? (storedAccepted(cycleDir, last.node) ?? acceptedWeakenings(last.file)) : null;
    const open = accepted ? weakened.filter((s) => !accepted.includes(s)) : [];
    if (open.length) return { owner: "me", why: `the approver did not accept the weakening of ${open.join(", ")}` };
  }
  const skipped = [...state.nodes.values()].filter((n) => n.skipped).map((n) => n.id);
  if (skipped.length) return { owner: "me", why: `not verified, skipped: ${skipped.join(", ")}` };
  const repos = ((runMeta(run).repos ?? []) as RepoEntry[]).filter((r) => r.by === "agent").map((r) => r.name);
  if (repos.length) return { owner: "me", why: `an agent added the repo ${repos.join(", ")}` };
  return { owner: "agent", why: null };
}

/** Who approved the spec in the current cycle ("user" or "agent"), or null when this cycle has no approval. */
export function approvedBy(run: Run): "user" | "agent" | null {
  const { cycleDir } = loadState(run);
  const e = readLines(join(cycleDir, "events.jsonl")).map((l) => JSON.parse(l)).reverse().find((x) => x.kind === "approved");
  return e ? (e.data?.by === "agent" ? "agent" : "user") : null;
}

/** The user approved: the repos an agent added are confirmed now. */
export function confirmRepos(run: Run) {
  const repos = (runMeta(run).repos ?? []) as RepoEntry[];
  if (repos.some((r) => r.by === "agent")) updateMeta(run, { repos: repos.map((r) => (r.by === "agent" ? { ...r, by: "user" } : r)) });
}
