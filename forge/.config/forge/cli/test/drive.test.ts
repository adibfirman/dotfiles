import { expect, test } from "bun:test";
import { chmodSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir, loadState, readLines, type Run } from "../src/append";
import { setFixRounds } from "../src/config";
import { driveLoop, driveRound, parseRound, type DriveDeps, type RoundResult } from "../src/drive";
import type { Event } from "../src/events";
import { setRunOptions } from "../src/init";
import { addRef } from "../src/refs";
import { verifyView } from "../src/snapshot";
import { nodeSpawnId, spawnInfo } from "../src/spawn";
import { followup } from "../src/agents";
import { add, hcCalls, setAgent, setup, toExec, type Env } from "./helpers";

// The fake agent answers every running node with the output a good agent would write. A test changes one answer
// with the `over` map (node id to the whole output text) or with the options below.

const OK = "STATUS: done\n";
/** The laws file of a round. A fix round (n from 1) has its ## Changed decisions section, with the rule D1 changed. */
const LAWS_FOR = (slugs: string[], fix = false) =>
  `## Invariants\n${slugs.map((s, i) => `${i + 1}. ${s}: the ${s} rule holds\n   promise: P1`).join("\n")}\n## Promises\nP1: ${slugs.join(", ")}\n## Decisions\nD1: modelled\n` +
  (fix ? "## Changed decisions\nD1: the rule is stricter | was: the rule | why: a counterexample\n" : "");
const PASS = "VERDICT: PASS\nMUTATION: caught\n";
const COUNTER = "VERDICT: COUNTEREXAMPLE\nMUTATION: caught\n\n## Use case\nA sends the order twice.\n";
const SPEC = "# Spec\n\n## 1. Goal\nSell tea.\n\n## 2. Decisions\nD1: Sell tea.\nREF: none: the request\n\n## 3. Promises\nP1: nothing is lost\n\n## 4. Out of scope\nNone\n";

interface Opts {
  over?: Record<string, string>;
  laws?: string[];          // the law slugs of laws.md
  cex?: string[];           // slugs whose proof finds a counterexample
  unverified?: string[];    // slugs whose proof answers UNVERIFIED every time
  badProof?: string[];      // slugs whose proof answers PASS but has no PROOF.bend (signature 8)
  fixMarks?: Record<string, string>; // the mark of a slug in a fix round (laws-r<n>, n from 1), e.g. "same: ..."
  fixModel?: string;        // the text of MODEL.bend written by a fix round
  checkFaults?: number;     // the first N check nodes report FAULT
  logs?: string[];
  deps?: Partial<DriveDeps>;
}

/** The deps of every test: every node is live, the machine checks pass, and sleep does nothing. */
function fakeDeps(logs: string[] = [], over: Partial<DriveDeps> = {}): Partial<DriveDeps> {
  return {
    live: () => true,
    check: () => "PASS",
    lawCheck: () => ({ ok: true, out: "" }),
    fileLines: () => 10,
    isCommit: () => true,
    sleep: () => {},
    log: (line) => { logs.push(line); },
    ...over,
  };
}

const cycleEvents = (run: Run): Event[] => readLines(join(currentCycleDir(run), "events.jsonl")).map((l) => JSON.parse(l));
const nodeOf = (run: Run, id: string) => loadState(run).state.nodes.get(id);

function write(file: string, text: string) {
  mkdirSync(join(file, ".."), { recursive: true });
  writeFileSync(file, text);
}

