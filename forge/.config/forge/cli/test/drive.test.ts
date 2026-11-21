import { expect, test } from "bun:test";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir, loadState, readLines, Refused, type Run } from "../src/append";
import { drive, driveLoop, driveRound, driveStep, parseRound, type DriveDeps, type RoundResult } from "../src/drive";
import type { Event } from "../src/events";
import { setRunOptions } from "../src/init";
import { add, hcCalls, setup } from "./helpers";

const SPEC = "# Spec\n\n## 5. Invariants\n1. a: the first rule holds\n2. b: the second rule holds\n\n## 6. Notes\nnone\n";
const PASS = "VERDICT: PASS\nMUTATION: caught\n";
const COUNTER = "VERDICT: COUNTEREXAMPLE\nMUTATION: caught\n\n## Use case\nA sends the order twice.\n";
const FIX1 = "SUMMARY: b changes the rule\n\n## Fixes\n- b: D2 changed\n\n## Invariants\n- a: same\n- b: changed: D2 changed\n";

/** A run in verify, with the spec in grill and the verify folder made. */
function inVerify(spec = SPEC) {
  const env = setup();
  // setup() writes no prompts for the verify roles: without them every spawn is refused and the node ends as "agent gone".
  for (const role of ["proof-writer", "spec-fix", "approver", "triage"]) writeFileSync(join(env.home, "roles", `${role}.md`), `You are ${role}.\n`);
  add(env.run, "phase_done"); // grill to verify
  const cycle = currentCycleDir(env.run);
  mkdirSync(join(cycle, "grill"), { recursive: true });
  writeFileSync(join(cycle, "grill", "SPEC.draft.md"), spec);
  const verify = join(cycle, "verify");
  mkdirSync(verify, { recursive: true });
  return { env, cycle, verify };
}

/** Fake deps: every node is live, the machine check gives `result`, sleep does nothing, and log keeps the lines. */
function fakeDeps(logs: string[] = [], result: "PASS" | "FAIL" | "ERROR" = "PASS"): Partial<DriveDeps> {
  return { live: () => true, check: () => result, sleep: () => {}, log: (line) => { logs.push(line); } };
}

/** A model folder with its result.md. */
function writeResult(verify: string, slug: string, text: string) {
  const dir = join(verify, "models", slug);
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "result.md"), text);
}

/** A node output: the body, then the STATUS line. */
function writeOutput(verify: string, id: string, body: string, status = "STATUS: done") {
  writeFileSync(join(verify, `${id}.md`), `${body}\n${status}\n`);
}

const cycleEvents = (run: Run): Event[] => readLines(join(currentCycleDir(run), "events.jsonl")).map((l) => JSON.parse(l));
const nodeOf = (run: Run, id: string) => loadState(run).state.nodes.get(id);
const taskOf = (cycle: string, id: string) => readFileSync(join(cycle, "tasks", `${id}.md`), "utf8");

/** Boot, pass a, and fail b with a counterexample: the round after it adds fix-r1. */
function toCex() {
  const t = inVerify();
  const logs: string[] = [];
  driveStep(t.env.run, fakeDeps(logs)); // boot: prove-a and prove-b
  writeResult(t.verify, "a", PASS);
  writeOutput(t.verify, "prove-a", "SUMMARY: rule a holds");
  writeResult(t.verify, "b", COUNTER);
  writeOutput(t.verify, "prove-b", "SUMMARY: rule b fails");
  driveStep(t.env.run, fakeDeps(logs)); // judge prove-a (done) and prove-b (fail, code 1)
  return { ...t, logs };
}

/** Write the output of fix-r<n>: the new spec draft and the marks. */
function writeFix(verify: string, id: string, body: string) {
  writeFileSync(join(verify, "SPEC.draft.md"), SPEC);
  writeOutput(verify, id, body);
}

