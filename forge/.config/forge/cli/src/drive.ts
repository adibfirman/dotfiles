import { appendFileSync, copyFileSync, existsSync, mkdirSync, readdirSync, readFileSync, renameSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { appendEvent, currentCycleDir, cycleDirs, loadState, readLines, Refused, type Run } from "./append";
import { approve, followups, startCoordinator } from "./agents";
import { bend } from "./bend";
import { verifyNext, type Act, type FixKind } from "./core";
import type { Data, Event } from "./events";
import { fixMarks, sigText, statusOf, summaryOf } from "./facts";
import { acceptedIn, gateOwner } from "./gate";
import { closeTerminal, drainQueue, isLive, nodeSpawnId, spawnNode } from "./spawn";
import { verifyView, type Deps, type VerifyNode, type VerifyView } from "./snapshot";
import { agentDecisions, approveTask, fixTask, gateBlock, gateSpecMd, proveTask, summaryMd, triageTask, type FixStory, type InvRow } from "./write";

// `forge drive`: the program that runs the verify phase. Each round it takes the snapshot (snapshot.ts), asks the
// Bend core what to do (core.ts), and runs each action with the functions of the CLI (design section 7). It never
// writes events.jsonl itself.

export interface DriveDeps extends Deps { sleep: (ms: number) => void; log: (line: string) => void }

const WAIT_STEP_MS = 5_000;
const WAIT_MS = 60_000;          // one round waits at most this long for an answer; the loop then runs the next round
const NO_PROGRESS_ROUNDS = 5;     // the same actions this many rounds in a row, with no event added
const REFUSED_STEP_MS = 5_000;   // a refused round is tried again after this pause
const REFUSED_ROUNDS = 60;       // 60 x 5 s = 5 minutes of refused rounds in a row, with no event added

interface Ctx { run: Run; deps: DriveDeps; view: VerifyView; cycleDir: string; verifyDir: string; waitSteps: number }

function withDefaults(deps?: Partial<DriveDeps>): DriveDeps {
  return {
    live: deps?.live ?? isLive,
    check: deps?.check ?? ((dir: string) => bend(dir).verdict),
    sleep: deps?.sleep ?? ((ms: number) => Bun.sleepSync(ms)),
    log: deps?.log ?? ((line: string) => console.log(line)),
  };
}

const readOpt = (file: string): string | null => (existsSync(file) ? readFileSync(file, "utf8") : null);
const eventsOf = (cycleDir: string): Event[] => readLines(join(cycleDir, "events.jsonl")).map((l) => JSON.parse(l) as Event);
export const eventCount = (run: Run): number => readLines(join(currentCycleDir(run), "events.jsonl")).length;

function lastIndex(ev: Event[], pred: (e: Event) => boolean): number {
  for (let i = ev.length - 1; i >= 0; i--) if (pred(ev[i])) return i;
  return -1;
}

const lineOf = (text: string, prefix: string): string | undefined => text.split("\n").find((l) => l.startsWith(prefix));

/** The lines under an exact heading line, up to the next `## ` heading, trimmed. Null when the heading is missing. */
function sectionText(text: string, heading: string): string | null {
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

const countMatching = (nodes: ReadonlyMap<string, unknown>, re: RegExp): number => [...nodes.keys()].filter((k) => re.test(k)).length;

/** The node of the snapshot with core id n. */
function nodeNum(c: Ctx, n: number): VerifyNode {
  const v = c.view.nodes.find((x) => x.n === n);
  if (!v) throw new Refused(`the core named verify node ${n}, which the snapshot does not have`);
  return v;
}

const snapOf = (c: Ctx, n: VerifyNode) => c.view.snap.nodes.find((s) => s.id === n.n);

function note(c: Ctx, action: string, node: string | undefined, detail = ""): void {
  const line = `${new Date().toISOString()} ${action}${node ? ` ${node}` : ""}${detail ? `: ${detail}` : ""}`;
  mkdirSync(c.verifyDir, { recursive: true });
  appendFileSync(join(c.verifyDir, "coord-log.md"), `- ${line}\n`);
  c.deps.log(line);
}

function writeTask(c: Ctx, id: string, text: string): void {
  mkdirSync(join(c.cycleDir, "tasks"), { recursive: true });
  writeFileSync(join(c.cycleDir, "tasks", `${id}.md`), text);
}

/**
 * The id of a new proof node for a slug, at most 41 characters. The first node of a slug is prove-<slug>, cut to 41
 * characters. A later node of the same slug gets prove-<slug>-c<k>, with the slug cut to fit. When the cut id belongs
 * to another slug, the last characters are replaced by a short number until the id is free.
 */
function proofId(c: Ctx, slug: string): string {
  const nodes = loadState(c.run).state.nodes;
  const owner = new Map<string, string>();
  for (const e of eventsOf(c.cycleDir)) {
    if (e.kind === "node_add" && e.node && e.data?.role === "proof-writer") owner.set(e.node, String(e.data.slug));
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

function newestScreen(c: Ctx, spawnId: string): string | null {
  const dir = join(c.cycleDir, ".spawn");
  if (!existsSync(dir)) return null;
  const names = readdirSync(dir).filter((n) => n.startsWith(`${spawnId}-`) && n.endsWith(".screen.txt")).sort();
  return names.length ? join(dir, names[names.length - 1]) : null;
}

function summaryLine(c: Ctx, id: string): string {
  const text = readOpt(join(c.verifyDir, `${id}.md`));
  return text === null ? "" : `SUMMARY: ${summaryOf(text)}`;
}

function newestFixSummary(c: Ctx): string {
  for (const v of [...c.view.nodes].reverse()) {
    if (v.role !== "spec-fix") continue;
    const text = readOpt(join(c.verifyDir, `${v.id}.md`));
    if (text !== null) return summaryOf(text);
  }
  return "(no summary)";
}

// ---- actions ----

/** What the program keeps of a judged node: its outcome and summary, the marks of a fix, the accepted weakenings of an approver. */
function judgedData(c: Ctx, n: VerifyNode): Data {
  const text = readOpt(join(c.verifyDir, `${n.id}.md`)) ?? "";
  const data: Data = { outcome: snapOf(c, n)?.outcome.kind, summary: summaryOf(text) };
  if (n.role === "spec-fix") data.marks = Object.fromEntries(fixMarks(text));
  if (n.role === "approver") data.accepted = acceptedIn(text);
  return data;
}

function judgeDone(c: Ctx, n: VerifyNode): void {
  appendEvent(c.run, { kind: "node_done", node: n.id, data: judgedData(c, n) });
  closeTerminal(c.cycleDir, nodeSpawnId(n.id, n.gen));
  drainQueue(c.run);
  note(c, "done", n.id, summaryLine(c, n.id));
}

function judgeFail(c: Ctx, n: VerifyNode, code: number): void {
  const sig = sigText(code, n.slug);
  if (code === 1) {
    // The story of this counterexample stays, so the next round of the model does not replace it.
    const fixes = join(c.verifyDir, "fixes");
    mkdirSync(fixes, { recursive: true });
    copyFileSync(join(c.verifyDir, "models", n.slug ?? "", "result.md"), join(fixes, `${n.slug}-r${c.view.snap.fixRounds + 1}.md`));
  }
  appendEvent(c.run, { kind: "node_fail", node: n.id, data: { sig, code } });
  closeTerminal(c.cycleDir, nodeSpawnId(n.id, n.gen));
  drainQueue(c.run);
  note(c, "fail", n.id, sig);
}

function evolve(c: Ctx, n: VerifyNode): void {
  appendEvent(c.run, { kind: "node_evolve", node: n.id });
  note(c, "evolve", n.id);
}

function blockNode(c: Ctx, n: VerifyNode): void {
  const triage = [...c.view.nodes].reverse().find((t) => t.role === "triage" && t.target === n.id);
  const out = triage ? readOpt(join(c.verifyDir, `${triage.id}.md`)) : null;
  const blockLine = out === null ? undefined : lineOf(out, "BLOCK:");
  const why = blockLine !== undefined ? blockLine.slice("BLOCK:".length).trim() : loadState(c.run).state.nodes.get(n.id)?.lastSig ?? "(no signature)";
  appendEvent(c.run, { kind: "node_block", node: n.id });
  appendEvent(c.run, { kind: "comment", data: { text: `blocked: ${n.id} needs you: ${why}` } });
  note(c, "block", n.id, why);
}

/** The task of a triage retry: the `## Task` section of the newest unused RETRY triage of this node, or null. */
function triageRetryTask(c: Ctx, id: string, ev: Event[], lastStart: number): string | null {
  for (const t of [...c.view.nodes].reverse()) {
    if (t.role !== "triage" || t.target !== id) continue;
    const done = lastIndex(ev, (e) => e.kind === "node_done" && e.node === t.id);
    if (done < 0 || lastStart > done) continue; // a start after the triage answer means it is used
    const out = readOpt(join(c.verifyDir, `${t.id}.md`));
    if (out === null || lineOf(out, "RETRY:") === undefined) continue;
    const task = sectionText(out, "## Task");
    if (task === null || task === "") throw new Refused(`triage ${t.id} says RETRY but has no ## Task section`);
    // The first line is fixed, so the task never starts with "-" (the terminal command could read it as a flag).
    return `Task from the triage of an earlier failed try:\n\n${task}\n`;
  }
  return null;
}

function newestSpecFixAfter(c: Ctx, ev: Event[], lastStart: number): boolean {
  const fixIds = new Set(c.view.nodes.filter((v) => v.role === "spec-fix").map((v) => v.id));
  return lastStart >= 0 && ev.some((e, i) => i > lastStart && e.kind === "node_done" && fixIds.has(e.node ?? ""));
}

function proofTask(c: Ctx, n: VerifyNode, ev: Event[], lastStart: number): string {
  const slug = n.slug ?? "";
  const idx = c.view.invariants.findIndex((v) => v.slug === slug);
  if (idx < 0) throw new Refused(`node ${n.id} proves ${slug}, which is not an invariant of ${c.view.specPath}`);
  const inv = c.view.invariants[idx];
  let reason: string | undefined;
  const failAt = lastIndex(ev, (e) => e.kind === "node_fail" && e.node === n.id);
  if (newestSpecFixAfter(c, ev, lastStart)) reason = `The spec changed: ${newestFixSummary(c)}`;
  else if (failAt >= 0 && failAt > lastStart) reason = `The last try failed: ${String(ev[failAt].data?.sig)}`;
  return proveTask({ slug, line: `${idx + 1}. ${slug}: ${inv.sentence}`, specPath: c.view.specPath, modelDir: join(c.verifyDir, "models", slug), note: reason });
}

function startNode(c: Ctx, n: VerifyNode): void {
  const ev = eventsOf(c.cycleDir);
  const lastStart = lastIndex(ev, (e) => e.kind === "node_start" && e.node === n.id);
  let task = triageRetryTask(c, n.id, ev, lastStart);
  if (task === null && n.role === "proof-writer") task = proofTask(c, n, ev, lastStart);
  if (task === null) {
    const base = readOpt(join(c.cycleDir, "tasks", `${n.id}.md`));
    if (base === null) throw new Refused(`node ${n.id} has no task file to start again`);
    const failAt = lastIndex(ev, (e) => e.kind === "node_fail" && e.node === n.id);
    task = failAt > lastStart ? `${base}\nThe last try failed: ${String(ev[failAt].data?.sig)}\n` : base;
  }
  keepOldTry(c, n, ev.filter((e) => e.kind === "node_start" && e.node === n.id).length);
  writeTask(c, n.id, task);
  spawnNode(c.run, n.role, n.id, task);
  note(c, "start", n.id);
}

/** Keep the output of an earlier try as <id>.try<k>.md, and a proof result as result.try<k>.md. k is the number of earlier starts. */
function keepOldTry(c: Ctx, n: VerifyNode, starts: number): void {
  if (starts === 0) return;
  const out = join(c.verifyDir, `${n.id}.md`);
  if (existsSync(out)) renameSync(out, join(c.verifyDir, `${n.id}.try${starts}.md`));
  if (n.role === "proof-writer") {
    const dir = join(c.verifyDir, "models", n.slug ?? "");
    const result = join(dir, "result.md");
    if (existsSync(result)) renameSync(result, join(dir, `result.try${starts}.md`));
  }
}

function addProve(c: Ctx, inv: number): void {
  const v = c.view.invariants[inv];
  if (!v) throw new Refused(`the core named invariant ${inv}, which the spec does not have`);
  const id = proofId(c, v.slug);
  appendEvent(c.run, { kind: "node_add", node: id, data: { role: "proof-writer", slug: v.slug } });
  const modelDir = join(c.verifyDir, "models", v.slug);
  mkdirSync(modelDir, { recursive: true });
  const task = proveTask({ slug: v.slug, line: `${inv + 1}. ${v.slug}: ${v.sentence}`, specPath: c.view.specPath, modelDir });
  writeTask(c, id, task);
  spawnNode(c.run, "proof-writer", id, task);
  note(c, "add-prove", id, v.slug);
}

function addFix(c: Ctx, kind: FixKind, fromApprover: boolean): void {
  const nodes = loadState(c.run).state.nodes;
  const round = countMatching(nodes, /^fix-r[1-9]\d*$/) + 1;
  const id = fromApprover ? `fix-a${countMatching(nodes, /^fix-a\d+$/) + 1}` : `fix-r${round}`;
  const failed = c.view.nodes
    .filter((v) => v.role === "proof-writer" && snapOf(c, v)?.status === "Failed" && snapOf(c, v)?.outcome.kind === "Cex")
    .map((v) => ({ slug: v.slug ?? "", storyPath: join(c.verifyDir, "fixes", `${v.slug}-r${c.view.snap.fixRounds + 1}.md`) }));
  const slugs = [...new Set(c.view.nodes.filter((v) => v.role === "proof-writer").map((v) => v.slug ?? ""))];
  const resultPaths = slugs
    .map((slug) => ({ slug, path: join(c.verifyDir, "models", slug, "result.md") }))
    .filter((r) => existsSync(r.path));
  const k = c.view.nodes.filter((v) => v.role === "spec-fix").length + 1;
  copyFileSync(c.view.specPath, join(c.verifyDir, `SPEC.r${k}.md`));
  let approverFindings: string | undefined;
  if (fromApprover) {
    const ap = [...c.view.nodes].reverse().find((v) => v.role === "approver" && readOpt(join(c.verifyDir, `${v.id}.md`)) !== null);
    const text = ap ? readOpt(join(c.verifyDir, `${ap.id}.md`)) : null;
    approverFindings = (text !== null ? sectionText(text, "## Findings") : null) ?? undefined;
  }
  appendEvent(c.run, { kind: "node_add", node: id, data: { role: "spec-fix" } });
  const draft = join(c.verifyDir, "SPEC.draft.md");
  const task = `Write the full new spec to ${draft}.\n\n${fixTask({ specPath: c.view.specPath, round, kind, failed, resultPaths, approverFindings })}`;
  writeTask(c, id, task);
  spawnNode(c.run, "spec-fix", id, task);
  note(c, "add-fix", id, `${kind}${fromApprover ? ", from the approver" : ""}`);
}

function requestText(c: Ctx): string {
  const cycles = cycleDirs(c.run);
  const open = eventsOf(c.cycleDir).find((e) => e.kind === "cycle_open");
  const fuId = open?.data?.followup;
  if (c.cycleDir !== cycles[0] && fuId !== undefined) {
    const fu = followups(c.run).find((f) => f.id === String(fuId));
    if (fu) return fu.text;
  }
  const ctx = readOpt(join(cycles[0], "context.md"));
  return ctx === null ? "(no request text)" : ctx.trim();
}

function addApprove(c: Ctx): void {
  const id = `approve-r${countMatching(loadState(c.run).state.nodes, /^approve-r\d+$/) + 1}`;
  appendEvent(c.run, { kind: "node_add", node: id, data: { role: "approver" } });
  const task = approveTask({
    gateSpecPath: join(c.cycleDir, "gate", "SPEC.md"),
    summaryPath: join(c.verifyDir, "summary.md"),
    request: requestText(c),
  });
  writeTask(c, id, task);
  spawnNode(c.run, "approver", id, task);
  note(c, "add-approve", id);
}

function addTriage(c: Ctx, target: VerifyNode): void {
  const st = loadState(c.run).state.nodes.get(target.id);
  const id = `triage-${countMatching(loadState(c.run).state.nodes, /^triage-\d+$/) + 1}`;
  appendEvent(c.run, { kind: "node_add", node: id, data: { role: "triage", target: target.id } });
  const task = triageTask({
    node: target.id,
    role: target.role,
    taskPath: join(c.cycleDir, "tasks", `${target.id}.md`),
    outputPath: join(c.verifyDir, `${target.id}.md`),
    screenPath: newestScreen(c, nodeSpawnId(target.id, target.gen)),
    sig: st?.lastSig ?? "(none)",
    fails: st?.fails ?? 0,
  });
  writeTask(c, id, task);
  spawnNode(c.run, "triage", id, task);
  note(c, "add-triage", id, `target ${target.id}`);
}

/** The first line of the `## Use case` section, or the first non-empty line of the file, cut to 200 characters. */
function storyOf(text: string): string {
  const useCase = sectionText(text, "## Use case");
  const source = useCase ?? text;
  const line = source.split("\n").map((l) => l.trim()).find((l) => l !== "") ?? "(no story)";
  return line.length > 200 ? `${line.slice(0, 197)}...` : line;
}

function writeFiles(c: Ctx): void {
  const { state } = loadState(c.run);
  const ev = eventsOf(c.cycleDir);
  const rows: InvRow[] = [];
  const stories: FixStory[] = [];
  const fixesDir = join(c.verifyDir, "fixes");

  c.view.invariants.forEach((inv, index) => {
    const proof = [...c.view.nodes].reverse().find((v) => v.role === "proof-writer" && v.slug === inv.slug);
    const st = proof ? state.nodes.get(proof.id) : undefined;
    const snap = proof ? snapOf(c, proof) : undefined;
    let verdict: InvRow["verdict"] = "NOT VERIFIED";
    if (proof && st && !st.skipped && st.status === "done" && snap?.outcome.kind === "Pass") verdict = "PASS";
    else if (proof && snap?.outcome.kind === "Cex") verdict = "COUNTEREXAMPLE";
    const resultPath = join(c.verifyDir, "models", inv.slug, "result.md");
    const mutation = /^MUTATION:\s*(.+?)\s*$/m.exec(readOpt(resultPath) ?? "")?.[1] ?? "n/a";
    const out = proof ? readOpt(join(c.verifyDir, `${proof.id}.md`)) : null;
    const fixRounds = ev.filter((e) => e.kind === "node_fail" && e.data?.code === 1 && c.view.nodes.some((v) => v.id === e.node && v.slug === inv.slug)).length;
    rows.push({ index, slug: inv.slug, sentence: inv.sentence, verdict, mutation, resultPath, fixRounds, summary: out === null ? "(no output)" : summaryOf(out) });

    if (!existsSync(fixesDir)) return;
    for (const name of readdirSync(fixesDir).sort()) {
      const m = new RegExp(`^${inv.slug}-r(\\d+)\\.md$`).exec(name);
      if (!m) continue;
      const fixOut = readOpt(join(c.verifyDir, `fix-r${m[1]}.md`));
      stories.push({
        slug: inv.slug,
        round: `r${m[1]}`,
        story: storyOf(readOpt(join(fixesDir, name)) ?? ""),
        fix: fixOut === null ? "(no fix output)" : summaryOf(fixOut),
        mark: fixOut === null ? "changed" : (fixMarks(fixOut).get(inv.slug) ?? "changed"),
      });
    }
  });

  mkdirSync(c.verifyDir, { recursive: true });
  writeFileSync(join(c.verifyDir, "summary.md"), summaryMd(rows, stories));
  const gateDir = join(c.cycleDir, "gate");
  mkdirSync(gateDir, { recursive: true });
  const spec = readFileSync(c.view.specPath, "utf8");
  writeFileSync(join(gateDir, "SPEC.md"), gateSpecMd({ spec, rows, stories, decisions: agentDecisions(spec) }));
  appendEvent(c.run, { kind: "comment", data: { text: "summary and gate spec written", written: true } });
  note(c, "write", undefined, "verify/summary.md and gate/SPEC.md");
}

function endPhase(c: Ctx): void {
  appendEvent(c.run, { kind: "phase_done" });
  note(c, "end-phase", undefined);
}

function gatePath(c: Ctx): string {
  return join(c.cycleDir, "gate", "SPEC.md");
}

function agentApprove(c: Ctx): void {
  try {
    approve(c.run, "agent");
    note(c, "agent-approve", undefined, "approved by the agent");
  } catch (e) {
    if (!(e instanceof Refused)) throw e;
    note(c, "agent-refused", undefined, e.message);
    c.deps.log(gateBlock(gatePath(c), gateOwner(c.run).why));
  }
}

function openGate(c: Ctx): void {
  const block = gateBlock(gatePath(c), gateOwner(c.run).why);
  c.deps.log(block);
  note(c, "open-gate", undefined, gatePath(c));
}

/** Open a grill cycle: for a fix that needs a fact (NeedsGrill), or for an approver's REGRILL. */
function regrill(c: Ctx): void {
  const fix = [...c.view.nodes].reverse().find((v) => v.role === "spec-fix" && snapOf(c, v)?.outcome.kind === "NeedsGrill");
  let slug: string;
  let reason: string;
  let from: string;
  if (fix) {
    const question = (statusOf(readOpt(join(c.verifyDir, `${fix.id}.md`)) ?? "") ?? "").replace(/^failed:\s*needs grill:\s*/, "");
    slug = "needs grill";
    reason = `${fix.id} needs grill: ${question}`;
    from = fix.id;
  } else {
    const ap = [...c.view.nodes].reverse().find((v) => v.role === "approver");
    if (!ap) throw new Refused("a regrill needs a fix that needs grill or an approver node");
    slug = "regrill approver";
    reason = `approver: ${summaryOf(readOpt(join(c.verifyDir, `${ap.id}.md`)) ?? "")}`;
    from = ap.id;
  }
  appendEvent(c.run, { kind: "cycle_open", data: { start: "grill", slug, reason, from: { node: from } } });
  startCoordinator(c.run);
  note(c, "regrill", undefined, slug);
}

/** Wait until a running node has an answer, the state file changes, or the wait of the round is over. */
function waitForOutput(c: Ctx): void {
  const before = eventCount(c.run);
  for (let i = 0; i < c.waitSteps; i++) {
    c.deps.sleep(WAIT_STEP_MS);
    if (eventCount(c.run) !== before) return;
    let v: VerifyView;
    try {
      v = verifyView(c.run, c.deps);
    } catch (e) {
      if (e instanceof Refused) return;
      throw e;
    }
    if (v.snap.nodes.some((n) => n.status === "Running" && n.outcome.kind !== "Waiting")) return;
  }
}

function runAct(c: Ctx, act: Act): void {
  switch (act.kind) {
    case "JudgeDone": return judgeDone(c, nodeNum(c, act.node));
    case "JudgeFail": return judgeFail(c, nodeNum(c, act.node), act.sig);
    case "Evolve": return evolve(c, nodeNum(c, act.node));
    case "Block": return blockNode(c, nodeNum(c, act.node));
    case "Start": return startNode(c, nodeNum(c, act.node));
    case "AddProve": return addProve(c, act.inv);
    case "AddFix": return addFix(c, act.fix, act.fromApprover);
    case "AddApprove": return addApprove(c);
    case "AddTriage": return addTriage(c, nodeNum(c, act.target));
    case "Write": return writeFiles(c);
    case "EndPhase": return endPhase(c);
    case "AgentApprove": return agentApprove(c);
    case "OpenGate": return openGate(c);
    case "Regrill": return regrill(c);
    case "Wait": return waitForOutput(c);
    case "Stop": return;
  }
}

interface Round { acts: Act[]; refused: number; lastRefusal?: string }

/** One round: the snapshot, the core, then each action. A Refused action is logged and counted, not thrown. */
function runRound(run: Run, deps: DriveDeps, waitMs = WAIT_MS): Round {
  const view = verifyView(run, deps);
  const acts = verifyNext(view.snap);
  const c: Ctx = { run, deps, view, cycleDir: view.cycleDir, verifyDir: join(view.cycleDir, "verify"), waitSteps: Math.ceil(waitMs / WAIT_STEP_MS) };
  let refused = 0;
  let lastRefusal: string | undefined;
  for (const act of acts) {
    try {
      runAct(c, act);
    } catch (e) {
      if (!(e instanceof Refused)) throw e;
      refused++;
      lastRefusal = e.message;
      note(c, "refused", undefined, `${act.kind}: ${e.message}`);
    }
  }
  return { acts, refused, lastRefusal };
}

/** Add one line to verify/coord-log.md and to the log. */
function coordLog(run: Run, d: DriveDeps, line: string): void {
  const dir = join(currentCycleDir(run), "verify");
  mkdirSync(dir, { recursive: true });
  appendFileSync(join(dir, "coord-log.md"), `- ${new Date().toISOString()} ${line}\n`);
  d.log(line);
}

/** Run one round and return the actions that ran. */
export function driveStep(run: Run, deps?: Partial<DriveDeps>): Act[] {
  return runRound(run, withDefaults(deps)).acts;
}

/** What one round did, and what the loop needs to decide the next step. */
export interface RoundResult { why: "continue" | "stop" | "phase ended"; key: string; events: number; refused: string | null; waited: boolean }

const WHY: readonly string[] = ["continue", "stop", "phase ended"];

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

/** One round: the snapshot, the core's answer, then the actions. A Wait answer polls for up to waitMs. Never decides "no progress". */
export function driveRound(run: Run, deps?: Partial<DriveDeps>, waitMs = WAIT_MS): RoundResult {
  const d = withDefaults(deps);
  if (loadState(run).state.phase !== "verify") return { why: "phase ended", key: "", events: eventCount(run), refused: null, waited: false };
  let round: Round;
  try {
    round = runRound(run, d, waitMs);
  } catch (e) {
    // The snapshot could not be read: the round counts as refused, and it is tried again.
    if (!(e instanceof Refused)) throw e;
    coordLog(run, d, `refused: ${e.message}`);
    round = { acts: [], refused: 1, lastRefusal: e.message };
  }
  const refused = round.refused > 0 ? round.lastRefusal ?? "refused" : null;
  // A refused round is tried again after a pause.
  if (refused !== null) d.sleep(REFUSED_STEP_MS);
  return {
    why: round.acts.some((a) => a.kind === "Stop") ? "stop" : "continue",
    key: JSON.stringify(round.acts),
    events: eventCount(run),
    refused,
    waited: round.acts.length > 0 && round.acts.every((a) => a.kind === "Wait"),
  };
}

// The loop keeps only its counters in memory. The CLI runs each round in a new process, so a fix to drive.ts,
// snapshot.ts, facts.ts, write.ts, core.ts, or core.mjs on disk takes effect at the next round.
/** Run rounds until one answers stop or phase ended, or the loop makes no progress. `round` runs one round. */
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
    coordLog(run, d, line);
    return { rounds, why: "no progress" };
  };
  for (;;) {
    const before = eventCount(run);
    const r = round();
    if (r.why === "phase ended") return { rounds, why: "phase ended" };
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

/** Run rounds in this process until the core says Stop, the phase is no longer verify, or the loop makes no progress. */
export function drive(run: Run, deps?: Partial<DriveDeps>): { rounds: number; why: string } {
  return driveLoop(run, () => driveRound(run, deps), deps);
}
