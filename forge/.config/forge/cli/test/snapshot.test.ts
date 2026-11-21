import { expect, test } from "bun:test";
import { existsSync, mkdirSync, utimesSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir, loadState, readLines, type Run } from "../src/append";
import { setRunOptions } from "../src/init";
import { nodeSpawnId } from "../src/spawn";
import { verifyView, type Deps } from "../src/snapshot";
import { add, setup } from "./helpers";

const SPEC = "# Spec\n\n## 5. Invariants\n1. paid-once: an order is paid once\n2. refund-once: a refund is given once\n\n## 6. Notes\nnone\n";

/** A run in verify, with the spec written in grill and the verify folder made. */
function inVerify() {
  const env = setup();
  add(env.run, "phase_done"); // grill to verify
  const cycle = currentCycleDir(env.run);
  mkdirSync(join(cycle, "grill"), { recursive: true });
  writeFileSync(join(cycle, "grill", "SPEC.draft.md"), SPEC);
  mkdirSync(join(cycle, "verify"), { recursive: true });
  return { env, cycle, verify: join(cycle, "verify") };
}

/** Fake live and check. Every check call is recorded in `calls`. */
function fakeDeps(calls: string[] = [], result: "PASS" | "FAIL" | "ERROR" = "PASS"): Partial<Deps> {
  return { live: () => false, check: (dir: string) => { calls.push(dir); return result; } };
}

/** A proof node's model folder with its result file. */
function writeResult(verify: string, slug: string, text: string) {
  const dir = join(verify, "models", slug);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "result.md"), text);
  return dir;
}

const PASS_RESULT = "VERDICT: PASS\nMUTATION: caught\n";

test("no nodes: both invariants have no proof, and the owner follows the gate", () => {
  const { env } = inVerify();
  const v = verifyView(env.run, fakeDeps());
  expect(v.snap.invs).toEqual([{ idx: 0, proof: { kind: "NoProof" } }, { idx: 1, proof: { kind: "NoProof" } }]);
  expect(v.snap.fixRounds).toBe(0);
  expect(v.snap.verdict).toBeNull();
  expect(v.snap.written).toBe(false);
  expect(v.snap.owner).toBe("Me");
  setRunOptions(env.run, "auto", "light", "agent");
  expect(verifyView(env.run, fakeDeps()).snap.owner).toBe("Agent");
});

test("a running proof node with a PASS result: Running, Pass, its invariant Valid, and both folders checked", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "prove-paid-once", { role: "proof-writer", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  writeFileSync(join(verify, "prove-paid-once.md"), "STATUS: done\n");
  const modelDir = writeResult(verify, "paid-once", PASS_RESULT);

  const calls: string[] = [];
  const v = verifyView(env.run, fakeDeps(calls));
  expect(v.snap.nodes[0]).toMatchObject({ id: 1, role: "Prove", inv: 0, status: "Running", outcome: { kind: "Pass" } });
  expect(v.snap.invs[0].proof).toEqual({ kind: "Valid", node: 1 });
  expect(calls).toEqual([modelDir, join(modelDir, "mutant")]);
});