test("boot: one round adds prove-a and prove-b with role proof-writer, writes their tasks, and starts both", () => {
  const { env, cycle } = inVerify();
  driveStep(env.run, fakeDeps());
  const st = loadState(env.run).state;
  expect(st.nodes.get("prove-a")).toMatchObject({ role: "proof-writer", status: "running" });
  expect(st.nodes.get("prove-b")).toMatchObject({ role: "proof-writer", status: "running" });
  expect(existsSync(join(cycle, "tasks", "prove-a.md"))).toBe(true);
  expect(existsSync(join(cycle, "tasks", "prove-b.md"))).toBe(true);
});

test("a pass: a PASS result and STATUS done make the next round record node_done", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps());
  writeResult(verify, "a", PASS);
  writeOutput(verify, "prove-a", "SUMMARY: rule a holds");
  driveStep(env.run, fakeDeps());
  expect(nodeOf(env.run, "prove-a")?.status).toBe("done");
  expect(cycleEvents(env.run).some((e) => e.kind === "node_done" && e.node === "prove-a")).toBe(true);
});

test("a counterexample: node_fail code 1, the story file, and the round after adds fix-r1 with no Fix round line", () => {
  const { env, cycle, verify } = toCex();
  const fail = cycleEvents(env.run).find((e) => e.kind === "node_fail" && e.node === "prove-b");
  expect(fail?.data).toMatchObject({ code: 1, sig: "counterexample b" });
  expect(existsSync(join(verify, "fixes", "b-r1.md"))).toBe(true);

  driveStep(env.run, fakeDeps());
  expect(nodeOf(env.run, "fix-r1")).toMatchObject({ role: "spec-fix", status: "running" });
  expect(taskOf(cycle, "fix-r1")).not.toContain("Fix round");
  expect(taskOf(cycle, "fix-r1").split("\n")[0]).toBe(`Write the full new spec to ${join(verify, "SPEC.draft.md")}.`);
  expect(existsSync(join(verify, "SPEC.r1.md"))).toBe(true);
});

// Each fake start waits 500 ms in acceptTrust, and this test starts several nodes: it needs more than 5 s.
test("fix kinds: the second fix says Fix round 2, the third says Fix round 3: weaken only", () => {
  const { env, cycle, verify } = toCex();
  driveStep(env.run, fakeDeps()); // fix-r1
  writeFix(verify, "fix-r1", FIX1 + "\n");
  driveStep(env.run, fakeDeps()); // fix-r1 done
  driveStep(env.run, fakeDeps()); // prove-b starts again
  writeResult(verify, "b", COUNTER);
  writeOutput(verify, "prove-b", "SUMMARY: rule b fails");
  driveStep(env.run, fakeDeps()); // prove-b fails again
  driveStep(env.run, fakeDeps()); // fix-r2
  expect(taskOf(cycle, "fix-r2")).toContain("Fix round 2: remove the cause with no new rule, or weaken.");

  writeFileSync(join(verify, "SPEC.draft.md"), SPEC);
  writeOutput(verify, "fix-r2", "SUMMARY: b is weakened\n\n## Fixes\n- b: weakened\n\n## Invariants\n- a: same\n- b: weakened: allows a stray");
  driveStep(env.run, fakeDeps()); // fix-r2 done
  driveStep(env.run, fakeDeps()); // prove-b starts again
  writeResult(verify, "b", COUNTER);
  writeOutput(verify, "prove-b", "SUMMARY: rule b fails");
  driveStep(env.run, fakeDeps()); // prove-b fails again
  driveStep(env.run, fakeDeps()); // fix-r3
  expect(taskOf(cycle, "fix-r3")).toContain("Fix round 3: weaken only.");
}, 30000);

test("after the fix: the fix is done, prove-b starts again with The spec changed, and no node is added for a", () => {
  const { env, cycle, verify } = toCex();
  driveStep(env.run, fakeDeps()); // fix-r1
  writeFix(verify, "fix-r1", FIX1);
  driveStep(env.run, fakeDeps()); // fix-r1 done
  driveStep(env.run, fakeDeps()); // prove-b starts again
  expect(nodeOf(env.run, "fix-r1")?.status).toBe("done");
  expect(nodeOf(env.run, "prove-b")?.status).toBe("running");
  expect(taskOf(cycle, "prove-b")).toContain("The spec changed:");
  const proveA = cycleEvents(env.run).filter((e) => e.kind === "node_add" && (e.node ?? "").startsWith("prove-a"));
  expect(proveA.length).toBe(1);
});

