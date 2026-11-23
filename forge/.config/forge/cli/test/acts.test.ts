import { expect, test } from "bun:test";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir, loadState, type Run } from "../src/append";
import { baseOf, ctxOf, ensureBaseCommit, noticeText, proofGapsOf, runAct, stopCause, testsNotRunOf, writeReportFile, type ActDeps, type Ctx } from "../src/acts";
import { planLines } from "../src/facts";
import { setRunOptions } from "../src/init";
import { add, setup, toExec, type Env } from "./helpers";

const deps: ActDeps = { sleep: () => {}, log: () => {}, live: () => true };

/** A context for one action: the phase of the current cycle, with no snapshot nodes. */
function ctxFor(run: Run, phase: "grill" | "verify" | "exec", laws: { slug: string; sentence: string }[] = []): Ctx {
  return ctxOf(run, deps, phase, {
    snap: { nodes: [] },
    nodes: [],
    cycleDir: currentCycleDir(run),
    specPath: join(currentCycleDir(run), "grill", "SPEC.md"),
    laws,
  });
}

test("base commit: ensureBaseCommit stores the commit of HEAD in run.json, and baseOf reads it", () => {
  const env: Env = setup();
  ensureBaseCommit(env.run);
  expect(JSON.parse(readFileSync(join(env.run.dir, "run.json"), "utf8")).baseCommit).toMatch(/^[0-9a-f]{40}$/);
  expect(baseOf(env.run)).toMatch(/^[0-9a-f]{40}$/);
});

test("proof ids: two slugs that cut to the same id get different ids, both at most 41 characters", () => {
  const env: Env = setup();
  add(env.run, "phase_done"); // grill to verify
  const head = "x".repeat(35);
  const c = ctxFor(env.run, "verify", [{ slug: `${head}a`, sentence: "first" }, { slug: `${head}b`, sentence: "second" }]);
  runAct(c, { kind: "AddProof", law: 0 });
  runAct(c, { kind: "AddProof", law: 1 });
  const ids = [...loadState(env.run).state.nodes.keys()];
  expect(ids.length).toBe(2);
  expect(new Set(ids).size).toBe(2);
  for (const id of ids) expect(id.length).toBeLessThanOrEqual(41);
});

test("grill, mode me: the action adds grill-me, and its task says mode me", () => {
  const env: Env = setup();
  setRunOptions(env.run, "me");
  runAct(ctxFor(env.run, "grill"), { kind: "AddGrill", last: false });
  expect(loadState(env.run).state.nodes.get("grill-me")).toMatchObject({ role: "grill", status: "pending" });
  expect(readFileSync(join(currentCycleDir(env.run), "tasks", "grill-me.md"), "utf8")).toContain("grill, mode me");
});

test("report: a stopped run has the reason and no commit", () => {
  const env: Env = setup();
  const cycle = currentCycleDir(env.run);
  writeReportFile(cycle, "a test reason");
  const text = readFileSync(join(cycle, "report.md"), "utf8");
  expect(text).toContain("## Result");
  expect(text).toContain("Stopped: a test reason");
  expect(text).not.toContain("Commit:");
});

test("laws: the first law round in a first cycle makes no laws copy, since no laws.md exists yet", () => {
  const env: Env = setup();
  add(env.run, "phase_done"); // grill to verify
  const cycle = currentCycleDir(env.run);
  runAct(ctxFor(env.run, "verify"), { kind: "AddLawGen", fix: "Free" });
  expect(loadState(env.run).state.nodes.get("laws-r0")).toMatchObject({ role: "law-generate", status: "pending" });
  expect(existsSync(join(cycle, "verify", "laws.r0.md"))).toBe(false);
});

test("a cycle that starts at exec copies the laws of the earlier cycle before its brief", () => {
  const env: Env = setup();
  const first = currentCycleDir(env.run);
  mkdirSync(join(first, "verify"), { recursive: true });
  writeFileSync(join(first, "verify", "laws.md"), "## Invariants\n1. paid-once: an order is paid once\n   decision: D1\n");
  toExec(env.run);
  add(env.run, "phase_done");
  add(env.run, "cycle_open", undefined, { start: "exec", slug: "fix-tea", reason: "the tea fix" });
  const second = currentCycleDir(env.run);
  expect(existsSync(join(second, "verify", "laws.md"))).toBe(false);
  runAct(ctxFor(env.run, "exec"), { kind: "AddBrief" });
  expect(readFileSync(join(second, "verify", "laws.md"), "utf8")).toContain("paid-once");
});

test("a later cycle with no follow-up uses the reason of its cycle_open as the request", () => {
  const env: Env = setup();
  toExec(env.run);
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "fix-tea", reason: "make the tea hot" });
  runAct(ctxFor(env.run, "grill"), { kind: "AddGrill", last: false });
  expect(readFileSync(join(currentCycleDir(env.run), "tasks", "grill-r1.md"), "utf8")).toContain("Request: make the tea hot");
});

test("impl nodes: AddImpls run again after a crash keeps the nodes it added, and adds no second copy", () => {
  const env: Env = setup();
  toExec(env.run);
  const cycle = currentCycleDir(env.run);
  mkdirSync(join(cycle, "exec"), { recursive: true });
  const plan = "- 01-a | wave 1 | files: src/a.ts | laws: paid-once\n";
  writeFileSync(join(cycle, "exec", "plan.md"), plan);
  const c = ctxOf(env.run, deps, "exec", { snap: { nodes: [] }, nodes: [], cycleDir: cycle, specPath: join(cycle, "grill", "SPEC.md"), plan: planLines(plan) });
  runAct(c, { kind: "AddImpls" });
  runAct(c, { kind: "AddImpls" });
  const adds = readFileSync(join(cycle, "events.jsonl"), "utf8").split("\n").filter((l) => l.includes("\"node_add\"") && l.includes("\"impl-01-a\""));
  expect(adds.length).toBe(1);
});

