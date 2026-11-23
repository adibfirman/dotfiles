import { expect, test } from "bun:test";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir, loadState, type Run } from "../src/append";
import { baseOf, ctxOf, runAct, setupStep, stopCause, writeReportFile, type ActDeps, type Ctx } from "../src/acts";
import { setSetup, setSetupTries } from "../src/config";
import { planLines } from "../src/facts";
import { setRunOptions } from "../src/init";
import { readSetup } from "../src/setup";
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

test("setup: with no install command the step is ready, saves the setup, the baseline, and the base commit", () => {
  const env: Env = setup();
  const cycle = currentCycleDir(env.run);
  expect(setupStep(env.run, deps, cycle)).toEqual({ status: "ready" });
  expect(readSetup(env.run)).toMatchObject({ ok: true, command: null, tries: 0 });
  expect(existsSync(join(cycle, "baseline.json"))).toBe(true);
  expect(JSON.parse(readFileSync(join(env.run.dir, "run.json"), "utf8")).baseCommit).toMatch(/^[0-9a-f]{40}$/);
  expect(baseOf(env.run)).toMatch(/^[0-9a-f]{40}$/);
});

test("setup: a failed install starts a setup triage with the command, and the step waits", () => {
  const env: Env = setup();
  setSetup(env.repo, "false");
  const cycle = currentCycleDir(env.run);
  expect(setupStep(env.run, deps, cycle)).toEqual({ status: "wait" });
  const node = loadState(env.run).state.nodes.get("triage-setup-1");
  expect(node).toMatchObject({ role: "triage", status: "running" });
  expect(readSetup(env.run)).toMatchObject({ ok: false, command: "false", tries: 1 });
  expect(readFileSync(join(cycle, "tasks", "triage-setup-1.md"), "utf8")).toContain("Install command: false");
});

test("setup tries 0: a failed install stops the run at once, with no triage node", () => {
  const env: Env = setup();
  setSetup(env.repo, "false");
  setSetupTries(env.repo, 0);
  const cycle = currentCycleDir(env.run);
  expect(setupStep(env.run, deps, cycle)).toEqual({ status: "stopped", reason: "setup failed: false" });
  expect(loadState(env.run).state.nodes.has("triage-setup-1")).toBe(false);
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