test("the gate, owner Me: one round writes the summary and the gate spec, the next ends the phase", () => {
  const { env, cycle, verify } = toCex();
  const logs: string[] = [];
  driveStep(env.run, fakeDeps(logs)); // fix-r1
  writeFix(verify, "fix-r1", FIX1);
  driveStep(env.run, fakeDeps(logs)); // fix-r1 done
  driveStep(env.run, fakeDeps(logs)); // prove-b starts again
  writeResult(verify, "b", PASS);
  writeOutput(verify, "prove-b", "SUMMARY: rule b holds");
  driveStep(env.run, fakeDeps(logs)); // prove-b done

  driveStep(env.run, fakeDeps(logs)); // write
  expect(existsSync(join(verify, "summary.md"))).toBe(true);
  expect(readFileSync(join(cycle, "gate", "SPEC.md"), "utf8")).toContain("## Verification");
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.written === true)).toBe(true);

  // The round that writes the gate also opens it, so the loop stops with "stop".
  const why = drive(env.run, fakeDeps(logs)).why;
  expect(why).toBe("stop");
  expect(loadState(env.run).state.phase).toBe("gate");
  expect(logs.join("\n")).toContain("GATE OPEN:");
});

// Each fake start waits 500 ms in acceptTrust, and this test starts several nodes: it needs more than 5 s.
test("the gate, owner Agent: an approver is added, its APPROVE ends the phase and approves as the agent", () => {
  const { env, verify } = toCex();
  setRunOptions(env.run, "auto", "full", "agent");
  const logs: string[] = [];
  driveStep(env.run, fakeDeps(logs)); // fix-r1
  writeFix(verify, "fix-r1", FIX1);
  driveStep(env.run, fakeDeps(logs)); // fix-r1 done
  driveStep(env.run, fakeDeps(logs)); // prove-b starts again
  writeResult(verify, "b", PASS);
  writeOutput(verify, "prove-b", "SUMMARY: rule b holds");
  driveStep(env.run, fakeDeps(logs)); // prove-b done
  driveStep(env.run, fakeDeps(logs)); // write
  driveStep(env.run, fakeDeps(logs)); // approve-r1 added
  expect(nodeOf(env.run, "approve-r1")).toMatchObject({ role: "approver", status: "running" });

  writeOutput(verify, "approve-r1", "VERDICT: APPROVE\n\n## Reason\nThe spec is clear.\n\n## Findings\nnone\n\n## Weakened\n");
  const why = drive(env.run, fakeDeps(logs)).why;
  expect(why).toBe("stop");
  expect(loadState(env.run).state.phase).toBe("exec");
  const approved = cycleEvents(env.run).filter((e) => e.kind === "approved");
  expect(approved[approved.length - 1].data?.by).toBe("agent");
}, 30000);