test("a failed proof node with a counterexample: Failed, Cex, same 1, Valid, and no check", () => {
  const { env } = inVerify();
  add(env.run, "node_add", "prove-paid-once", { role: "proof-writer", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  add(env.run, "node_fail", "prove-paid-once", { sig: "counterexample a", code: 1 });

  const calls: string[] = [];
  const v = verifyView(env.run, fakeDeps(calls));
  expect(v.snap.nodes[0]).toMatchObject({ status: "Failed", outcome: { kind: "Cex" }, same: 1 });
  expect(v.snap.invs[0].proof).toEqual({ kind: "Valid", node: 1 });
  expect(calls).toEqual([]);
});

test("a spec fix after a proof: the proof is Stale when the fix changes it, Valid when the fix keeps it", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "prove-paid-once", { role: "proof-writer", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  writeFileSync(join(verify, "prove-paid-once.md"), "STATUS: done\n");
  writeResult(verify, "paid-once", PASS_RESULT);
  add(env.run, "node_done", "prove-paid-once");

  add(env.run, "node_add", "prove-refund-once", { role: "proof-writer", slug: "refund-once" });
  add(env.run, "node_start", "prove-refund-once");
  writeFileSync(join(verify, "prove-refund-once.md"), "STATUS: done\n");
  writeResult(verify, "refund-once", PASS_RESULT);
  add(env.run, "node_done", "prove-refund-once");

  add(env.run, "node_add", "fix-r1", { role: "spec-fix" });
  add(env.run, "node_start", "fix-r1");
  const fixFile = join(verify, "fix-r1.md");
  writeFileSync(fixFile, "## Fixes\nnone\n\n## Invariants\n- paid-once: changed\n- refund-once: same\n\nSTATUS: done\n");
  add(env.run, "node_done", "fix-r1");

  let v = verifyView(env.run, fakeDeps());
  expect(v.snap.invs[0].proof).toEqual({ kind: "Stale", node: 1 });
  expect(v.snap.invs[1].proof).toEqual({ kind: "Valid", node: 2 });

  writeFileSync(fixFile, "## Fixes\nnone\n\n## Invariants\n- paid-once: same\n- refund-once: changed\n\nSTATUS: done\n");
  v = verifyView(env.run, fakeDeps());
  expect(v.snap.invs[0].proof).toEqual({ kind: "Valid", node: 1 });
  expect(v.snap.invs[1].proof).toEqual({ kind: "Stale", node: 2 });
});

test("fixRounds counts fix-r nodes and not fix-a nodes", () => {
  const { env } = inVerify();
  add(env.run, "node_add", "fix-r1", { role: "spec-fix" });
  add(env.run, "node_add", "fix-r2", { role: "spec-fix" });
  add(env.run, "node_add", "fix-a1", { role: "spec-fix" });
  expect(verifyView(env.run, fakeDeps()).snap.fixRounds).toBe(2);
});

test("an approver with VERDICT: APPROVE gives Approved, and a later spec fix clears it", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "approve-r1", { role: "approver" });
  add(env.run, "node_start", "approve-r1");
  writeFileSync(join(verify, "approve-r1.md"), "VERDICT: APPROVE\n\n## Reason\nr\n\n## Findings\nnone\n\nSTATUS: done\n");
  add(env.run, "node_done", "approve-r1");
  expect(verifyView(env.run, fakeDeps()).snap.verdict).toEqual({ kind: "Approved" });

  add(env.run, "node_add", "fix-a1", { role: "spec-fix" });
  expect(verifyView(env.run, fakeDeps()).snap.verdict).toBeNull();
});

test("written is true after a written comment, and false again after a later node_done", () => {
  const { env } = inVerify();
  add(env.run, "node_add", "prove-paid-once", { role: "proof-writer", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  add(env.run, "node_done", "prove-paid-once");
  expect(verifyView(env.run, fakeDeps()).snap.written).toBe(false);

  add(env.run, "comment", undefined, { text: "x", written: true });
  expect(verifyView(env.run, fakeDeps()).snap.written).toBe(true);

  add(env.run, "node_add", "prove-refund-once", { role: "proof-writer", slug: "refund-once" });
  add(env.run, "node_start", "prove-refund-once");
  add(env.run, "node_done", "prove-refund-once");
  expect(verifyView(env.run, fakeDeps()).snap.written).toBe(false);
});

test("a triage node names its target by core id; used turns true after the target starts again", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "prove-a", { role: "proof-writer", slug: "paid-once" });
  add(env.run, "node_add", "triage-1", { role: "triage", target: "prove-a" });
  add(env.run, "node_start", "triage-1");
  writeFileSync(join(verify, "triage-1.md"), "RETRY: the model timed out\nSTATUS: done\n");
  add(env.run, "node_done", "triage-1");

  let v = verifyView(env.run, fakeDeps());
  expect(v.snap.nodes[1]).toMatchObject({ role: "Triage", target: 1, used: false, outcome: { kind: "Retry" } });

  add(env.run, "node_start", "prove-a");
  v = verifyView(env.run, fakeDeps());
  expect(v.snap.nodes[1].used).toBe(true);
});

test("a node the user skipped after 4 failures is Finished with outcome Pass", () => {
  const { env } = inVerify();
  add(env.run, "node_add", "prove-paid-once", { role: "proof-writer", slug: "paid-once" });
  for (const sig of ["e1", "e2", "e3", "e4"]) {
    add(env.run, "node_start", "prove-paid-once");
    add(env.run, "node_fail", "prove-paid-once", { sig });
  }
  add(env.run, "node_skip", "prove-paid-once");
  const v = verifyView(env.run, fakeDeps());
  expect(v.snap.nodes[0]).toMatchObject({ status: "Finished", outcome: { kind: "Pass" } });
});

test("a run still in grill: verifyView refuses", () => {
  const env = setup();
  expect(() => verifyView(env.run, fakeDeps())).toThrow("forge drive runs the verify phase");
  expect(existsSync(join(currentCycleDir(env.run), "verify"))).toBe(false);
});

const COUNTER = "VERDICT: COUNTEREXAMPLE\nMUTATION: caught\n\n## Use case\nA sends the order twice.\n";

/** The time, in ms, of the last node_start event of a node. */
function lastStartMs(run: Run, id: string): number {
  const ev = readLines(join(currentCycleDir(run), "events.jsonl")).map((l) => JSON.parse(l));
  const starts = ev.filter((e) => e.kind === "node_start" && e.node === id);
  return Date.parse(starts[starts.length - 1].ts);
}