/** The output of one running node, written by the fake agent. Null when this node is not answered here. */
function answer(env: Env, opts: Opts, id: string, slug: string | undefined): string | null {
  const cycle = currentCycleDir(env.run);
  const grill = join(cycle, "grill");
  const verify = join(cycle, "verify");
  const exec = join(cycle, "exec");
  const slugs = opts.laws ?? ["a"];
  if (id === "grill-me") return null; // the test writes its round files itself
  if (id === "grill-r1") {
    write(join(grill, "round-1.md"), "Q1 [fact]: where is the price list?\nQ2 [choice]: tea or coffee?\nDECISION: tea\nREASON: the request says tea\n");
    return `NEXT: questions\nSUMMARY: asks two questions\n${OK}`;
  }
  if (/^grill-r\d+$/.test(id)) {
    write(join(grill, "SPEC.md"), SPEC);
    return `NEXT: recap\nSUMMARY: recap written\n${OK}`;
  }
  if (/^find-r\d+$/.test(id)) return `## Q1\nANSWER: the price list is in the repo\nREF: none: searched the repo\n${OK}`;
  if (/^laws-r\d+$/.test(id)) {
    // A fix round (laws-r<n>, n from 1) changes every law that has a counterexample, as the guard requires.
    const fix = /^laws-r([1-9]\d*)$/.test(id);
    write(join(verify, "laws.md"), LAWS_FOR(slugs, fix));
    write(join(verify, "model", "MODEL.bend"), fix && opts.fixModel !== undefined ? opts.fixModel : "model\n");
    for (const s of slugs) write(join(verify, "laws", s, "LAWS.bend"), `import ../../model/MODEL.bend as M\n\nlaw ${s.replace(/-/g, "_")}:\n  {M.inv_${s.replace(/-/g, "_")}(M.init()) == True{} : Bool}\n`);
    const mark = (s: string) => (fix && opts.fixMarks?.[s]) || (fix && opts.cex?.includes(s) ? "changed: the rule is stricter" : "new: first rule");
    return `## Invariants\n${slugs.map((s) => `- ${s}: ${mark(s)}`).join("\n")}\n## Fixes\nnone\nSUMMARY: ${slugs.length} laws\n${OK}`;
  }
  if (/^prove-/.test(id) && slug !== undefined && opts.unverified?.includes(slug)) {
    write(join(verify, "laws", slug, "result.md"), "VERDICT: UNVERIFIED\nMUTATION: n/a\n## Blocked\nBend found no proof\n");
    return `SUMMARY: rule ${slug} unverified\n${OK}`;
  }
  if (/^prove-/.test(id) && slug !== undefined && opts.badProof?.includes(slug)) {
    write(join(verify, "laws", slug, "result.md"), "VERDICT: PASS\nMUTATION: caught\n");
    return `SUMMARY: rule ${slug} checked\n${OK}`;
  }
  if (/^prove-/.test(id) && slug !== undefined) {
    // The proof files that the judge reads: a PASS needs PROOF.bend and a mutant, a counterexample needs cex/PROOF.bend.
    const folder = join(verify, "laws", slug);
    if (opts.cex?.includes(slug)) {
      write(join(folder, "cex", "PROOF.bend"), "def C.x(): {==}\n");
      write(join(folder, "result.md"), COUNTER);
    } else {
      write(join(folder, "PROOF.bend"), "def L.x(): {==}\n");
      write(join(folder, "mutant", "MODEL.bend"), "mutant model\n");
      write(join(folder, "mutant", "LAWS.bend"), `import ../../model/MODEL.bend as M\n\nlaw ${slug.replace(/-/g, "_")}:\n  {M.inv_${slug.replace(/-/g, "_")}(M.init()) == True{} : Bool}\n`);
      write(join(folder, "mutant", "PROOF.bend"), "def X.x(): {==}\n");
      write(join(folder, "result.md"), PASS);
    }
    return `SUMMARY: rule ${slug} checked\n${OK}`;
  }
  if (id === "brief") {
    write(join(exec, "plan.md"), "- 01-a | wave 1 | files: src/a.ts | laws: a\n");
    write(join(exec, "briefs", "01-a.md"), "# Brief\nChange src/a.ts.\n");
    return `SUMMARY: one brief\n${OK}`;
  }
  if (/^(impl|fix)-/.test(id)) return `SUMMARY: done\n${OK}`;
  const check = /^check-r(\d+)$/.exec(id);
  if (check) {
    const n = Number(check[1]);
    const laws = slugs.map((s) => `- ${s} | src/a.ts:1 | holds`).join("\n");
    if (n <= (opts.checkFaults ?? 0)) {
      return `VERDICT: FAULT\n## Laws\n${laws}\n## Review\nnone\n## Tests\nnone\n## Faults\n- fix the rule\n${OK}`;
    }
    return `VERDICT: PASS\n## Laws\n${laws}\n## Review\nnone\n## Tests\nnone\n${OK}`;
  }
  if (id === "commit") return `## Commit\nabc1234\n## Files\n- src/a.ts\n${OK}`;
  if (/^triage-setup-\d+$/.test(id)) return null; // a setup triage belongs to an old run: no agent answers it
  throw new Error(`the fake agent has no answer for ${id}`);
}

/** Writes the output of every running node that has none yet. */
function answerAll(env: Env, opts: Opts): void {
  const cycle = currentCycleDir(env.run);
  const events = cycleEvents(env.run);
  for (const [id, node] of loadState(env.run).state.nodes) {
    if (node.status !== "running") continue;
    const out = join(cycle, node.phase, `${id}.md`);
    if (existsSync(out)) continue;
    const slug = events.find((e) => e.kind === "node_add" && e.node === id)?.data?.slug;
    const text = opts.over?.[id] ?? answer(env, opts, id, typeof slug === "string" ? slug : undefined);
    if (text !== null) write(out, text);
  }
}

/** One round, after the fake agents answered the running nodes. */
function step(env: Env, opts: Opts = {}): RoundResult {
  answerAll(env, opts);
  return driveRound(env.run, fakeDeps(opts.logs ?? [], opts.deps));
}