// Each fake start waits 500 ms in acceptTrust, and this test starts about 11 nodes: it needs more than 5 s.
test("a weakened invariant: with an accept line the run reaches exec; without it the gate comes back to the user", () => {
  const { env, verify } = toCex();
  setRunOptions(env.run, "auto", "full", "agent");
  const logs: string[] = [];
  driveStep(env.run, fakeDeps(logs)); // fix-r1
  writeFix(verify, "fix-r1", FIX1.replace("b: changed: D2 changed", "b: weakened: allows a stray"));
  driveStep(env.run, fakeDeps(logs)); // fix-r1 done
  driveStep(env.run, fakeDeps(logs)); // prove-b starts again
  writeResult(verify, "b", PASS);
  writeOutput(verify, "prove-b", "SUMMARY: rule b holds");
  driveStep(env.run, fakeDeps(logs)); // prove-b done
  driveStep(env.run, fakeDeps(logs)); // write
  driveStep(env.run, fakeDeps(logs)); // approve-r1 added
  writeOutput(verify, "approve-r1", "VERDICT: APPROVE\n\n## Reason\nok\n\n## Findings\nnone\n\n## Weakened\n- b: accept: cheap");
  expect(drive(env.run, fakeDeps(logs)).why).toBe("stop");
  expect(loadState(env.run).state.phase).toBe("exec");

  // The same run without the accept line: the phase ends at the gate, and the gate block says why.
  const other = toCex();
  setRunOptions(other.env.run, "auto", "full", "agent");
  const logs2: string[] = [];
  driveStep(other.env.run, fakeDeps(logs2));
  writeFix(other.verify, "fix-r1", FIX1.replace("b: changed: D2 changed", "b: weakened: allows a stray"));
  driveStep(other.env.run, fakeDeps(logs2));
  driveStep(other.env.run, fakeDeps(logs2));
  writeResult(other.verify, "b", PASS);
  writeOutput(other.verify, "prove-b", "SUMMARY: rule b holds");
  driveStep(other.env.run, fakeDeps(logs2));
  driveStep(other.env.run, fakeDeps(logs2));
  driveStep(other.env.run, fakeDeps(logs2));
  writeOutput(other.verify, "approve-r1", "VERDICT: APPROVE\n\n## Reason\nok\n\n## Findings\nnone");
  expect(drive(other.env.run, fakeDeps(logs2)).why).toBe("stop");
  expect(loadState(other.env.run).state.phase).toBe("gate");
  expect(logs2.join("\n")).toContain("The agent gate came back to you");
}, 30000);

// Each fake start waits 500 ms in acceptTrust, and this test starts several nodes: it needs more than 5 s.
test("triage RETRY: after 2 same failures a triage node is added; its RETRY makes the next round evolve and start prove-a with its task", () => {
  const { env, cycle, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 1, code 6
  driveStep(env.run, fakeDeps()); // start again
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 2, code 6
  driveStep(env.run, fakeDeps()); // triage-1 added
  expect(cycleEvents(env.run).find((e) => e.node === "triage-1" && e.kind === "node_add")?.data).toMatchObject({ role: "triage", target: "prove-a" });

  writeOutput(verify, "triage-1", "RETRY: use the Read tool\n\n## Task\nUse the Read tool on the model folder, then write result.md.");
  driveStep(env.run, fakeDeps()); // triage done
  driveStep(env.run, fakeDeps()); // evolve and start prove-a
  expect(cycleEvents(env.run).some((e) => e.kind === "node_evolve" && e.node === "prove-a")).toBe(true);
  expect(nodeOf(env.run, "prove-a")?.status).toBe("running");
  expect(taskOf(cycle, "prove-a")).toContain("Use the Read tool on the model folder, then write result.md.");
}, 30000);

test("triage BLOCK: the next round blocks prove-a and appends the blocked comment", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 1
  driveStep(env.run, fakeDeps()); // start again
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 2
  driveStep(env.run, fakeDeps()); // triage-1 added
  writeOutput(verify, "triage-1", "BLOCK: no bend binary");
  driveStep(env.run, fakeDeps()); // triage done
  driveStep(env.run, fakeDeps()); // block prove-a
  expect(nodeOf(env.run, "prove-a")?.blocked).toBe(true);
  const comments = cycleEvents(env.run).filter((e) => e.kind === "comment").map((e) => String(e.data?.text));
  expect(comments.some((t) => t.startsWith("blocked: prove-a needs you:"))).toBe(true);
});

test("a 40-character slug gets a proof node whose id is at most 41 characters; its slug data is the full slug", () => {
  const slug = "q".repeat(40);
  const { env, cycle } = inVerify(`# Spec\n\n## 5. Invariants\n1. ${slug}: the only rule\n`);
  driveStep(env.run, fakeDeps());
  const add = cycleEvents(env.run).find((e) => e.kind === "node_add" && e.data?.role === "proof-writer");
  expect(add).toBeDefined();
  expect((add!.node ?? "").length).toBeLessThanOrEqual(41);
  expect(add!.data?.slug).toBe(slug);
  expect(existsSync(join(cycle, "tasks", `${add!.node}.md`))).toBe(true);
});

