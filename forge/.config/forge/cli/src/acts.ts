import { createHash } from "node:crypto";
import { spawnSync } from "node:child_process";
import { appendFileSync, copyFileSync, cpSync, existsSync, mkdirSync, readdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { appendEvent, cycleDirs, cycleEvents, isLegacyDir, loadState, readLines, Refused, type Run } from "./append";
import { grillMode, oldInputs } from "./agents";
import type { Act, FixKind, SnapNode } from "./core";
import type { Data, Event } from "./events";
import { changedLines, checkLaws, collectSteps, decisionLines, hasSection, idList, invariantSlugs, labelled, lawMarks, mergedChanges, promiseLines, proofSummary, roundQuestions, sigText, specConflicts, specDecisions, specInvariants, specPromises, statusOf, summaryOf, type PlanLine, unreadableStepsOf } from "./facts";
import { codeWorktrees, runMeta, runOptions, updateMeta } from "./repos";
import { refsIndexPath } from "./refs";
import { packageManagerCommand } from "./sources";
import { defaultExec, runTests } from "./setup";
import { closeTerminal, drainQueue, hc, nodeSpawnId, spawnInfo, spawnNode, terminalTurn } from "./spawn";
import { nudgeText, type Deps, type Nudge, type ViewNode } from "./snapshot";
import { briefTask, checkTask, commitTask, findTask, fixTask, grillTask, implTask, lawGenTask, proofTask, reportMd, triageTask, type ReportData } from "./write";

// The actions of the driver (design section 6). The driver (drive.ts) reads the snapshot and asks the core; this
// module runs each action. A node runs through spawnNode. Its output is judged in a later round by the driver.

export type Phase = "grill" | "verify" | "exec";
export interface Followup { id: string; text: string; handled: boolean }

/** The checks and the hooks of the driver. Every check is optional: the real one is the default. */
export interface ActDeps extends Partial<Deps> {
  sleep: (ms: number) => void;
  log: (line: string) => void;
  /** The follow-ups of the run and whether a cycle handled each one. Default: none. */
  followups?: (run: Run) => Followup[];
  /** Starts the route agent for one follow-up. Default: none. */
  startRoute?: (run: Run, followup: Followup) => void;
}

/** The parts of a phase view that the actions read. */
export interface PhaseView {
  snap: { nodes: SnapNode[] };
  nodes: ViewNode[];
  cycleDir: string;
  specPath: string;
  laws?: { slug: string; sentence: string }[];
  lawsPath?: string;
  plan?: PlanLine[] | null;
  planPath?: string;
  rounds?: number[];
  nudges?: Nudge[];
}

/** The context of one round of one phase. */
export interface Ctx {
  run: Run;
  deps: ActDeps;
  phase: Phase;
  mode: "auto" | "me";
  cycleDir: string;
  phaseDir: string;
  nodes: ViewNode[];
  snapNodes: SnapNode[];
  laws: { slug: string; sentence: string }[];
  specPath: string;
  plan: PlanLine[] | null;
  planPath: string;
  rounds: number[];
}

const sha256 = (file: string): string | null => (existsSync(file) ? createHash("sha256").update(readFileSync(file)).digest("hex") : null);
export const readOpt = (file: string): string | null => (existsSync(file) ? readFileSync(file, "utf8") : null);
export const eventsOf = (cycleDir: string): Event[] => cycleEvents(cycleDir);

function lastIndex(ev: Event[], pred: (e: Event) => boolean): number {
  for (let i = ev.length - 1; i >= 0; i--) if (pred(ev[i])) return i;
  return -1;
}

/** The largest number n of ids that match `<prefix>n`, or 0. */
function maxIndex(ids: string[], re: RegExp): number {
  let max = 0;
  for (const id of ids) {
    const m = re.exec(id);
    if (m) max = Math.max(max, Number(m[1]));
  }
  return max;
}

/** The first id `<base><k>` that no node has, from k = 1. */
function freeId(nodes: Map<string, unknown>, base: string): string {
  for (let k = 1; ; k++) {
    const id = `${base}${k}`;
    if (!nodes.has(id)) return id;
  }
}

/** The lines under an exact heading line, up to the next `## ` heading, trimmed. Null when the heading is missing. */
export function sectionText(text: string, heading: string): string | null {
  const lines = text.split("\n");
  const start = lines.findIndex((l) => l.trim() === heading);
  if (start < 0) return null;
  const out: string[] = [];
  for (const l of lines.slice(start + 1)) {
    if (/^## /.test(l)) break;
    out.push(l);
  }
  return out.join("\n").trim();
}

/** One line in a log file of a directory, and on the log: the timestamp, the action, the node, and a detail. */
export function noteIn(dir: string, log: (line: string) => void, action: string, node: string | undefined, detail = ""): void {
  const line = `${new Date().toISOString()} ${action}${node ? ` ${node}` : ""}${detail ? `: ${detail}` : ""}`;
  mkdirSync(dir, { recursive: true });
  appendFileSync(join(dir, "coord-log.md"), `- ${line}\n`);
  log(line);
}

const note = (c: Ctx, action: string, node?: string, detail = "") => noteIn(c.phaseDir, c.deps.log, action, node, detail);

/** The context of one round, from the snapshot of its phase. */
export function ctxOf(run: Run, deps: ActDeps, phase: Phase, view: PhaseView): Ctx {
  return {
    run,
    deps,
    phase,
    mode: grillMode(run),
    cycleDir: view.cycleDir,
    phaseDir: join(view.cycleDir, phase),
    nodes: view.nodes,
    snapNodes: view.snap.nodes,
    laws: view.laws ?? [],
    specPath: view.specPath,
    plan: view.plan ?? null,
    planPath: view.planPath ?? "",
    rounds: view.rounds ?? [],
  };
}

function viewNode(c: Ctx, n: number): ViewNode {
  const v = c.nodes.find((x) => x.n === n);
  if (!v) throw new Refused(`the core named node ${n}, which the snapshot does not have`);
  return v;
}

function snapNodeOf(c: Ctx, n: number): SnapNode {
  const s = c.snapNodes.find((x) => x.id === n);
  if (!s) throw new Refused(`the core named node ${n}, which the snapshot does not have`);
  return s;
}

/** The task file of a node, as the start reads it. */
function writeTask(c: Ctx, id: string, text: string): void {
  mkdirSync(join(c.cycleDir, "tasks"), { recursive: true });
  writeFileSync(join(c.cycleDir, "tasks", `${id}.md`), text);
}

/** The lines that name the newest earlier files of the run. Empty in the first cycle. */
function earlierLines(c: Ctx): string {
  const dirs = cycleDirs(c.run);
  const at = dirs.indexOf(c.cycleDir);
  if (at <= 0) return "";
  const earlier = dirs.slice(0, at).reverse();
  const newest = (rel: string) => earlier.map((d) => join(d, rel)).find((p) => existsSync(p));
  const lines: string[] = [];
  const spec = newest(join("grill", "SPEC.md"));
  if (spec !== undefined) lines.push(`Earlier spec: ${spec}`);
  const laws = newest(join("verify", "laws.md"));
  if (laws !== undefined) lines.push(`Earlier laws: ${laws}`);
  const report = newest("report.md");
  if (report !== undefined) lines.push(`Earlier report: ${report}`);
  return lines.length ? `\nEarlier files of this run:\n${lines.map((l) => `- ${l}`).join("\n")}\n` : "";
}

/** Write the task of a new node: its text, then the earlier files of the run. */
function newTask(c: Ctx, id: string, text: string): void {
  writeTask(c, id, text + earlierLines(c));
}

function addNode(c: Ctx, id: string, role: string, data: Data = {}): void {
  appendEvent(c.run, { kind: "node_add", node: id, data: { role, ...data } });
}

/** The request of a cycle: the first cycle uses context.md; a later cycle uses its follow-up text, else its reason. */
function requestText(c: Ctx): string {
  const cycles = cycleDirs(c.run);
  if (c.cycleDir === cycles[0]) {
    const ctx = readOpt(join(cycles[0], "context.md"));
    return ctx === null ? "(no request text)" : ctx.trim();
  }
  const open = eventsOf(c.cycleDir).find((e) => e.kind === "cycle_open");
  const fuId = open?.data?.followup;
  if (fuId !== undefined && c.deps.followups) {
    const fu = c.deps.followups(c.run).find((f) => f.id === String(fuId));
    if (fu) return fu.text;
  }
  const reason = open?.data?.reason;
  return typeof reason === "string" && reason.trim() !== "" ? reason.trim() : "(no request text)";
}

/** The start of the cycle: `grill` or `exec`, from its cycle_open event. */
function cycleStartOf(c: Ctx): string | undefined {
  const open = eventsOf(c.cycleDir).find((e) => e.kind === "cycle_open");
  return typeof open?.data?.start === "string" ? open.data.start : undefined;
}

/** The base of the run: the base of run.json when set, else the commit that HEAD had when the run started. */
export function baseOf(run: Run): string {
  const m = runMeta(run);
  return String(m.base ?? m.baseCommit ?? "HEAD");
}

/** Store the commit that HEAD has in the first code worktree, when run.json has no baseCommit yet. */
export function ensureBaseCommit(run: Run): void {
  if (runMeta(run).baseCommit) return;
  const worktree = codeWorktrees(run)[0];
  if (worktree === undefined) return;
  const r = spawnSync("git", ["rev-parse", "HEAD"], { cwd: worktree, encoding: "utf8" });
  const head = r.status === 0 ? r.stdout.trim() : "";
  if (head !== "") updateMeta(run, { baseCommit: head });
}

// ---- grill ----

function addGrill(c: Ctx, last: boolean): void {
  const request = requestText(c);
  if (c.mode === "me") {
    addNode(c, "grill-me", "grill");
    newTask(c, "grill-me", grillTask({ mode: "me", round: 1, last: false, request, earlierRounds: [], earlierFinds: [], earlierSpec: null, roundPath: join(c.phaseDir, "round-1.md"), roundDir: c.phaseDir, specPath: c.specPath, inputs: oldInputs(c.run, c.cycleDir) }));
    note(c, "add-grill", "grill-me");
    return;
  }
  const k = maxIndex(c.nodes.map((v) => v.id), /^grill-r(\d+)$/) + 1;
  const id = `grill-r${k}`;
  const earlierRounds = c.rounds.filter((j) => j < k).map((j) => join(c.phaseDir, `round-${j}.md`));
  const earlierFinds = c.rounds.filter((j) => j < k && existsSync(join(c.phaseDir, `find-r${j}.md`))).map((j) => join(c.phaseDir, `find-r${j}.md`));
  addNode(c, id, "grill");
  newTask(c, id, grillTask({ mode: "auto", round: k, last, request, earlierRounds, earlierFinds, earlierSpec: null, roundPath: join(c.phaseDir, `round-${k}.md`), roundDir: c.phaseDir, specPath: c.specPath, inputs: oldInputs(c.run, c.cycleDir) }));
  note(c, "add-grill", id, last ? "last round" : "");
}

function addFind(c: Ctx): void {
  const ids = new Set(c.nodes.map((v) => v.id));
  const k = c.rounds.find((j) => !ids.has(`find-r${j}`));
  if (k === undefined) throw new Refused("no round has no find node");
  const roundPath = join(c.phaseDir, `round-${k}.md`);
  const questions = roundQuestions(readOpt(roundPath) ?? "").filter((q) => q.kind === "fact").map((q) => `Q${q.n} [fact]: ${q.text}`);
  const id = `find-r${k}`;
  addNode(c, id, "find-proof");
  newTask(c, id, findTask({ roundPath, questions }));
  note(c, "add-find", id);
}

/** The terminal of grill-me gets the answer path of a judged find node (mode me). */
function sendAnswers(c: Ctx, id: string): void {
  const me = c.nodes.find((v) => v.id === "grill-me");
  const info = me === undefined ? null : spawnInfo(c.cycleDir, nodeSpawnId("grill-me", me.gen));
  if (info === null) return;
  let line = `forge: the answers for round ${id.slice("find-r".length)} are in ${join(c.phaseDir, `${id}.md`)}`;
  const idx = refsIndexPath(c.run);
  if (idx !== null) line += ` References: ${idx} (read it again: it can have new refs)`;
  hc(["send", info.terminal, line]);
}

// ---- verify ----

/** The number of the next law-generate round: one more than the newest laws-r<n>. */
function nextLawRound(c: Ctx): number {
  return maxIndex(c.nodes.map((v) => v.id), /^laws-r(\d+)$/) + 1;
}

/**
 * A cycle that is not the first starts from the laws, model, and law folders of the newest earlier cycle that has them.
 * The copy goes to this cycle's verify folder. It also keeps the hashes that the earlier cycle's newest finished
 * law-generate node stored (a comment with data.keptHashes), so a kept proof can be checked against them.
 */
function copyEarlierLaws(c: Ctx): void {
  const dirs = cycleDirs(c.run);
  const at = dirs.indexOf(c.cycleDir);
  if (at <= 0) return;
  const prev = dirs.slice(0, at).reverse().find((d) => !isLegacyDir(d) && existsSync(join(d, "verify", "laws.md")));
  if (prev === undefined) return;
  const dest = join(c.cycleDir, "verify");
  mkdirSync(dest, { recursive: true });
  copyFileSync(join(prev, "verify", "laws.md"), join(dest, "laws.md"));
  for (const sub of ["model", "laws"]) {
    const src = join(prev, "verify", sub);
    if (existsSync(src)) cpSync(src, join(dest, sub), { recursive: true });
  }
  const hashes = keptHashesOf(prev);
  // The gaps of the earlier cycle travel with the laws: this cycle has no proof node for them.
  const gaps = proofGapsOf(prev);
  if (hashes !== undefined || gaps.length > 0) {
    appendEvent(c.run, {
      kind: "comment",
      data: {
        text: "laws copied from an earlier cycle",
        ...(hashes !== undefined ? { keptHashes: hashes } : {}),
        ...(gaps.length > 0 ? { proofGaps: gaps } : {}),
      },
    });
  }
}

/** The gaps that an earlier cycle carried into this cycle with its copied laws (see copyEarlierLaws). */
function carriedGapsOf(ev: Event[]): Map<string, { promise: string; reason: string }> {
  const out = new Map<string, { promise: string; reason: string }>();
  for (const e of ev) {
    if (e.kind !== "comment" || !Array.isArray(e.data?.proofGaps)) continue;
    for (const g of e.data.proofGaps as { slug?: unknown; promise?: unknown; reason?: unknown }[]) {
      if (typeof g?.slug === "string") out.set(g.slug, { promise: String(g.promise ?? "(no promise)"), reason: String(g.reason ?? "") });
    }
  }
  return out;
}

/** The hashes of the newest finished law-generate node of a cycle, or undefined when it stored none. */
function keptHashesOf(cycleDir: string): Record<string, unknown> | undefined {
  const ev = eventsOf(cycleDir);
  const roles = new Map<string, string>();
  for (const e of ev) if (e.kind === "node_add" && e.node) roles.set(e.node, String(e.data?.role ?? ""));
  const done = ev.filter((e) => e.kind === "node_done" && e.node !== undefined && roles.get(e.node) === "law-generate" && e.data?.hashes !== undefined).pop();
  const h = done?.data?.hashes;
  return h !== null && typeof h === "object" ? (h as Record<string, unknown>) : undefined;
}

function addLawGen(c: Ctx, fix: FixKind): void {
  const anyGen = c.nodes.some((v) => v.role === "law-generate");
  const n = anyGen ? maxIndex(c.nodes.map((v) => v.id), /^laws-r(\d+)$/) + 1 : 0;
  const id = `laws-r${n}`;
  mkdirSync(c.phaseDir, { recursive: true });
  if (n === 0) copyEarlierLaws(c);
  // The laws the round starts from: a copy, so a half-written laws.md cannot change the list while the round runs.
  if (existsSync(join(c.phaseDir, "laws.md"))) copyFileSync(join(c.phaseDir, "laws.md"), join(c.phaseDir, `laws.r${n}.md`));
  const fixesDir = join(c.phaseDir, "fixes");
  // A fix file of an untestable law goes to the untestable list, not to the stories: its text is the ## Blocked section.
  const invariants = specInvariants(readOpt(join(c.phaseDir, "laws.md")) ?? "");
  const stories: string[] = [];
  const untestable: { slug: string; promise: string; blocked: string }[] = [];
  for (const f of existsSync(fixesDir) ? readdirSync(fixesDir).filter((f) => f.endsWith(`-r${n}.md`)).sort() : []) {
    const text = readOpt(join(fixesDir, f)) ?? "";
    if (!/^VERDICT:\s*UNTESTABLE\s*$/m.test(text)) {
      stories.push(join(fixesDir, f));
      continue;
    }
    const slug = f.slice(0, -`-r${n}.md`.length);
    untestable.push({
      slug,
      promise: idList(invariants.find((i) => i.slug === slug)?.promise ?? "")[0] ?? "(no promise)",
      blocked: sectionText(text, "## Blocked") ?? "(no Blocked text)",
    });
  }
  const earlierResults = c.laws.map((l) => join(c.phaseDir, "laws", l.slug, "result.md")).filter((p) => existsSync(p));
  addNode(c, id, "law-generate");
  const currentLaws = join(c.phaseDir, "laws.md");
  const priorLaws = join(c.phaseDir, `laws.r${n}.md`);
  newTask(c, id, lawGenTask({
    specPath: c.specPath,
    round: n,
    fixKind: fix,
    stories,
    untestable,
    earlierResults,
    lawsPath: currentLaws,
    currentLawsPath: existsSync(priorLaws) ? priorLaws : null,
    modelPath: join(c.phaseDir, "model", "MODEL.bend"),
    lawsRoot: join(c.phaseDir, "laws"),
  }));
  note(c, "add-law-gen", id, fix);
}

/** The id of a proof node for a slug, at most 41 characters (design of the proof ids, unchanged). */
function proofId(c: Ctx, slug: string): string {
  const nodes = loadState(c.run).state.nodes;
  const owner = new Map<string, string>();
  for (const e of eventsOf(c.cycleDir)) {
    if (e.kind === "node_add" && e.node && e.data?.role === "law-proof") owner.set(e.node, String(e.data.slug));
  }
  const full = `prove-${slug}`;
  const first = full.slice(0, 41);
  if (!nodes.has(first)) return first;
  if (owner.get(first) !== slug) {
    for (let n = 1; ; n++) {
      const digits = String(n);
      const id = `${first.slice(0, 41 - digits.length)}${digits}`;
      if (!nodes.has(id)) return id;
    }
  }
  for (let k = 1; ; k++) {
    const suffix = `-c${k}`;
    const id = `${full.slice(0, 41 - suffix.length).replace(/-+$/, "")}${suffix}`;
    if (!nodes.has(id)) return id;
  }
}

function addProof(c: Ctx, law: number): void {
  const inv = c.laws[law];
  if (!inv) throw new Refused(`the core named law ${law}, which the spec does not have`);
  const id = proofId(c, inv.slug);
  const folder = join(c.phaseDir, "laws", inv.slug);
  mkdirSync(folder, { recursive: true });
  addNode(c, id, "law-proof", { slug: inv.slug });
  newTask(c, id, proofTask({ slug: inv.slug, lawFolder: folder, modelPath: join(c.phaseDir, "model", "MODEL.bend"), specPath: c.specPath }));
  note(c, "add-prove", id, inv.slug);
}

// ---- exec ----

/** The proof gaps of a cycle: for each law whose newest proof ended with a gap. */
export function proofGapsOf(cycleDir: string): { slug: string; promise: string; reason: string }[] {
  const ev = eventsOf(cycleDir);
  const carried = carriedGapsOf(ev);
  const out: { slug: string; promise: string; reason: string }[] = [];
  for (const inv of specInvariants(readOpt(join(cycleDir, "verify", "laws.md")) ?? "")) {
    const proofs = ev.filter((e) => e.kind === "node_add" && e.data?.role === "law-proof" && e.data?.slug === inv.slug && e.node !== undefined);
    const newest = proofs[proofs.length - 1]?.node;
    if (newest === undefined) {
      // No proof in this cycle (an exec cycle copied the laws): the gap of the earlier cycle still counts.
      const c = carried.get(inv.slug);
      if (c !== undefined) out.push({ slug: inv.slug, promise: c.promise, reason: c.reason });
      continue;
    }
    const gap = ev.filter((e) => e.kind === "node_gap" && e.node === newest).pop();
    if (gap === undefined) continue;
    out.push({ slug: inv.slug, promise: idList(inv.promise ?? "")[0] ?? "(no promise)", reason: String(gap.data?.reason ?? "") });
  }
  return out;
}

/** One gap as the brief and check tasks name it. */
const gapLine = (g: { slug: string; promise: string; reason: string }): string => `Proof gap: ${g.slug} (promise ${g.promise}): ${g.reason}`;

/** The reason of a proof gap: the ## Blocked text of its newest result, else the detail of its failure. */
function proofReason(c: Ctx, v: ViewNode, detail: string | undefined): string {
  const result = readOpt(join(c.phaseDir, "laws", v.slug ?? "", "result.md")) ?? "";
  const blocked = sectionText(result, "## Blocked") ?? "";
  const text = (blocked.trim() !== "" ? blocked : detail ?? "").split("\n").map((l) => l.trim()).filter((l) => l !== "").join(" ");
  return text === "" ? "(no reason given)" : text;
}

/** A proof that cannot be proven ends done with a gap. The program stores the reason and the hashes it was checked against. */
function gapNode(c: Ctx, v: ViewNode, reason: string): void {
  const sha = c.deps.sha ?? sha256;
  appendEvent(c.run, {
    kind: "node_gap",
    node: v.id,
    data: {
      outcome: { kind: "Pass" },
      summary: `${v.slug}: gap: ${reason}`,
      reason,
      gap: true,
      proved: { model: sha(join(c.phaseDir, "model", "MODEL.bend")) ?? "", law: sha(join(c.phaseDir, "laws", v.slug ?? "", "LAWS.bend")) ?? "" },
    },
  });
  note(c, "gap", v.id, reason);
}

function addBrief(c: Ctx): void {
  // A cycle that starts at exec has no laws of its own: they come from the newest earlier cycle, before the brief.
  if (cycleStartOf(c) === "exec") copyEarlierLaws(c);
  const laws = specInvariants(readOpt(join(c.cycleDir, "verify", "laws.md")) ?? "");
  mkdirSync(join(c.phaseDir, "briefs"), { recursive: true });
  addNode(c, "brief", "brief");
  newTask(c, "brief", briefTask({
    specPath: c.specPath,
    lawsPath: join(c.cycleDir, "verify", "laws.md"),
    lawFolders: laws.map((l) => join(c.cycleDir, "verify", "laws", l.slug)),
    earlierReportPath: null,
    briefsDir: join(c.phaseDir, "briefs"),
    planPath: c.planPath,
    worktrees: codeWorktrees(c.run),
    gaps: proofGapsOf(c.cycleDir).map(gapLine),
    packageManagers: codeWorktrees(c.run).map((w) => ({ worktree: w, command: packageManagerCommand(w) })),
  }));
  note(c, "add-brief", "brief");
}

function addImpls(c: Ctx): void {
  if (c.plan === null) throw new Refused("the plan does not parse");
  const existing = loadState(c.run).state.nodes;
  for (const p of c.plan) {
    const id = `impl-${p.id}`;
    if (existing.has(id)) continue; // a crash after this node was added: its node is kept
    addNode(c, id, "implement", { wave: p.wave, files: p.files });
    newTask(c, id, implTask({ briefPath: join(c.phaseDir, "briefs", `${p.id}.md`), laws: p.laws, lawsPath: join(c.cycleDir, "verify", "laws.md") }));
  }
  appendEvent(c.run, { kind: "comment", data: { text: `plan: ${c.plan.length} implement nodes added`, planned: true } });
  note(c, "add-impls", undefined, `${c.plan.length} nodes`);
}

function addFix(c: Ctx): void {
  const k = maxIndex(c.nodes.map((v) => v.id), /^fix-r(\d+)$/) + 1;
  const id = `fix-r${k}`;
  const base = Math.max(0, ...c.nodes.filter((v) => v.role === "implement" && !/^fix-r\d+$/.test(v.id)).map((v) => v.wave ?? 0));
  const check = [...c.nodes].reverse().find((v) => v.role === "check");
  if (check === undefined) throw new Refused("a fix needs a check node");
  const checkPath = join(c.phaseDir, `${check.id}.md`);
  const faults = sectionText(readOpt(checkPath) ?? "", "## Faults") ?? "(no faults listed)";
  addNode(c, id, "implement", { wave: base + k, files: [] });
  newTask(c, id, fixTask({ faults, checkPath }));
  note(c, "add-fix", id);
}

/** Runs the test and typecheck commands of the run. The file is numbered as the next check. */
function runTestsAct(c: Ctx): void {
  const k = c.nodes.filter((v) => v.role === "check").length + 1;
  runTests(c.run, { exec: defaultExec }, join(c.phaseDir, `tests-r${k}.json`), join(c.phaseDir, `tests-r${k}`));
  note(c, "run-tests", undefined, `tests-r${k}.json`);
}

function addCheck(c: Ctx): void {
  const k = c.nodes.filter((v) => v.role === "check").length + 1;
  const id = `check-r${k}`;
  addNode(c, id, "check");
  newTask(c, id, checkTask({
    specPath: c.specPath,
    lawsPath: join(c.cycleDir, "verify", "laws.md"),
    planPath: c.planPath,
    testsPath: join(c.phaseDir, `tests-r${k}.json`),
    baseCommit: baseOf(c.run),
    worktrees: codeWorktrees(c.run),
    gaps: proofGapsOf(c.cycleDir).map(gapLine),
  }));
  note(c, "add-check", id);
}

function addCommit(c: Ctx): void {
  const check = [...c.nodes].reverse().find((v) => v.role === "check");
  if (check === undefined) throw new Refused("a commit needs a check node");
  addNode(c, "commit", "commit");
  newTask(c, "commit", commitTask({ planPath: c.planPath, checkPath: join(c.phaseDir, `${check.id}.md`), worktrees: codeWorktrees(c.run) }));
  note(c, "add-commit", "commit");
}

// ---- judge, fail, start, triage ----

function judgeDone(c: Ctx, n: number): void {
  const v = viewNode(c, n);
  const output = readOpt(join(c.phaseDir, `${v.id}.md`)) ?? "";
  // A law-proof node judged from its result.md (no STATUS line in its output): the result is its answer.
  const resultPath = v.role === "law-proof" && v.slug !== undefined && statusOf(output) === null ? join(c.phaseDir, "laws", v.slug, "result.md") : null;
  const summary = resultPath !== null ? proofSummary(readOpt(resultPath) ?? "", v.slug ?? "") : summaryOf(output);
  const data: Data = { outcome: snapNodeOf(c, n).outcome, summary };
  if (v.role === "law-generate") {
    const sha = c.deps.sha ?? sha256;
    data.marks = Object.fromEntries([...lawMarks(output)].map(([slug, m]) => [slug, m.mark]));
    data.hashes = {
      model: sha(join(c.phaseDir, "model", "MODEL.bend")) ?? "",
      laws: Object.fromEntries(invariantSlugs(readOpt(join(c.phaseDir, "laws.md")) ?? "").map((slug) => [slug, sha(join(c.phaseDir, "laws", slug, "LAWS.bend")) ?? ""])),
    };
  }
  // A proof is checked against the model and the law of its slug as they are now: the hashes go with its done event.
  if (v.role === "law-proof" && v.slug !== undefined) {
    const sha = c.deps.sha ?? sha256;
    data.proved = {
      model: sha(join(c.phaseDir, "model", "MODEL.bend")) ?? "",
      law: sha(join(c.phaseDir, "laws", v.slug, "LAWS.bend")) ?? "",
    };
  }
  appendEvent(c.run, { kind: "node_done", node: v.id, data });
  closeTerminal(c.cycleDir, nodeSpawnId(v.id, v.gen));
  drainQueue(c.run);
  note(c, "done", v.id, summary);
  if (c.phase === "grill" && c.mode === "me" && /^find-r\d+$/.test(v.id)) sendAnswers(c, v.id);
}

/** Failures of one node after which the program adds a notice comment: at 4, 8, 12, and so on (D8). */
const NOTICE_EVERY = 4;

/** The text of the notice for a node that has failed `fails` times since the user last decided, or null when there is none. */
export function noticeText(id: string, fails: number): string | null {
  return fails > 0 && fails % NOTICE_EVERY === 0 ? `notice: node ${id} failed ${fails} times` : null;
}

function judgeFail(c: Ctx, n: number, code: number): void {
  const v = viewNode(c, n);
  if (code === 1 && v.slug !== undefined) {
    // The story of this counterexample stays, so the next law round can read it.
    const fixes = join(c.phaseDir, "fixes");
    mkdirSync(fixes, { recursive: true });
    copyFileSync(join(c.phaseDir, "laws", v.slug, "result.md"), join(fixes, `${v.slug}-r${nextLawRound(c)}.md`));
  }
  let sig: string;
  try {
    sig = sigText(code, v.slug);
  } catch (e) {
    throw new Refused(e instanceof Error ? e.message : String(e));
  }
  const outcome = snapNodeOf(c, n).outcome;
  const detail = outcome.kind === "Broken" ? outcome.detail : undefined;
  const untestable = outcome.kind === "Cex" && outcome.untestable === true;
  // D6: the second UNVERIFIED of one proof ends it with a gap. The first one is a failure, and the proof starts again.
  if (v.role === "law-proof" && v.slug !== undefined && code === 7 && eventsOf(c.cycleDir).some((e) => e.kind === "node_fail" && e.node === v.id && e.data?.code === 7)) {
    gapNode(c, v, proofReason(c, v, detail));
    closeTerminal(c.cycleDir, nodeSpawnId(v.id, v.gen));
    drainQueue(c.run);
    return;
  }
  appendEvent(c.run, { kind: "node_fail", node: v.id, data: { sig, code, ...(detail !== undefined ? { detail } : {}), ...(untestable ? { untestable: true } : {}) } });
  closeTerminal(c.cycleDir, nodeSpawnId(v.id, v.gen));
  drainQueue(c.run);
  note(c, "fail", v.id, detail ? `${sig}: ${detail}` : sig);
  // D6: a proof that reaches its retry limit ends with a gap. A counterexample at the limit is not a gap: it stops the run.
  if (v.role === "law-proof" && v.slug !== undefined && code !== 1 && loadState(c.run).state.nodes.get(v.id)?.blocked === true) {
    gapNode(c, v, proofReason(c, v, detail));
  }
  // D8: every NOTICE_EVERY-th failure of one node leaves a notice. It does not stop the run.
  const fails = loadState(c.run).state.nodes.get(v.id)?.fails ?? 0;
  const notice = noticeText(v.id, fails);
  if (notice !== null) appendEvent(c.run, { kind: "comment", data: { text: notice, notice: true, node: v.id, fails } });
}

/** The detail of the newest node_fail event of a node, or undefined. */
function lastDetail(ev: Event[], id: string): string | undefined {
  const i = lastIndex(ev, (e) => e.kind === "node_fail" && e.node === id);
  const d = i < 0 ? undefined : ev[i].data?.detail;
  return typeof d === "string" ? d : undefined;
}

/** A signature with its detail after `: `, when there is a detail. */
function withDetail(sig: string, detail: string | undefined): string {
  return detail ? `${sig}: ${detail}` : sig;
}

function evolve(c: Ctx, n: number): void {
  const v = viewNode(c, n);
  appendEvent(c.run, { kind: "node_evolve", node: v.id });
  note(c, "evolve", v.id);
}

function blockNode(c: Ctx, n: number): void {
  const v = viewNode(c, n);
  const triage = [...c.nodes].reverse().find((t) => t.role === "triage" && t.target === v.id);
  const out = triage ? readOpt(join(c.phaseDir, `${triage.id}.md`)) : null;
  const blockLine = out === null ? undefined : out.split("\n").find((l) => l.startsWith("BLOCK:"));
  const why = blockLine !== undefined ? blockLine.slice("BLOCK:".length).trim() : loadState(c.run).state.nodes.get(v.id)?.lastSig ?? "(no signature)";
  appendEvent(c.run, { kind: "node_block", node: v.id });
  // D6: a proof that a triage blocks ends with a gap, not with a stop.
  if (v.role === "law-proof" && v.slug !== undefined) {
    gapNode(c, v, proofReason(c, v, why));
    return;
  }
  appendEvent(c.run, { kind: "comment", data: { text: `blocked: ${v.id} needs you: ${why}` } });
  note(c, "block", v.id, why);
}

function addTriage(c: Ctx, n: number): void {
  const target = viewNode(c, n);
  const nodes = loadState(c.run).state.nodes;
  const id = freeId(nodes, "triage-");
  const st = nodes.get(target.id);
  addNode(c, id, "triage", { target: target.id });
  const screens = join(c.cycleDir, ".spawn");
  const spawnId = nodeSpawnId(target.id, target.gen);
  const screen = existsSync(screens)
    ? readdirSync(screens).filter((f) => f.startsWith(`${spawnId}-`) && f.endsWith(".screen.txt")).sort().pop()
    : undefined;
  newTask(c, id, triageTask({
    node: target.id,
    role: target.role,
    taskPath: join(c.cycleDir, "tasks", `${target.id}.md`),
    outputPath: join(c.phaseDir, `${target.id}.md`),
    screenPath: screen === undefined ? null : join(screens, screen),
    sig: withDetail(st?.lastSig ?? "(none)", lastDetail(eventsOf(c.cycleDir), target.id)),
    fails: st?.fails ?? 0,
  }));
  note(c, "add-triage", id, `target ${target.id}`);
}

/** The task of a RETRY triage that is judged and used: its `## Task` section. Null when there is none to use. */
function triageRetryTask(c: Ctx, id: string, ev: Event[], lastStart: number): string | null {
  for (const t of [...c.nodes].reverse()) {
    if (t.role !== "triage" || t.target !== id) continue;
    const done = lastIndex(ev, (e) => e.kind === "node_done" && e.node === t.id);
    if (done < 0 || lastStart > done) continue;
    const out = readOpt(join(c.phaseDir, `${t.id}.md`));
    if (out === null || !out.split("\n").some((l) => l.startsWith("RETRY:"))) continue;
    const task = sectionText(out, "## Task");
    if (task === null || task === "") throw new Refused(`triage ${t.id} says RETRY but has no ## Task section`);
    // The first line is fixed, so the task never starts with "-" (the terminal command could read it as a flag).
    return `Task from the triage of an earlier failed try:\n\n${task}\n`;
  }
  return null;
}

/**
 * Keep the output of an earlier try as <id>.try<k>.md. A law-proof node also keeps its result as result.try<k>.md, and
 * its proof files PROOF.bend, cex/, and mutant/ as PROOF.try<k>.bend, cex.try<k>, and mutant.try<k>, so a new try
 * rests on no file of an earlier one. k is the number of earlier starts.
 */
function keepOldTry(c: Ctx, v: ViewNode, starts: number): void {
  if (starts === 0) return;
  const out = join(c.phaseDir, `${v.id}.md`);
  if (existsSync(out)) renameSync(out, join(c.phaseDir, `${v.id}.try${starts}.md`));
  if (v.role === "law-proof" && v.slug !== undefined) {
    const folder = join(c.phaseDir, "laws", v.slug);
    for (const [from, to] of [["result.md", `result.try${starts}.md`], ["PROOF.bend", `PROOF.try${starts}.bend`], ["cex", `cex.try${starts}`], ["mutant", `mutant.try${starts}`]]) {
      if (existsSync(join(folder, from))) renameSync(join(folder, from), join(folder, to));
    }
  }
}

function startNode(c: Ctx, n: number): void {
  const v = viewNode(c, n);
  const ev = eventsOf(c.cycleDir);
  const lastStart = lastIndex(ev, (e) => e.kind === "node_start" && e.node === v.id);
  let task = triageRetryTask(c, v.id, ev, lastStart);
  if (task === null) {
    const base = readOpt(join(c.cycleDir, "tasks", `${v.id}.md`));
    if (base === null) throw new Refused(`node ${v.id} has no task file to start again`);
    const failAt = lastIndex(ev, (e) => e.kind === "node_fail" && e.node === v.id);
    task = failAt > lastStart ? `${base}\nThe last try failed: ${withDetail(String(ev[failAt].data?.sig), lastDetail(ev, v.id))}\n` : base;
  }
  keepOldTry(c, v, ev.filter((e) => e.kind === "node_start" && e.node === v.id).length);
  writeTask(c, v.id, task);
  spawnNode(c.run, v.role, v.id, task);
  note(c, "start", v.id);
}

// ---- report, end ----

/** The first line of the `## Use case` section, or the first non-empty line of the file, cut to 200 characters. */
function storyLine(text: string): string {
  const source = sectionText(text, "## Use case") ?? text;
  const line = source.split("\n").map((l) => l.trim()).find((l) => l !== "") ?? "(no story)";
  return line.length > 200 ? `${line.slice(0, 197)}...` : line;
}

/** Builds report.md from the files and events of the cycle, then writes it. `stopReason` is set when the run stopped. */
export function writeReportFile(cycleDir: string, stopReason: string | null): void {
  const ev = eventsOf(cycleDir);
  const where = new Map<string, { role: string; phase: string }>();
  for (const e of ev) if (e.kind === "node_add" && e.node) where.set(e.node, { role: String(e.data?.role ?? ""), phase: e.phase });
  const outputOf = (id: string) => join(cycleDir, where.get(id)?.phase ?? "exec", `${id}.md`);
  const idsOf = (role: string) => [...where].filter(([, w]) => w.role === role).map(([id]) => id);
  const lastOf = (role: string) => idsOf(role).pop();

  // The changed decisions and promises: the newest laws.md holds the changes of every fix round.
  const lawsText = readOpt(join(cycleDir, "verify", "laws.md")) ?? "";
  const specText = readOpt(join(cycleDir, "grill", "SPEC.md")) ?? "";
  const changes = mergedChanges(changedLines(lawsText));
  const changedPromises: ReportData["changedPromises"] = changes
    .filter((c) => c.id.startsWith("P"))
    .map((c) => ({ id: c.id, sentence: c.sentence, was: c.was, why: c.whys.join("; ") }));
  const changedRules: ReportData["changedRules"] = changes
    .filter((c) => c.id.startsWith("D"))
    .map((c) => ({ id: c.id, sentence: c.sentence, isNew: c.isNew, why: c.whys.join("; ") }));
  // A laws.md of an earlier form has no ## Promises section: its laws come from an earlier cycle, with no promise or decision lists.
  const earlierLaws = lawsText !== "" && !hasSection(lawsText, /^Promises$/i);

  const decisions = specDecisions(specText).map((d) => ({
    id: d.id,
    text: d.sentence,
    reference: d.ref ?? d.agentReason ?? "none",
    agent: d.ref === null,
  }));
  const pLines = promiseLines(lawsText);
  const promises: ReportData["promises"] = specPromises(specText).map((p) => ({
    id: p.id,
    sentence: p.sentence,
    laws: pLines.find((l) => l.id === p.id)?.slugs ?? [],
  }));

  const checkId = lastOf("check");
  const checkText = checkId === undefined ? "" : readOpt(outputOf(checkId)) ?? "";
  const laws = specInvariants(readOpt(join(cycleDir, "verify", "laws.md")) ?? "").map((inv) => {
    const result = readOpt(join(cycleDir, "verify", "laws", inv.slug, "result.md")) ?? "";
    const line = checkLaws(checkText).find((l) => l.slug === inv.slug);
    return {
      slug: inv.slug,
      sentence: inv.sentence,
      verdict: ((v) => (v === "UNTESTABLE" ? "untestable" : v))(/^VERDICT:\s*(\S+)\s*$/m.exec(result)?.[1] ?? "NOT VERIFIED"),
      mutation: /^MUTATION:\s*(.+?)\s*$/m.exec(result)?.[1] ?? "n/a",
      codeLine: line === undefined ? "n/a" : `${line.path}:${line.line}`,
    };
  });

  const commitId = lastOf("commit");
  const commitText = commitId === undefined ? "" : readOpt(outputOf(commitId)) ?? "";
  const hash = /\b([0-9a-f]{7,40})\b/.exec(sectionText(commitText, "## Commit") ?? "")?.[1];
  const commit = hash ?? (commitText.includes("nothing to commit") ? "nothing to commit" : null);

  const lawLines = decisionLines(lawsText);
  const notModelled: ReportData["notModelled"] = earlierLaws ? [] : specDecisions(specText).flatMap((d) => {
    const line = lawLines.find((l) => l.id === d.id);
    if (line !== undefined && line.state === "modelled") return [];
    return [{ id: d.id, reason: line?.reason ?? "no line in ## Decisions" }];
  });

  // The steps of every node: a role may write a step the user must do (D7), and each one reaches the report.
  const stepTexts = [...where.keys()].map((id) => readOpt(outputOf(id)) ?? "");
  const steps = collectSteps(stepTexts);
  const stepsText = steps.length > 0 ? null : stepTexts.map((t) => unreadableStepsOf(t)).filter((t): t is string => t !== null).join("\n") || null;

  const data: ReportData = {
    changedPromises,
    changedRules,
    decisions,
    promises,
    laws,
    notModelled,
    earlierLaws,
    review: sectionText(checkText, "## Review") ?? "",
    tests: sectionText(checkText, "## Tests") ?? "",
    testsNotRun: testsNotRunOf(checkText),
    proofGaps: proofGapsOf(cycleDir),
    conflicts: specConflicts(specText),
    fixRounds: idsOf("implement").filter((id) => /^fix-r\d+$/.test(id)).length,
    steps,
    stepsText,
    commit,
    stopReason,
  };
  writeFileSync(join(cycleDir, "report.md"), reportMd(data));
}

/**
 * The reason of a `TESTS: not run: <reason>` line of a check output. A list dash and bold or code marks are allowed.
 * Null when no such line has a reason.
 */
export function testsNotRunOf(checkText: string): string | null {
  for (const line of checkText.split("\n")) {
    const value = labelled(line, "TESTS");
    if (value === null || !value.startsWith("not run:")) continue;
    const reason = value.slice("not run:".length).trim();
    return reason === "" ? null : reason;
  }
  return null;
}

function writeReportAct(c: Ctx): void {
  writeReportFile(c.cycleDir, null);
  appendEvent(c.run, { kind: "comment", data: { text: "report written", report: true } });
  note(c, "report", undefined, join(c.cycleDir, "report.md"));
}

function endPhase(c: Ctx): void {
  appendEvent(c.run, { kind: "phase_done" });
  note(c, "end-phase", undefined);
}

/** Stops the run: a comment `blocked: <reason>`, and report.md with the reason. */
export function stopRun(run: Run, cycleDir: string, reason: string): void {
  appendEvent(run, { kind: "comment", data: { text: `blocked: ${reason}` } });
  writeReportFile(cycleDir, reason);
}

/**
 * The cause of a core Stop, in this order: a blocked node of the phase (its id, its failures, its last signature and
 * detail); the newest check, when the exec phase has faults left after the fix rounds; else the plain reason of the phase.
 */
export function stopCause(run: Run, cycleDir: string, phase: Phase): string {
  const { state } = loadState(run);
  const ev = eventsOf(cycleDir);
  // A law whose newest proof ended untestable: the model cannot test it, and the run stops for it. It wins only when no other
  // node of the phase is blocked, since a blocked node is another stop. A real counterexample at its limit is a blocked node
  // too, so the same check covers it.
  if (phase === "verify") {
    const newestProof = new Map<string, string>();
    for (const e of ev) if (e.kind === "node_add" && e.node && e.data?.role === "law-proof") newestProof.set(String(e.data.slug), e.node);
    const untestable = [...newestProof].filter(([, id]) => {
      const fails = ev.filter((e) => e.kind === "node_fail" && e.node === id);
      return fails.length > 0 && fails[fails.length - 1].data?.untestable === true;
    });
    if (untestable.length > 0) {
      const ids = new Set(untestable.map(([, id]) => id));
      const otherBlocked = [...state.nodes].some(([id, n]) => n.blocked && n.phase === phase && !ids.has(id));
      if (!otherBlocked) return `law ${untestable[0][0]} cannot be tested by the model`;
    }
  }
  for (const [id, n] of state.nodes) {
    if (!n.blocked || n.phase !== phase) continue;
    return `node ${id} is blocked after ${n.fails} failures: last signature ${withDetail(n.lastSig ?? "(none)", lastDetail(ev, id))}`;
  }
  if (phase === "exec") {
    const check = [...state.nodes.keys()].filter((id) => /^check-r\d+$/.test(id)).pop();
    if (check !== undefined) return `the check still finds faults after the fix rounds: see ${join(cycleDir, "exec", `${check}.md`)}`;
  }
  if (phase === "exec") return "the check still finds faults after the fix rounds";
  if (phase === "verify") return "a law still has a counterexample and no agent slot is free";
  return "the grill phase has no next step";
}

/** Runs one action of the core. Wait and Stop are run by the driver. */
export function runAct(c: Ctx, act: Act): void {
  switch (act.kind) {
    case "JudgeDone": return judgeDone(c, act.node);
    case "JudgeFail": return judgeFail(c, act.node, act.sig);
    case "Evolve": return evolve(c, act.node);
    case "Block": return blockNode(c, act.node);
    case "Start": return startNode(c, act.node);
    case "AddTriage": return addTriage(c, act.target);
    case "AddGrill": return addGrill(c, act.last);
    case "AddFind": return addFind(c);
    case "AddLawGen": return addLawGen(c, act.fix);
    case "AddProof": return addProof(c, act.law);
    case "AddBrief": return addBrief(c);
    case "AddImpls": return addImpls(c);
    case "AddFix": return addFix(c);
    case "RunTests": return runTestsAct(c);
    case "AddCheck": return addCheck(c);
    case "AddCommit": return addCommit(c);
    case "WriteReport": return writeReportAct(c);
    case "EndPhase": return endPhase(c);
    case "Wait":
    case "Stop":
      throw new Refused(`${act.kind} is run by the driver, not by an action`);
  }
}

// ---- nudges ----

/**
 * Sends the nudge to a running node whose agent is idle and has no answer. The nudge is recorded first, as a comment
 * with data.nudged = the node id, the terminal's turn, and the time. A send that fails still counts as sent: the
 * node then fails once the nudge lapses (snapshot.ts nudgeLapsed).
 */
export function nudgeNode(run: Run, log: (line: string) => void, cycleDir: string, id: string, gen: number, path: string, text: string = nudgeText(path)): void {
  const info = spawnInfo(cycleDir, nodeSpawnId(id, gen));
  if (info === null) return;
  const starts = eventsOf(cycleDir).filter((e) => e.kind === "node_start" && e.node === id).length;
  appendEvent(run, { kind: "comment", data: { text: `nudged ${id}`, nudged: id, gen, starts, turn: terminalTurn(info.terminal), at: Date.now() } });
  const sent = hc(["send", info.terminal, text]).code === 0;
  noteIn(dirname(path), log, "nudge", id, sent ? "" : "the send failed");
}