/** Rounds until the run answers something other than continue, or the limit. */
function runUntilEnd(env: Env, opts: Opts = {}, limit = 150): RoundResult {
  let r = step(env, opts);
  for (let i = 1; i < limit && r.why === "continue"; i++) r = step(env, opts);
  return r;
}

test("a full run in auto mode: grill, verify and exec reach the end, and the report has the commit", () => {
  const env = setup();
  const r = runUntilEnd(env);
  expect(r.why).toBe("run ended");
  expect(loadState(env.run).state.phase).toBe("done");
  const report = readFileSync(join(currentCycleDir(env.run), "report.md"), "utf8");
  expect(report).toContain("Commit: abc1234");
  expect(report).toContain("## Changed promises and decisions\n\nNone\n");
  expect(cycleEvents(env.run).some((e) => e.kind === "node_done" && e.node === "commit")).toBe(true);
  expect(cycleEvents(env.run).find((e) => e.kind === "node_done" && e.node === "impl-01-a")?.data?.outcome).toEqual({ kind: "Pass" });
}, 120000);

test("a counterexample in verify: its story is kept, and laws-r1 starts from a copy of the laws", () => {
  const env = setup();
  add(env.run, "phase_done"); // grill to verify
  write(join(currentCycleDir(env.run), "grill", "SPEC.md"), SPEC); // law-generate reads the recap of the grill phase
  const opts: Opts = { laws: ["a", "b"], cex: ["b"] };
  for (let i = 0; i < 40 && !nodeOf(env.run, "laws-r1"); i++) step(env, opts);
  const cycle = currentCycleDir(env.run);
  expect(existsSync(join(cycle, "verify", "fixes", "b-r1.md"))).toBe(true);
  const fail = cycleEvents(env.run).find((e) => e.kind === "node_fail" && e.node === "prove-b");
  expect(fail?.data).toMatchObject({ code: 1, sig: "counterexample b" });
  expect(existsSync(join(cycle, "verify", "laws.r1.md"))).toBe(true);

  // While laws-r1 runs, the view keeps the laws of its copy, even when laws.md is half written.
  step(env, opts); // start laws-r1
  expect(nodeOf(env.run, "laws-r1")?.status).toBe("running");
  writeFileSync(join(cycle, "verify", "laws.md"), "## Invariants\n1. zz: half written\n");
  expect(verifyView(env.run, fakeDeps()).laws.map((l) => l.slug)).toEqual(["a", "b"]);

  // The fix round changed b, so after laws-r1 is judged, the proof of b starts again.
  const restartedAfterFix = (): boolean => {
    const ev = cycleEvents(env.run);
    const done = ev.findIndex((e) => e.kind === "node_done" && e.node === "laws-r1");
    return done >= 0 && ev.some((e, i) => i > done && e.kind === "node_start" && e.node === "prove-b");
  };
  for (let i = 0; i < 60 && !restartedAfterFix(); i++) step(env, opts);
  expect(restartedAfterFix()).toBe(true);
}, 120000);

test("a fix round that changes the model starts every proof again, also the proof of a law marked same, before verify ends", () => {
  const env = setup();
  add(env.run, "phase_done"); // grill to verify
  write(join(currentCycleDir(env.run), "grill", "SPEC.md"), SPEC); // law-generate reads the recap of the grill phase
  const opts: Opts = {
    laws: ["a", "b"],
    cex: ["a"],
    fixMarks: { a: "changed: the rule is stricter", b: "same: the sentence did not change" },
    fixModel: "model v2\n",
  };
  const ev = (): Event[] => cycleEvents(env.run);
  const indexOf = (kind: string, id: string, after = -1): number => ev().findIndex((e, i) => i > after && e.kind === kind && e.node === id);
  for (let i = 0; i < 40 && indexOf("node_done", "laws-r1") < 0; i++) step(env, opts);
  expect(indexOf("node_done", "laws-r1")).toBeGreaterThanOrEqual(0);
  // The counterexample of a is found once: the proof of a that starts again passes.
  opts.cex = [];
  const law1 = indexOf("node_done", "laws-r1");
  // The proof of a is a failed node, so it starts again under its own id. The proof of b is Stale, so a new node proves it.
  const proved = (id: string): boolean => indexOf("node_done", id, law1) >= 0;
  for (let i = 0; i < 80 && !(proved("prove-a") && proved("prove-b-c1")); i++) step(env, opts);
  expect(indexOf("node_start", "prove-a", law1)).toBeGreaterThanOrEqual(0);
  expect(indexOf("node_start", "prove-b-c1", law1)).toBeGreaterThanOrEqual(0);
  expect(proved("prove-a")).toBe(true);
  expect(proved("prove-b-c1")).toBe(true);
  // Verify ends after both proofs: exec starts its brief only then.
  for (let i = 0; i < 60 && indexOf("node_start", "brief") < 0; i++) step(env, opts);
  const briefAt = indexOf("node_start", "brief");
  expect(briefAt).toBeGreaterThan(Math.max(indexOf("node_done", "prove-a", law1), indexOf("node_done", "prove-b-c1", law1)));
}, 120000);