test("two slugs that cut to the same id get different ids, both at most 41 characters", () => {
  const head = "x".repeat(35);
  const { env } = inVerify(`# Spec\n\n## 5. Invariants\n1. ${head}a: first rule\n2. ${head}b: second rule\n`);
  driveStep(env.run, fakeDeps());
  const ids = cycleEvents(env.run).filter((e) => e.kind === "node_add").map((e) => e.node ?? "");
  expect(ids.length).toBe(2);
  expect(new Set(ids).size).toBe(2);
  for (const id of ids) expect(id.length).toBeLessThanOrEqual(41);
});

test("no progress: a snapshot that is refused every round ends drive after 5 rounds with the comment", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot: prove-a and prove-b running
  writeResult(verify, "a", PASS);
  writeOutput(verify, "prove-a", "SUMMARY: rule a holds");
  // The machine check is called for the finished proof, so every snapshot after this is refused.
  const logs: string[] = [];
  const broken = { ...fakeDeps(logs), check: () => { throw new Refused("the machine check is down"); } };
  const result = drive(env.run, broken);
  expect(result).toEqual({ rounds: 60, why: "no progress" });
  const stop = cycleEvents(env.run).filter((e) => e.kind === "comment" && String(e.data?.text).startsWith("blocked: forge drive made no progress"));
  expect(stop.map((e) => e.data?.text)).toEqual(["blocked: forge drive made no progress: the machine check is down"]);
  expect(readFileSync(join(verify, "coord-log.md"), "utf8")).toContain("blocked: forge drive made no progress: the machine check is down");
}, 30000);

test("a refused snapshot is retried: after 3 refusals the loop goes on, and each refusal is logged", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot: prove-a and prove-b running
  writeResult(verify, "a", PASS);
  writeOutput(verify, "prove-a", "SUMMARY: rule a holds");
  writeResult(verify, "b", PASS);
  writeOutput(verify, "prove-b", "SUMMARY: rule b holds");
  const logs: string[] = [];
  let checks = 0;
  const flaky = { ...fakeDeps(logs), check: () => { checks++; if (checks <= 3) throw new Refused("the spec is half written"); return "PASS" as const; } };
  const result = drive(env.run, flaky);
  expect(result.why).toBe("stop");
  expect(loadState(env.run).state.phase).toBe("gate");
  expect(logs.some((l) => l.includes("the spec is half written"))).toBe(true);
  expect(readFileSync(join(verify, "coord-log.md"), "utf8")).toContain("the spec is half written");
}, 30000);

const FIX_BOTH = "SUMMARY: both rules change\n\n## Fixes\n- a: a changed\n- b: b changed\n\n## Invariants\n- a: changed: a is stricter\n- b: changed: b is stricter\n";

// The first real run: both proofs found a counterexample, a fix changed both, and the restarted proofs had old files on disk.
test("replay: both proofs restart after a fix and wait for new files; the old files are not judged; then they pass", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot: prove-a and prove-b
  writeResult(verify, "a", COUNTER);
  writeOutput(verify, "prove-a", "SUMMARY: rule a fails");
  writeResult(verify, "b", COUNTER);
  writeOutput(verify, "prove-b", "SUMMARY: rule b fails");
  driveStep(env.run, fakeDeps()); // both fail with a counterexample
  driveStep(env.run, fakeDeps()); // fix-r1 added
  expect(nodeOf(env.run, "fix-r1")).toMatchObject({ role: "spec-fix", status: "running" });
  writeFix(verify, "fix-r1", FIX_BOTH);
  driveStep(env.run, fakeDeps()); // fix-r1 done
  driveStep(env.run, fakeDeps()); // both proofs start again
  expect(nodeOf(env.run, "prove-a")?.status).toBe("running");
  expect(nodeOf(env.run, "prove-b")?.status).toBe("running");

  for (let i = 0; i < 3; i++) driveStep(env.run, fakeDeps()); // no new file: both only wait
  const fails = (id: string) => cycleEvents(env.run).filter((e) => e.kind === "node_fail" && e.node === id).length;
  expect(fails("prove-a")).toBe(1);
  expect(fails("prove-b")).toBe(1);
  expect(nodeOf(env.run, "prove-a")?.status).toBe("running");
  expect(nodeOf(env.run, "prove-b")?.status).toBe("running");
  expect(nodeOf(env.run, "fix-r2")).toBeUndefined();

  writeResult(verify, "a", PASS);
  writeOutput(verify, "prove-a", "SUMMARY: rule a holds");
  writeResult(verify, "b", PASS);
  writeOutput(verify, "prove-b", "SUMMARY: rule b holds");
  driveStep(env.run, fakeDeps()); // both pass
  expect(nodeOf(env.run, "prove-a")?.status).toBe("done");
  expect(nodeOf(env.run, "prove-b")?.status).toBe("done");
  expect(existsSync(join(verify, "prove-a.try1.md"))).toBe(true);
  expect(existsSync(join(verify, "models", "a", "result.try1.md"))).toBe(true);
  expect(existsSync(join(verify, "prove-b.try1.md"))).toBe(true);
  expect(existsSync(join(verify, "models", "b", "result.try1.md"))).toBe(true);
}, 30000);