/** A spawn record with a terminal, so the live check is asked for this node. */
function liveSpawn(run: Run, id: string): void {
  const cycle = currentCycleDir(run);
  const gen = loadState(run).state.nodes.get(id)?.gen ?? 0;
  mkdirSync(join(cycle, ".spawn"), { recursive: true });
  writeFileSync(join(cycle, ".spawn", `${nodeSpawnId(id, gen)}.json`), JSON.stringify({ role: "proof-writer", name: id, terminal: "t-live" }));
}

test("a restarted proof node: its old output and result, written before the last start, are not read; Waiting while live", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "prove-paid-once", { role: "proof-writer", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  add(env.run, "node_fail", "prove-paid-once", { sig: "counterexample paid-once", code: 1 });
  add(env.run, "node_start", "prove-paid-once");
  const out = join(verify, "prove-paid-once.md");
  const modelDir = writeResult(verify, "paid-once", COUNTER);
  writeFileSync(out, "STATUS: done\n");
  const result = join(modelDir, "result.md");
  const start = lastStartMs(env.run, "prove-paid-once");
  utimesSync(out, (start - 60_000) / 1000, (start - 60_000) / 1000);
  utimesSync(result, (start - 60_000) / 1000, (start - 60_000) / 1000);
  liveSpawn(env.run, "prove-paid-once");

  const calls: string[] = [];
  const deps: Partial<Deps> = { live: () => true, check: (dir: string) => { calls.push(dir); return "PASS" as const; } };
  let v = verifyView(env.run, deps);
  expect(v.snap.nodes[0]).toMatchObject({ status: "Running", outcome: { kind: "Waiting" } });
  expect(calls).toEqual([]);

  // The new try writes its files after its start: the outcome follows the new files.
  writeFileSync(out, "STATUS: done\n");
  writeFileSync(result, COUNTER);
  utimesSync(out, (start + 1000) / 1000, (start + 1000) / 1000);
  utimesSync(result, (start + 1000) / 1000, (start + 1000) / 1000);
  v = verifyView(env.run, deps);
  expect(v.snap.nodes[0]).toMatchObject({ status: "Running", outcome: { kind: "Cex" } });
});

test("a running spec fix: the invariants come from the copy saved before it, not from an empty draft", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "fix-r1", { role: "spec-fix" });
  add(env.run, "node_start", "fix-r1");
  writeFileSync(join(verify, "SPEC.r1.md"), SPEC);
  writeFileSync(join(verify, "SPEC.draft.md"), "");
  const v = verifyView(env.run, fakeDeps());
  expect(v.invariants.map((i) => i.slug)).toEqual(["paid-once", "refund-once"]);
});

test("a judged proof keeps its Pass: its result overwritten with a counterexample is not read, and no check runs", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "prove-paid-once", { role: "proof-writer", slug: "paid-once" });
  add(env.run, "node_start", "prove-paid-once");
  writeFileSync(join(verify, "prove-paid-once.md"), "SUMMARY: ok\nSTATUS: done\n");
  const modelDir = writeResult(verify, "paid-once", PASS_RESULT);
  add(env.run, "node_done", "prove-paid-once", { outcome: "Pass", summary: "ok" });
  writeFileSync(join(modelDir, "result.md"), COUNTER);

  const calls: string[] = [];
  const v = verifyView(env.run, fakeDeps(calls));
  expect(v.snap.nodes[0]).toMatchObject({ status: "Finished", outcome: { kind: "Pass" } });
  expect(calls).toEqual([]);
});

test("a running spec fix with a complete output and an old SPEC.draft.md, older than its start, is Broken 6", () => {
  const { env, verify } = inVerify();
  add(env.run, "node_add", "fix-r1", { role: "spec-fix" });
  add(env.run, "node_start", "fix-r1");
  writeFileSync(join(verify, "fix-r1.md"), "## Fixes\n- paid-once: same\n\n## Invariants\n- paid-once: same\n- refund-once: same\n\nSTATUS: done\n");
  const draft = join(verify, "SPEC.draft.md");
  writeFileSync(draft, SPEC);
  const old = (lastStartMs(env.run, "fix-r1") - 60_000) / 1000;
  utimesSync(draft, old, old);

  const v = verifyView(env.run, fakeDeps());
  expect(v.snap.nodes[0]).toMatchObject({ status: "Running", outcome: { kind: "Broken", sig: 6 } });
});

test("fixRounds does not count fix-r0", () => {
  const { env } = inVerify();
  add(env.run, "node_add", "fix-r0", { role: "spec-fix" });
  add(env.run, "node_add", "fix-r1", { role: "spec-fix" });
  expect(verifyView(env.run, fakeDeps()).snap.fixRounds).toBe(1);
});