test("a proof that starts again keeps its old PROOF.bend, cex/, and mutant/ as .try1 files", () => {
  const env = setup();
  add(env.run, "phase_done"); // grill to verify
  write(join(currentCycleDir(env.run), "grill", "SPEC.md"), SPEC); // law-generate reads the recap of the grill phase
  const opts: Opts = { laws: ["a", "b"], cex: ["b"] };
  for (let i = 0; i < 40 && !nodeOf(env.run, "laws-r1"); i++) step(env, opts);
  // The proof of b has failed with a counterexample; its files are written before it starts again.
  const laws = join(currentCycleDir(env.run), "verify", "laws", "b");
  write(join(laws, "PROOF.bend"), "def L.b(): {==}\n");
  write(join(laws, "cex", "PROOF.bend"), "def C.x(): {==}\n");
  write(join(laws, "mutant", "PROOF.bend"), "def X.x(): {==}\n");
  const started = (): number => cycleEvents(env.run).filter((e) => e.kind === "node_start" && e.node === "prove-b").length;
  for (let i = 0; i < 60 && started() < 2; i++) step(env, opts);
  expect(started()).toBe(2);
  expect(existsSync(join(laws, "PROOF.try1.bend"))).toBe(true);
  expect(existsSync(join(laws, "cex.try1"))).toBe(true);
  expect(existsSync(join(laws, "mutant.try1"))).toBe(true);
  expect(existsSync(join(laws, "PROOF.bend"))).toBe(false);
}, 120000);

test("a check fault: one fix round, the check passes again, and the run ends", () => {
  const env = setup();
  const r = runUntilEnd(env, { checkFaults: 1 });
  expect(r.why).toBe("run ended");
  expect(nodeOf(env.run, "fix-r1")).toMatchObject({ status: "done", wave: 2 });
  expect(nodeOf(env.run, "check-r2")?.status).toBe("done");
  expect(readFileSync(join(currentCycleDir(env.run), "report.md"), "utf8")).toContain("Fix rounds used: 1");
}, 120000);

test("three check faults: two fix rounds, then a stop with a report", () => {
  const env = setup();
  const r = runUntilEnd(env, { checkFaults: 3 });
  expect(r.why).toBe("stop");
  expect(nodeOf(env.run, "fix-r2")?.status).toBe("done");
  expect(nodeOf(env.run, "fix-r3")).toBeUndefined();
  const cycle = currentCycleDir(env.run);
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && String(e.data?.text).startsWith("blocked: the check still finds faults after the fix rounds"))).toBe(true);
  expect(readFileSync(join(cycle, "report.md"), "utf8")).toContain("Stopped: the check still finds faults after the fix rounds");
}, 120000);

test("fix rounds 0: the first check fault stops the run, with no fix round", () => {
  const env = setup();
  setFixRounds(env.repo, 0);
  const r = runUntilEnd(env, { checkFaults: 1 });
  expect(r.why).toBe("stop");
  expect(nodeOf(env.run, "fix-r1")).toBeUndefined();
}, 120000);

test("fix rounds 3: a third fix round runs after three check faults, and the run ends", () => {
  const env = setup();
  setFixRounds(env.repo, 3);
  const r = runUntilEnd(env, { checkFaults: 3 });
  expect(r.why).toBe("run ended");
  expect(nodeOf(env.run, "fix-r3")?.status).toBe("done");
  expect(nodeOf(env.run, "check-r4")?.status).toBe("done");
}, 120000);

test("an old run folder with a setup.json and a triage-setup-1 node loads and runs to the end", () => {
  const env = setup();
  writeFileSync(join(env.run.dir, "setup.json"), JSON.stringify({ ok: false, command: "false", tries: 1, at: "2026-11-22T00:00:00.000Z" }) + "\n");
  add(env.run, "node_add", "triage-setup-1", { role: "triage", target: "setup", command: "false" });
  add(env.run, "node_start", "triage-setup-1");
  add(env.run, "node_done", "triage-setup-1", { outcome: { kind: "Retry" } });
  const r = runUntilEnd(env);
  expect(r.why).toBe("run ended");
  expect(loadState(env.run).state.phase).toBe("done");
}, 120000);

test("the first round runs no install and no baseline: a lockfile starts no install, and the grill node is added", () => {
  const env = setup();
  writeFileSync(join(env.repo, "pnpm-lock.yaml"), "");
  const r = driveRound(env.run, fakeDeps());
  expect(r.why).toBe("continue");
  expect(r.refused).toBeNull();
  expect(nodeOf(env.run, "grill-r1")).toBeDefined();
  expect(nodeOf(env.run, "triage-setup-1")).toBeUndefined();
  expect(existsSync(join(currentCycleDir(env.run), "baseline.json"))).toBe(false);
  expect(existsSync(join(env.run.dir, "setup.json"))).toBe(false);
}, 120000);