test("a core stop with a blocked node names the node, its failures, and its last signature and detail", () => {
  const env: Env = setup();
  toExec(env.run);
  const cycle = currentCycleDir(env.run);
  add(env.run, "node_add", "impl-01-a", { role: "implement", wave: 1, files: ["src/a.ts"] });
  add(env.run, "node_start", "impl-01-a");
  add(env.run, "node_fail", "impl-01-a", { sig: "agent reported failure", code: 4, detail: "tests red" });
  add(env.run, "node_block", "impl-01-a");
  expect(stopCause(env.run, cycle, "exec")).toBe("node impl-01-a is blocked after 1 failures: last signature agent reported failure: tests red");
});

/** A law-proof node of the verify phase that failed once with the given data, and is blocked when `block` is true. */
function lawProofFailed(run: Run, id: string, slug: string, data: Record<string, unknown>, block: boolean): void {
  add(run, "node_add", id, { role: "law-proof", slug });
  add(run, "node_start", id);
  add(run, "node_fail", id, { sig: "Bend could not verify", code: 1, ...data });
  if (block) add(run, "node_block", id);
}

test("stopCause in verify: a law whose last proof is untestable, and no other blocked node, says the model cannot test it", () => {
  const env: Env = setup();
  add(env.run, "phase_done");
  const cycle = currentCycleDir(env.run);
  lawProofFailed(env.run, "law-proof-no-loss", "no-loss", { untestable: true }, false);
  expect(stopCause(env.run, cycle, "verify")).toBe("law no-loss cannot be tested by the model");
});

test("stopCause in verify: an untestable law beside another blocked node keeps the order of the blocked node", () => {
  const env: Env = setup();
  add(env.run, "phase_done");
  const cycle = currentCycleDir(env.run);
  lawProofFailed(env.run, "law-proof-no-loss", "no-loss", { untestable: true }, false);
  lawProofFailed(env.run, "law-proof-other", "other", {}, true);
  expect(stopCause(env.run, cycle, "verify")).toBe("node law-proof-other is blocked after 1 failures: last signature Bend could not verify");
});

test("notice: a notice comes at the 4th, 8th, and later failures of a node, and not in between (D8)", () => {
  expect(noticeText("impl-01-a", 3)).toBeNull();
  expect(noticeText("impl-01-a", 4)).toBe("notice: node impl-01-a failed 4 times");
  expect(noticeText("impl-01-a", 5)).toBeNull();
  expect(noticeText("impl-01-a", 8)).toBe("notice: node impl-01-a failed 8 times");
});

test("proof gaps: a law whose newest proof ended with a gap names its promise and reason; a law with a proof does not", () => {
  const env: Env = setup();
  add(env.run, "phase_done");
  const cycle = currentCycleDir(env.run);
  mkdirSync(join(cycle, "verify"), { recursive: true });
  writeFileSync(join(cycle, "verify", "laws.md"), "# Laws\n\n## Invariants\n1. paid-once: an order is paid once\n   promise: P1\n2. refund-once: a refund is given once\n   promise: P2\n");
  add(env.run, "node_add", "prove-paid-once", { role: "law-proof", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  add(env.run, "node_gap", "prove-paid-once", { reason: "no mutant is caught", outcome: { kind: "Pass" } });
  add(env.run, "node_add", "prove-refund-once", { role: "law-proof", slug: "refund-once" });
  add(env.run, "node_start", "prove-refund-once");
  add(env.run, "node_done", "prove-refund-once", { outcome: { kind: "Pass" } });
  expect(proofGapsOf(cycle)).toEqual([{ slug: "paid-once", promise: "P1", reason: "no mutant is caught" }]);
});

test("proof gaps: a cycle that starts at exec keeps the proof gap of the earlier cycle, since it has no proof of its own", () => {
  const env: Env = setup();
  const first = currentCycleDir(env.run);
  mkdirSync(join(first, "verify"), { recursive: true });
  writeFileSync(join(first, "verify", "laws.md"), "## Invariants\n1. paid-once: an order is paid once\n   promise: P1\n");
  add(env.run, "phase_done"); // grill to verify
  add(env.run, "node_add", "prove-paid-once", { role: "law-proof", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  add(env.run, "node_gap", "prove-paid-once", { reason: "no mutant is caught", outcome: { kind: "Pass" } });
  add(env.run, "phase_done"); // verify to exec
  add(env.run, "phase_done"); // exec to done
  add(env.run, "cycle_open", undefined, { start: "exec", slug: "fix-tea", reason: "the tea fix" });
  const second = currentCycleDir(env.run);
  runAct(ctxFor(env.run, "exec"), { kind: "AddBrief" });
  expect(proofGapsOf(second)).toEqual([{ slug: "paid-once", promise: "P1", reason: "no mutant is caught" }]);
  expect(readFileSync(join(second, "tasks", "brief.md"), "utf8")).toContain("Proof gap: paid-once (promise P1): no mutant is caught");
});

test("tests not run: the TESTS line counts with a list dash, with bold marks, and without them", () => {
  expect(testsNotRunOf("TESTS: not run: no test script")).toBe("no test script");
  expect(testsNotRunOf("- TESTS: not run: no test script")).toBe("no test script");
  expect(testsNotRunOf("**TESTS: not run: no test script**")).toBe("no test script");
  expect(testsNotRunOf("## Tests\nall pass\n")).toBeNull();
});
