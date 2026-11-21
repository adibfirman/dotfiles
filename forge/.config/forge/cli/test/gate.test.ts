import { expect, test } from "bun:test";
import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { approve } from "../src/agents";
import { currentCycleDir, loadState } from "../src/append";
import { projectGate, setRunDefault, settings } from "../src/config";
import { approvedBy, approverVerdicts, gateOwner, weakenedInvariants } from "../src/gate";
import { setRunOptions } from "../src/init";
import { main } from "../src/main";
import { runOptions, updateMeta } from "../src/repos";
import { status } from "../src/status";
import { add, setup } from "./helpers";

const quiet = async <T>(fn: () => T | Promise<T>): Promise<T> => {
  const log = console.log, err = console.error;
  console.log = console.error = () => {};
  try { return await fn(); } finally { console.log = log; console.error = err; }
};

/** An agent-gate run in verify, with a done approver node whose output starts with this verdict. */
function withApprover(verdict: string) {
  const env = setup();
  setRunOptions(env.run, "auto", "light", "agent");
  add(env.run, "phase_done"); // grill to verify
  const dir = join(currentCycleDir(env.run), "verify");
  mkdirSync(dir, { recursive: true });
  add(env.run, "node_add", "approve-r1", { role: "approver" });
  add(env.run, "node_start", "approve-r1");
  writeFileSync(join(dir, "approve-r1.md"), `VERDICT: ${verdict}\n\n## Reason\nr\n`);
  add(env.run, "node_done", "approve-r1");
  return { env, dir };
}

test("gate: the repo default is me; the pick is kept; a run made before the option has the user's gate", () => {
  const env = setup();
  expect(projectGate(env.repo)).toBe("me");
  expect(runOptions(env.run).gate).toBe("me");
  expect(gateOwner(env.run)).toEqual({ owner: "me", why: null });
  setRunDefault(env.repo, "gate", "agent");
  expect(settings(env.repo).gate).toEqual({ value: "agent", from: "project" });
  expect(() => setRunDefault(env.repo, "gate", "nobody")).toThrow("me, agent");
  expect(() => setRunOptions(env.run, "auto", "light", "nobody")).toThrow("--gate must be");
  setRunOptions(env.run, "auto", "light", "agent");
  expect(status(env.run)).toMatchObject({ gate: "agent", gateOwner: { owner: "agent", why: null }, approvedBy: null });
});

test("agent gate: an agent approves only after a done approver node wrote VERDICT: APPROVE", () => {
  const fix = withApprover("FIX");
  add(fix.env.run, "phase_done");
  expect(() => approve(fix.env.run, "agent")).toThrow("VERDICT: APPROVE");
  expect(loadState(fix.env.run).state.phase).toBe("gate");

  const ok = withApprover("APPROVE");
  add(ok.env.run, "phase_done");
  expect(approve(ok.env.run, "agent").role).toBe("exec-coord");
  expect(loadState(ok.env.run).state.phase).toBe("exec");
  expect(approvedBy(ok.env.run)).toBe("agent");
});

test("a run whose gate is the user's refuses forge approve from an agent's shell; the user's approval is recorded", async () => {
  const env = setup();
  add(env.run, "phase_done");
  add(env.run, "phase_done");
  process.env.FORGE_NODE = "verify-coord-1";
  try {
    expect(await quiet(() => main(["approve", "--run", env.run.dir]))).toBe(1);
  } finally {
    delete process.env.FORGE_NODE;
  }
  expect(loadState(env.run).state.phase).toBe("gate");
  expect(approve(env.run).role).toBe("exec-coord");
  expect(approvedBy(env.run)).toBe("user");
});

test("an agent gate goes back to the user: 2 send-backs, a weakening the approver did not accept, a skipped node, a repo an agent added", () => {
  const two = withApprover("FIX");
  expect(gateOwner(two.env.run).owner).toBe("agent");
  writeFileSync(join(two.dir, "approve-r2.md"), "VERDICT: REGRILL\n");
  expect(gateOwner(two.env.run)).toEqual({ owner: "me", why: "the approver sent the spec back 2 times" });

  const weak = withApprover("APPROVE");
  writeFileSync(join(weak.dir, "fix-r1.md"), "## Invariants\n- paid-once: same\n- refund-once: weakened: allows a second refund\n");
  expect(gateOwner(weak.env.run)).toEqual({ owner: "me", why: "the approver did not accept the weakening of refund-once" });
  add(weak.env.run, "phase_done");
  expect(() => approve(weak.env.run, "agent")).toThrow("the weakening of refund-once");

  const skip = withApprover("APPROVE");
  add(skip.env.run, "node_add", "tla-x", { role: "tla-writer" });
  for (const sig of ["e1", "e2", "e3", "e4"]) {
    add(skip.env.run, "node_start", "tla-x");
    add(skip.env.run, "node_fail", "tla-x", { sig });
  }
  add(skip.env.run, "node_skip", "tla-x");
  expect(gateOwner(skip.env.run)).toEqual({ owner: "me", why: "not verified, skipped: tla-x" });

  const repo = withApprover("APPROVE");
  updateMeta(repo.env.run, { repos: [{ name: "api", by: "agent" }] });
  expect(gateOwner(repo.env.run).why).toBe("an agent added the repo api");
  add(repo.env.run, "phase_done");
  approve(repo.env.run); // the user approves: the repo is confirmed
  expect(gateOwner(repo.env.run).owner).toBe("agent");
});