test("a follow-up cycle with no grill option runs in auto, even when the run is mode me: it adds grill-r1, not grill-me", () => {
  const env = setup();
  setRunOptions(env.run, "me");
  toExec(env.run);
  add(env.run, "phase_done");
  const r = followup(env.run, "small thing", "user");
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "small", reason: "follow-up", followup: r.id });
  driveRound(env.run, fakeDeps());
  expect(nodeOf(env.run, "grill-r1")).toBeDefined();
  expect(nodeOf(env.run, "grill-me")).toBeUndefined();
}, 120000);

test("mode me: the answers of a find node go to the terminal of grill-me", () => {
  const env = setup();
  setRunOptions(env.run, "me");
  const opts: Opts = {};
  step(env, opts); // grill-me is added
  step(env, opts); // grill-me starts
  write(join(currentCycleDir(env.run), "grill", "round-1.md"), "Q1 [fact]: where is the price list?\n");
  for (let i = 0; i < 12 && nodeOf(env.run, "find-r1")?.status !== "done"; i++) step(env, opts);
  expect(nodeOf(env.run, "find-r1")?.status).toBe("done");
  const sent = hcCalls(env).filter((c) => c[0] === "send");
  expect(sent.some((c) => c[2].startsWith("forge: the answers for round 1 are in ") && c[2].endsWith("find-r1.md"))).toBe(true);
}, 120000);

test("mode me: the answer line names the refs index when the run has refs", async () => {
  const env = setup();
  setRunOptions(env.run, "me");
  const note = join(env.root, "price-list.md");
  write(note, "# Price list\n\nThe price list is in the shop.\n");
  await addRef(env.run, note, env.root);
  const opts: Opts = {};
  step(env, opts); // grill-me is added
  step(env, opts); // grill-me starts
  write(join(currentCycleDir(env.run), "grill", "round-1.md"), "Q1 [fact]: where is the price list?\n");
  for (let i = 0; i < 12 && nodeOf(env.run, "find-r1")?.status !== "done"; i++) step(env, opts);
  expect(nodeOf(env.run, "find-r1")?.status).toBe("done");
  const sent = hcCalls(env).filter((c) => c[0] === "send").map((c) => c[2]);
  const line = sent.find((text) => text.startsWith("forge: the answers for round 1 are in "));
  expect(line).toBeDefined();
  expect(line).toContain(`References: ${join(env.run.dir, "refs", "INDEX.md")} (read it again`);
}, 120000);

test("laws: while laws-r0 runs in the first cycle, the view has no laws, even when a half-written laws.md is on disk", () => {
  const env = setup();
  add(env.run, "phase_done"); // grill to verify
  step(env, {}); // add laws-r0
  step(env, {}); // start laws-r0
  expect(nodeOf(env.run, "laws-r0")?.status).toBe("running");
  write(join(currentCycleDir(env.run), "verify", "laws.md"), "## Invariants\n1. zz: half written\n");
  expect(verifyView(env.run, fakeDeps()).laws).toEqual([]);
});

test("an old output is kept as .try1 when a node starts again after a failure", () => {
  const env = setup();
  add(env.run, "phase_done"); // grill to verify
  step(env, {}); // add laws-r0
  step(env, {}); // start laws-r0
  const verify = join(currentCycleDir(env.run), "verify");
  write(join(verify, "laws-r0.md"), "STATUS: failed: the model would not write\n");
  step(env, {}); // judge laws-r0: failed
  expect(cycleEvents(env.run).find((e) => e.kind === "node_fail" && e.node === "laws-r0")?.data).toMatchObject({ code: 4 });
  step(env, {}); // start again
  expect(existsSync(join(verify, "laws-r0.try1.md"))).toBe(true);
  expect(nodeOf(env.run, "laws-r0")?.status).toBe("running");
}, 120000);

/** A round answer for the loop tests: continue, no event, no refusal, not a wait. */
const ROUND = (over: Partial<RoundResult> = {}): RoundResult => ({ why: "continue", key: '["K"]', events: 0, refused: null, waited: false, ...over });

test("driveLoop: a round that answers stop ends the loop, and the result counts the rounds", () => {
  const env = setup();
  const answers = [ROUND({ key: '["A"]', events: 1 }), ROUND({ key: '["B"]', events: 2 }), ROUND({ why: "stop", key: '["Stop"]' })];
  let i = 0;
  expect(driveLoop(env.run, () => answers[i++], fakeDeps())).toEqual({ rounds: 3, why: "stop" });
});