test("waiting: six rounds of Wait do not count as no progress; when the output appears, drive goes on", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot: prove-a and prove-b running, no output yet
  let sleeps = 0;
  const logs: string[] = [];
  const deps = {
    ...fakeDeps(logs),
    sleep: () => {
      // Each Wait round sleeps 12 times (60 s in 5 s steps). The outputs appear on the last sleep of the sixth round.
      sleeps++;
      if (sleeps === 6 * 12) {
        writeResult(verify, "a", PASS);
        writeOutput(verify, "prove-a", "SUMMARY: rule a holds");
        writeResult(verify, "b", PASS);
        writeOutput(verify, "prove-b", "SUMMARY: rule b holds");
      }
    },
  };
  const result = drive(env.run, deps);
  expect(sleeps).toBeGreaterThanOrEqual(6 * 12);
  expect(result.why).not.toBe("no progress");
  expect(result.why).toBe("stop");
  expect(cycleEvents(env.run).some((e) => e.kind === "node_done" && e.node === "prove-a")).toBe(true);
  expect(loadState(env.run).state.phase).toBe("gate");
});

/** A round answer for the loop tests: continue, no event, no refusal, not a wait. */
const ROUND = (over: Partial<RoundResult> = {}): RoundResult => ({ why: "continue", key: '["K"]', events: 0, refused: null, waited: false, ...over });

test("driveLoop: a round that answers stop ends the loop, and the result counts the rounds", () => {
  const { env } = inVerify();
  const answers = [ROUND({ key: '["A"]', events: 1 }), ROUND({ key: '["B"]', events: 2 }), ROUND({ why: "stop", key: '["Stop"]' })];
  let i = 0;
  expect(driveLoop(env.run, () => answers[i++], fakeDeps())).toEqual({ rounds: 3, why: "stop" });
});

test("driveLoop: the same key with no new event is no progress, with the comment and the log line", () => {
  const { env, verify } = inVerify();
  const logs: string[] = [];
  // The first round sets the key, the next five count to 5, and the sixth round stops the loop.
  const result = driveLoop(env.run, () => ROUND({ key: '["same"]' }), fakeDeps(logs));
  expect(result).toEqual({ rounds: 6, why: "no progress" });
  const reason = 'blocked: forge drive made no progress: ["same"]';
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.text === reason)).toBe(true);
  expect(readFileSync(join(verify, "coord-log.md"), "utf8")).toContain(reason);
  expect(logs).toContain(reason);
});

test("driveLoop: six rounds that only waited, with the same key, do not stop the loop", () => {
  const { env } = inVerify();
  let calls = 0;
  const result = driveLoop(env.run, () => {
    calls++;
    return calls <= 6 ? ROUND({ key: '["wait"]', waited: true }) : ROUND({ why: "stop", key: '["Stop"]' });
  }, fakeDeps());
  expect(result).toEqual({ rounds: 7, why: "stop" });
});