test("agent gate: a weakened invariant stays the agent's until an approver approves without accepting it", () => {
  const fix = "## Invariants\n- paid-once: weakened: allows a late second charge\n- refund-once: weakened: allows a second refund\n";
  const report = (lines: string) => `VERDICT: APPROVE\n\n## Reason\nr\n\n## Weakened\n${lines}\n## Findings\nnone\n`;

  // No approver judged the weakening yet (the newest verdict is FIX): the approver reviews it.
  const pending = withApprover("FIX");
  writeFileSync(join(pending.dir, "fix-r1.md"), fix);
  expect(gateOwner(pending.env.run)).toEqual({ owner: "agent", why: null });

  // APPROVE that accepts only one of the two: the other one goes to the user.
  const part = withApprover("APPROVE");
  writeFileSync(join(part.dir, "fix-r1.md"), fix);
  writeFileSync(join(part.dir, "approve-r1.md"), report("- paid-once: accept: costs nothing\n- refund-once: reject: costs money\n"));
  expect(gateOwner(part.env.run)).toEqual({ owner: "me", why: "the approver did not accept the weakening of refund-once" });

  // APPROVE that accepts both: the agent approves, and exec starts.
  const all = withApprover("APPROVE");
  writeFileSync(join(all.dir, "fix-r1.md"), fix);
  writeFileSync(join(all.dir, "approve-r1.md"), report("- paid-once: accept: costs nothing\n- refund-once: accept: the next run ends it\n"));
  expect(gateOwner(all.env.run)).toEqual({ owner: "agent", why: null });
  add(all.env.run, "phase_done");
  expect(approve(all.env.run, "agent").role).toBe("exec-coord");

  // An accept line outside the Weakened section does not count.
  const stray = withApprover("APPROVE");
  writeFileSync(join(stray.dir, "fix-r1.md"), fix);
  writeFileSync(join(stray.dir, "approve-r1.md"), "VERDICT: APPROVE\n\n## Findings\n- paid-once: accept\n- refund-once: accept\n");
  expect(gateOwner(stray.env.run)).toEqual({ owner: "me", why: "the approver did not accept the weakening of paid-once, refund-once" });
});

test("an approver judged SendFix keeps FIX: its file overwritten with APPROVE does not change the verdict, and an agent approval is refused", () => {
  const env = setup();
  setRunOptions(env.run, "auto", "light", "agent");
  add(env.run, "phase_done"); // grill to verify
  const cycleDir = currentCycleDir(env.run);
  const dir = join(cycleDir, "verify");
  mkdirSync(dir, { recursive: true });
  add(env.run, "node_add", "approve-r1", { role: "approver" });
  add(env.run, "node_start", "approve-r1");
  writeFileSync(join(dir, "approve-r1.md"), "VERDICT: FIX\n\n## Reason\nr\n\n## Findings\nf\n");
  add(env.run, "node_done", "approve-r1", { outcome: "SendFix", summary: "fix it" });
  writeFileSync(join(dir, "approve-r1.md"), "VERDICT: APPROVE\n\n## Reason\nr\n\n## Findings\nf\n");

  expect(approverVerdicts(cycleDir).map((v) => v.verdict)).toEqual(["FIX"]);
  expect(() => approve(env.run, "agent")).toThrow("VERDICT: APPROVE");
});

test("a weakened invariant marked by a judged fix stays weakened when the fix file is overwritten with same", () => {
  const env = setup();
  add(env.run, "phase_done"); // grill to verify
  const cycleDir = currentCycleDir(env.run);
  const dir = join(cycleDir, "verify");
  mkdirSync(dir, { recursive: true });
  add(env.run, "node_add", "fix-r1", { role: "spec-fix" });
  add(env.run, "node_start", "fix-r1");
  writeFileSync(join(dir, "fix-r1.md"), "## Invariants\n- b: weakened: allows a stray\n");
  add(env.run, "node_done", "fix-r1", { outcome: "FixOk", summary: "s", marks: { b: "weakened" } });
  writeFileSync(join(dir, "fix-r1.md"), "## Invariants\n- b: same\n");

  expect(weakenedInvariants(cycleDir)).toEqual(["b"]);
});

test("an approver judged Approved with accepted b keeps the gate with the agent when its Weakened section is gone", () => {
  const env = setup();
  setRunOptions(env.run, "auto", "light", "agent");
  add(env.run, "phase_done"); // grill to verify
  const cycleDir = currentCycleDir(env.run);
  const dir = join(cycleDir, "verify");
  mkdirSync(dir, { recursive: true });
  add(env.run, "node_add", "fix-r1", { role: "spec-fix" });
  add(env.run, "node_start", "fix-r1");
  writeFileSync(join(dir, "fix-r1.md"), "## Invariants\n- b: weakened: allows a stray\n");
  add(env.run, "node_done", "fix-r1", { outcome: "FixOk", summary: "s", marks: { b: "weakened" } });
  add(env.run, "node_add", "approve-r1", { role: "approver" });
  add(env.run, "node_start", "approve-r1");
  writeFileSync(join(dir, "approve-r1.md"), "VERDICT: APPROVE\n\n## Reason\nr\n\n## Findings\nnone\n\n## Weakened\n- b: accept: cheap\n");
  add(env.run, "node_done", "approve-r1", { outcome: "Approved", summary: "ok", accepted: ["b"] });
  writeFileSync(join(dir, "approve-r1.md"), "VERDICT: APPROVE\n\n## Reason\nr\n\n## Findings\nnone\n");

  expect(gateOwner(env.run)).toEqual({ owner: "agent", why: null });
});

test("an approver done with APPROVE, then a spec-fix node_add: an agent approval is refused as the spec changed", () => {
  const ok = withApprover("APPROVE");
  add(ok.env.run, "node_add", "fix-a1", { role: "spec-fix" });
  expect(() => approve(ok.env.run, "agent")).toThrow("the spec changed after the approver's verdict: run the approver again");
});