test("driveLoop: a round that answers run ended ends the loop with run ended", () => {
  const env = setup();
  expect(driveLoop(env.run, () => ROUND({ why: "run ended", key: "[]" }), fakeDeps())).toEqual({ rounds: 0, why: "run ended" });
});

test("driveLoop: the same key with no new event is no progress, with the comment and the log line", () => {
  const env = setup();
  const logs: string[] = [];
  const result = driveLoop(env.run, () => ROUND({ key: '["same"]' }), fakeDeps(logs));
  expect(result).toEqual({ rounds: 6, why: "no progress" });
  const reason = 'blocked: forge drive made no progress: ["same"]';
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.text === reason)).toBe(true);
  expect(logs).toContain(reason);
});

test("driveLoop: six rounds that only waited, with the same key, do not stop the loop", () => {
  const env = setup();
  let calls = 0;
  const result = driveLoop(env.run, () => {
    calls++;
    return calls <= 6 ? ROUND({ key: '["wait"]', waited: true }) : ROUND({ why: "stop", key: '["Stop"]' });
  }, fakeDeps());
  expect(result).toEqual({ rounds: 7, why: "stop" });
});

test("driveLoop: 60 refused rounds with no new event are no progress, and the comment has the refused message", () => {
  const env = setup();
  const result = driveLoop(env.run, () => ROUND({ key: "[]", refused: "the machine check is down" }), fakeDeps());
  expect(result).toEqual({ rounds: 60, why: "no progress" });
  const reason = "blocked: forge drive made no progress: the machine check is down";
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.text === reason)).toBe(true);
});

test("driveLoop: three refused rounds, then a good round, then stop: the loop goes on", () => {
  const env = setup();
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

test("driveRound: at the start one round adds the first grill node and answers continue with a key", () => {
  const env = setup();
  const r = driveRound(env.run, fakeDeps());
  expect(r.why).toBe("continue");
  expect(r.key.length).toBeGreaterThan(2);
  expect(r.refused).toBeNull();
  expect(nodeOf(env.run, "grill-r1")).toMatchObject({ phase: "grill" });
});

test("driveRound: in the done phase a round answers run ended", () => {
  const env = setup();
  add(env.run, "phase_done");
  add(env.run, "phase_done");
  add(env.run, "phase_done");
  expect(driveRound(env.run, fakeDeps())).toMatchObject({ why: "run ended", refused: null });
});

test("parseRound: a good last line is the result; a non-zero exit or no JSON is a refused round", () => {
  const good = ROUND({ key: '["A"]', events: 4 });
  expect(parseRound(0, `log line\n${JSON.stringify(good)}\n`, 4)).toEqual(good);
  const failed = parseRound(1, "boom", 4);
  expect(failed.refused).toBe("round process failed: 1: boom");
  expect(failed.events).toBe(4);
  expect(parseRound(0, "no json here", 2).refused).toBe("round process failed: 0: no json here");
});

// ---- an idle agent: its turn ended and it has no output file ----

/** Deps without a live check: the agents are read through the fake hc, so a test sets their state with setAgent. */
const hcAgents = (): Partial<DriveDeps> => ({
  check: () => "PASS",
  lawCheck: () => ({ ok: true, out: "" }),
  fileLines: () => 10,
  isCommit: () => true,
  sleep: () => {},
  log: () => {},
});

/** The terminal of a running node, from its spawn record. */
function terminalOf(env: Env, id: string): string {
  const info = spawnInfo(currentCycleDir(env.run), nodeSpawnId(id, nodeOf(env.run, id)?.gen ?? 0));
  if (info === null) throw new Error(`no spawn record for ${id}`);
  return info.terminal;
}

/** The messages that the driver sent to one terminal. */
const sendsTo = (env: Env, terminal: string) => hcCalls(env).filter((c) => c[0] === "send" && c[1] === terminal);

/** Two rounds: the first grill node (or grill-me) is added, then it starts. The agent makes no output. */
function startFirstGrill(env: Env, deps: Partial<DriveDeps>, id = "grill-r1") {
  driveRound(env.run, deps);
  driveRound(env.run, deps);
  expect(nodeOf(env.run, id)?.status).toBe("running");
  return terminalOf(env, id);
}

test("an idle agent with no output gets one message; it fails once its turn rises after the nudge", () => {
  const env = setup();
  const deps = hcAgents();
  const t = startFirstGrill(env, deps);
  setAgent(env, t, "done");
  driveRound(env.run, deps); // the message goes out, and the outcome stays Waiting
  expect(sendsTo(env, t)).toHaveLength(1);
  expect(sendsTo(env, t)[0][2]).toContain(`forge: your output file ${join(currentCycleDir(env.run), "grill", "grill-r1.md")} is missing or has no STATUS: line.`);
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.nudged === "grill-r1")).toBe(true);
  expect(nodeOf(env.run, "grill-r1")?.status).toBe("running");
  driveRound(env.run, deps); // still idle, same turn, under 2 minutes: no second message, still Waiting
  expect(sendsTo(env, t)).toHaveLength(1);
  expect(nodeOf(env.run, "grill-r1")?.status).toBe("running");
  setAgent(env, t, "done", 2); // the agent ends a second turn
  driveRound(env.run, deps);
  expect(cycleEvents(env.run).find((e) => e.kind === "node_fail" && e.node === "grill-r1")?.data)
    .toMatchObject({ code: 6, detail: "the agent ended its turn with no output file" });
});