test("driveLoop: 60 refused rounds with no new event are no progress, and the comment has the refused message", () => {
  const { env, verify } = inVerify();
  const logs: string[] = [];
  const result = driveLoop(env.run, () => ROUND({ key: "[]", refused: "the machine check is down" }), fakeDeps(logs));
  expect(result).toEqual({ rounds: 60, why: "no progress" });
  const reason = "blocked: forge drive made no progress: the machine check is down";
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.text === reason)).toBe(true);
  expect(readFileSync(join(verify, "coord-log.md"), "utf8")).toContain(reason);
});

test("driveLoop: three refused rounds, then a good round, then stop: the loop goes on", () => {
  const { env } = inVerify();
  const answers = [
    ROUND({ key: "[]", refused: "the spec is half written" }),
    ROUND({ key: "[]", refused: "the spec is half written" }),
    ROUND({ key: "[]", refused: "the spec is half written" }),
    ROUND({ key: '["A"]', events: 1 }),
    ROUND({ why: "stop", key: '["Stop"]' }),
  ];
  let i = 0;
  expect(driveLoop(env.run, () => answers[i++], fakeDeps())).toEqual({ rounds: 5, why: "stop" });
  expect(i).toBe(5);
});

test("driveRound: at boot one round adds the proof nodes and answers continue with a key", () => {
  const { env } = inVerify();
  const r = driveRound(env.run, fakeDeps());
  expect(r.why).toBe("continue");
  expect(r.key.length).toBeGreaterThan(2);
  expect(r.refused).toBeNull();
  expect(r.events).toBeGreaterThan(0);
  expect(nodeOf(env.run, "prove-a")).toMatchObject({ role: "proof-writer" });
});

test("driveRound: in the gate phase a round answers phase ended", () => {
  const { env } = inVerify();
  add(env.run, "phase_done"); // verify to gate
  expect(driveRound(env.run, fakeDeps())).toMatchObject({ why: "phase ended", refused: null });
});

test("parseRound: a good last line is the result; a non-zero exit or no JSON is a refused round", () => {
  const good = ROUND({ key: '["A"]', events: 4 });
  expect(parseRound(0, `log line\n${JSON.stringify(good)}\n`, 4)).toEqual(good);
  const failed = parseRound(1, "boom", 4);
  expect(failed.refused).toBe("round process failed: 1: boom");
  expect(failed.events).toBe(4);
  expect(parseRound(0, "no json here", 2).refused).toBe("round process failed: 0: no json here");
});

test("judge stores the outcome and the summary of a proof in its node_done event", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot
  writeResult(verify, "a", PASS);
  writeOutput(verify, "prove-a", "SUMMARY: rule a holds");
  driveStep(env.run, fakeDeps()); // prove-a judged
  const done = cycleEvents(env.run).find((e) => e.kind === "node_done" && e.node === "prove-a");
  expect(done?.data).toMatchObject({ outcome: "Pass", summary: "rule a holds" });
});

test("judge stores the marks of a spec fix in its node_done event", () => {
  const { env, verify } = toCex();
  driveStep(env.run, fakeDeps()); // fix-r1
  writeFix(verify, "fix-r1", FIX1);
  driveStep(env.run, fakeDeps()); // fix-r1 judged
  const done = cycleEvents(env.run).find((e) => e.kind === "node_done" && e.node === "fix-r1");
  expect(done?.data).toMatchObject({ outcome: "FixOk", summary: "b changes the rule", marks: { a: "same", b: "changed" } });
}, 30000);