test("an idle agent that ignores its nudge fails after 2 minutes", () => {
  const env = setup();
  const deps = hcAgents();
  const t = startFirstGrill(env, deps);
  setAgent(env, t, "done");
  driveRound(env.run, deps); // the nudge is recorded and sent
  expect(nodeOf(env.run, "grill-r1")?.status).toBe("running");
  const real = Date.now;
  Date.now = () => real() + 121_000;
  try {
    driveRound(env.run, deps);
  } finally {
    Date.now = real;
  }
  expect(cycleEvents(env.run).find((e) => e.kind === "node_fail" && e.node === "grill-r1")?.data)
    .toMatchObject({ code: 6, detail: "the agent ended its turn with no output file" });
});

test("a nudge whose send fails still counts as sent: the node waits until the nudge lapses", () => {
  const env = setup();
  const deps = hcAgents();
  const t = startFirstGrill(env, deps);
  setAgent(env, t, "done");
  const real = join(env.root, "hc");
  const failing = join(env.root, "send-fails-hc");
  writeFileSync(failing, `#!/bin/sh\nif [ "$1" = "send" ]; then exit 1; fi\nexec "${real}" "$@"\n`);
  chmodSync(failing, 0o755);
  const saved = process.env.FORGE_HC;
  process.env.FORGE_HC = failing;
  try {
    driveRound(env.run, deps); // the nudge is recorded, the send fails
    expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.nudged === "grill-r1")).toBe(true);
    expect(nodeOf(env.run, "grill-r1")?.status).toBe("running");
    driveRound(env.run, deps); // no second nudge, and no failure yet
    expect(nodeOf(env.run, "grill-r1")?.status).toBe("running");
    expect(cycleEvents(env.run).some((e) => e.kind === "node_fail" && e.node === "grill-r1")).toBe(false);
    const later = Date.now;
    Date.now = () => later() + 121_000;
    try {
      driveRound(env.run, deps);
    } finally {
      Date.now = later;
    }
  } finally {
    process.env.FORGE_HC = saved;
  }
  expect(cycleEvents(env.run).find((e) => e.kind === "node_fail" && e.node === "grill-r1")?.data)
    .toMatchObject({ code: 6, detail: "the agent ended its turn with no output file" });
});

test("a working agent gets no message", () => {
  const env = setup();
  const deps = hcAgents();
  const t = startFirstGrill(env, deps);
  setAgent(env, t, "working", 0);
  driveRound(env.run, deps);
  driveRound(env.run, deps);
  expect(sendsTo(env, t)).toHaveLength(0);
  expect(nodeOf(env.run, "grill-r1")?.status).toBe("running");
});

test("mode me: the grill-me agent gets no message and is never failed for being idle", () => {
  const env = setup();
  setRunOptions(env.run, "me");
  const deps = hcAgents();
  const t = startFirstGrill(env, deps, "grill-me");
  setAgent(env, t, "done");
  for (let i = 0; i < 3; i++) driveRound(env.run, deps);
  expect(sendsTo(env, t)).toHaveLength(0);
  expect(nodeOf(env.run, "grill-me")?.status).toBe("running");
  expect(cycleEvents(env.run).some((e) => e.kind === "node_fail")).toBe(false);
});

test("a node that starts again after its idle failure can get one more message", () => {
  const env = setup();
  const deps = hcAgents();
  const t = startFirstGrill(env, deps);
  setAgent(env, t, "done");
  driveRound(env.run, deps); // message 1
  setAgent(env, t, "done", 2); // the agent ends a second turn, after the nudge
  driveRound(env.run, deps); // failure
  expect(nodeOf(env.run, "grill-r1")?.status).toBe("failed");
  driveRound(env.run, deps); // the failed node starts again: its start ends the old terminal, which the fake hc keeps dead
  expect(nodeOf(env.run, "grill-r1")?.status).toBe("running");
  // The new terminal has the same name in the fake hc, so it is live again: clear the dead list.
  writeFileSync(`${env.log}.dead`, "");
  setAgent(env, t, "done");
  driveRound(env.run, deps); // message 2, in the new try
  expect(sendsTo(env, t)).toHaveLength(2);
});

/** Rounds until the condition holds, or the limit. */
function stepsUntil(env: Env, opts: Opts, done: () => boolean, limit = 100): void {
  for (let i = 0; i < limit && !done(); i++) step(env, opts);
}

/** Runs the setup with a retry cap for its first cycle only (the cycle reads FORGE_RETRY_CAP when it opens). */
function withRetryCap(n: number, fn: () => Env): Env {
  process.env.FORGE_RETRY_CAP = String(n);
  try {
    return fn();
  } finally {
    delete process.env.FORGE_RETRY_CAP;
  }
}

test("D6: the second UNVERIFIED of a proof ends it done with a gap; the first one is a failure", () => {
  const env = setup();
  stepsUntil(env, { unverified: ["a"] }, () => nodeOf(env.run, "prove-a")?.status === "done");
  const ev = cycleEvents(env.run);
  const fails = ev.filter((e) => e.kind === "node_fail" && e.node === "prove-a");
  expect(fails.map((e) => e.data?.code)).toEqual([7]);
  expect(ev.some((e) => e.kind === "node_gap" && e.node === "prove-a")).toBe(true);
  expect(nodeOf(env.run, "prove-a")).toMatchObject({ status: "done", gap: "Bend found no proof" });
}, 120000);

test("D6: a proof at the retry limit with a failure that is not a counterexample ends done with a gap", () => {
  const env = withRetryCap(1, () => setup());
  stepsUntil(env, { badProof: ["a"] }, () => nodeOf(env.run, "prove-a")?.status === "done");
  const ev = cycleEvents(env.run);
  expect(ev.filter((e) => e.kind === "node_fail" && e.node === "prove-a").map((e) => e.data?.code)).toEqual([8]);
  expect(ev.some((e) => e.kind === "node_gap" && e.node === "prove-a")).toBe(true);
}, 120000);

test("D6: a counterexample at the retry limit is not a gap: the proof stays blocked", () => {
  const env = withRetryCap(1, () => setup());
  stepsUntil(env, { cex: ["a"] }, () => nodeOf(env.run, "prove-a")?.blocked === true);
  expect(nodeOf(env.run, "prove-a")?.blocked).toBe(true);
  expect(cycleEvents(env.run).some((e) => e.kind === "node_gap")).toBe(false);
}, 120000);

test("D6: a triage BLOCK on a proof ends it done with a gap, and writes no needs-you comment", () => {
  const env = setup();
  const over = { "triage-1": "BLOCK: needs the user: pick the rule\n" + OK };
  stepsUntil(env, { badProof: ["a"], over }, () => nodeOf(env.run, "prove-a")?.status === "done", 150);
  const ev = cycleEvents(env.run);
  expect(ev.some((e) => e.kind === "node_block" && e.node === "prove-a")).toBe(true);
  expect(ev.some((e) => e.kind === "node_gap" && e.node === "prove-a")).toBe(true);
  expect(ev.some((e) => e.kind === "comment" && String(e.data?.text ?? "").includes("needs you"))).toBe(false);
}, 120000);

test("D6: a triage BLOCK on a node that is not a proof writes the needs-you comment, and the node stays blocked", () => {
  const env = setup();
  const over = {
    "impl-01-a": "SUMMARY: the tool is missing\nSTATUS: failed: the tool is missing\n",
    "triage-1": "BLOCK: needs the user: install the tool by hand\n" + OK,
  };
  stepsUntil(env, { over }, () => nodeOf(env.run, "impl-01-a")?.blocked === true, 150);
  expect(nodeOf(env.run, "impl-01-a")?.blocked).toBe(true);
  expect(cycleEvents(env.run).some((e) => e.kind === "comment" && e.data?.text === "blocked: impl-01-a needs you: needs the user: install the tool by hand")).toBe(true);
  expect(cycleEvents(env.run).some((e) => e.kind === "node_gap")).toBe(false);
}, 120000);

test("D8: the 4th failure of an implement node in a cycle with no count limit writes the notice and does not block the node", () => {
  const env = setup();
  const over: Record<string, string> = { "impl-01-a": "SUMMARY: the tool is missing\nSTATUS: failed: the tool is missing\n" };
  for (let k = 1; k <= 6; k++) over[`triage-${k}`] = "RETRY: try the change again\n\n## Task\n\nDo the change again, with the same files.\n" + OK;
  stepsUntil(env, { over }, () => (nodeOf(env.run, "impl-01-a")?.fails ?? 0) >= 4, 150);
  const ev = cycleEvents(env.run);
  expect(ev.some((e) => e.kind === "comment" && e.data?.text === "notice: node impl-01-a failed 4 times" && e.data?.notice === true)).toBe(true);
  expect(nodeOf(env.run, "impl-01-a")?.blocked).toBe(false);
}, 120000);