test("judge stores the outcome and the accepted weakenings of an approver in its node_done event", () => {
  const { env, verify } = toCex();
  setRunOptions(env.run, "auto", "full", "agent");
  driveStep(env.run, fakeDeps()); // fix-r1
  writeFix(verify, "fix-r1", FIX1);
  driveStep(env.run, fakeDeps()); // fix-r1 judged
  driveStep(env.run, fakeDeps()); // prove-b starts again
  writeResult(verify, "b", PASS);
  writeOutput(verify, "prove-b", "SUMMARY: rule b holds");
  driveStep(env.run, fakeDeps()); // prove-b judged
  driveStep(env.run, fakeDeps()); // write
  driveStep(env.run, fakeDeps()); // approve-r1 added
  writeOutput(verify, "approve-r1", "VERDICT: APPROVE\n\n## Reason\nok\n\n## Findings\nnone\n\n## Weakened\n- b: accept: cheap");
  driveStep(env.run, fakeDeps()); // approve-r1 judged
  const done = cycleEvents(env.run).find((e) => e.kind === "node_done" && e.node === "approve-r1");
  expect(done?.data).toMatchObject({ outcome: "Approved", accepted: ["b"] });
}, 30000);

test("two triage nodes for one target: the block comment has the reason of the newest triage", () => {
  const { env, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 1
  driveStep(env.run, fakeDeps()); // start again
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 2
  driveStep(env.run, fakeDeps()); // triage-1 added
  writeOutput(verify, "triage-1", "RETRY: use the Read tool\n\n## Task\nUse the Read tool on the model folder.");
  driveStep(env.run, fakeDeps()); // triage-1 done
  driveStep(env.run, fakeDeps()); // evolve and start prove-a
  writeOutput(verify, "prove-a", "SUMMARY: rule a", "STATUS: failed: still broken");
  add(env.run, "node_add", "triage-2", { role: "triage", target: "prove-a" });
  add(env.run, "node_start", "triage-2");
  writeOutput(verify, "triage-2", "BLOCK: no bend binary");
  driveStep(env.run, fakeDeps()); // prove-a fails, triage-2 done
  driveStep(env.run, fakeDeps()); // block prove-a
  const comments = cycleEvents(env.run).filter((e) => e.kind === "comment").map((e) => String(e.data?.text));
  expect(comments.find((t) => t.startsWith("blocked: prove-a needs you:"))).toContain("no bend binary");
}, 30000);

test("a triage RETRY task that starts with -- reaches the start with a first line that is not a flag", () => {
  const { env, cycle, verify } = inVerify();
  driveStep(env.run, fakeDeps()); // boot
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 1
  driveStep(env.run, fakeDeps()); // start again
  writeOutput(verify, "prove-a", "SUMMARY: rule a");
  driveStep(env.run, fakeDeps()); // fail 2
  driveStep(env.run, fakeDeps()); // triage-1 added
  writeOutput(verify, "triage-1", "RETRY: the flag\n\n## Task\n--help\n");
  driveStep(env.run, fakeDeps()); // triage done
  driveStep(env.run, fakeDeps()); // evolve and start prove-a
  const first = "Task from the triage of an earlier failed try:";
  expect(taskOf(cycle, "prove-a").split("\n")[0]).toBe(first);
  const arg = hcCalls(env).filter((c) => c[0] === "run").flat().find((a) => a.startsWith(first));
  expect(arg).toBeDefined();
  expect(arg!.startsWith("-")).toBe(false);
  expect(arg!.split("\n")[0]).toBe(first);
});

test("a fix-r0 node does not count as a fix round: the first counterexample fix is fix-r1, not a later round", () => {
  const { env, cycle, verify } = inVerify();
  add(env.run, "node_add", "fix-r0", { role: "spec-fix" });
  add(env.run, "node_start", "fix-r0");
  add(env.run, "node_done", "fix-r0", { outcome: "FixOk", summary: "gate comment" });
  driveStep(env.run, fakeDeps()); // boot: prove-a and prove-b
  writeResult(verify, "a", PASS);
  writeOutput(verify, "prove-a", "SUMMARY: rule a holds");
  writeResult(verify, "b", COUNTER);
  writeOutput(verify, "prove-b", "SUMMARY: rule b fails");
  driveStep(env.run, fakeDeps()); // both judged
  driveStep(env.run, fakeDeps()); // fix added
  expect(nodeOf(env.run, "fix-r1")).toMatchObject({ role: "spec-fix", status: "running" });
  expect(nodeOf(env.run, "fix-r2")).toBeUndefined();
  expect(taskOf(cycle, "fix-r1")).not.toContain("Fix round");
});
