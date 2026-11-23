import { expect, test } from "bun:test";
import { mkdirSync, utimesSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir, readLines, type Run } from "../src/append";
import { Refused } from "../src/events";
import { setRunOptions } from "../src/init";
import { nodeSpawnId } from "../src/spawn";
import { execView, grillView, verifyView, type Deps } from "../src/snapshot";
import { add, setup, toExec } from "./helpers";

const LAWS = "# Laws\n\n## Invariants\n1. paid-once: an order is paid once\n   promise: P1\n2. refund-once: a refund is given once\n   promise: P2\n## Promises\nP1: paid-once\nP2: refund-once\n## Decisions\nD1: modelled\nD2: modelled\n";
const PASS_RESULT = "VERDICT: PASS\nMUTATION: caught\n";
const COUNTER = "VERDICT: COUNTEREXAMPLE\nMUTATION: caught\n\n## Use case\nA sends the order twice.\n";
const SPEC = "# Spec\n\n## 1. Goal\nBuild it.\n\n## 2. Decisions\nD1: Orders are paid once.\nREF: src/pay.ts:10\nD2: Refunds are capped.\nAGENT-DECISION: the request is silent\n\n## 3. Promises\nP1: an order is paid once\nP2: a refund is given once\n\n## 4. Out of scope\nnone\n";

/** The checks of a test. Every check passes, and every hash matches the one that laws-r0 stores. */
function fakeDeps(over: Partial<Deps> = {}): Partial<Deps> {
  return { live: () => false, check: () => "PASS", lawCheck: () => ({ ok: true, out: "" }), fileLines: () => 100, isCommit: () => true, sha: (p: string) => (p.endsWith(join("mutant", "MODEL.bend")) ? "m" : "h"), ...over };
}

/** A run in grill with the grill folder made. */
function inGrill() {
  const env = setup();
  const grill = join(currentCycleDir(env.run), "grill");
  mkdirSync(grill, { recursive: true });
  return { run: env.run, grill };
}

/** A run in verify with laws.md written and the verify folder made. */
function inVerify() {
  const env = setup();
  add(env.run, "phase_done");
  const cycle = currentCycleDir(env.run);
  const verify = join(cycle, "verify");
  mkdirSync(verify, { recursive: true });
  writeFileSync(join(verify, "laws.md"), LAWS);
  return { run: env.run, cycle, verify };
}

/** A run in exec with laws.md written and the exec folder made. */
function inExec() {
  const env = setup();
  toExec(env.run);
  const cycle = currentCycleDir(env.run);
  mkdirSync(join(cycle, "verify"), { recursive: true });
  writeFileSync(join(cycle, "verify", "laws.md"), LAWS);
  mkdirSync(join(cycle, "exec"), { recursive: true });
  return { run: env.run, cycle, exec: join(cycle, "exec") };
}

const addNode = (run: Run, id: string, role: string, data: Record<string, unknown> = {}) => add(run, "node_add", id, { role, ...data });
const start = (run: Run, id: string) => add(run, "node_start", id);
/** Finish a node with a judged outcome. The default is Pass. */
const finish = (run: Run, id: string, outcome: Record<string, unknown> = { kind: "Pass" }, data: Record<string, unknown> = {}) =>
  add(run, "node_done", id, { outcome, ...data });

/** A law-generate node, started and finished, with its marks and the hashes of the fake checks. */
function lawGen(run: Run, id: string, marks: Record<string, string>) {
  addNode(run, id, "law-generate");
  start(run, id);
  finish(run, id, { kind: "Pass" }, { marks, hashes: { model: "h", laws: { "paid-once": "h", "refund-once": "h" } } });
}

/** The time, in ms, of the last event of a kind for a node. */
function eventMs(run: Run, kind: string, id: string): number {
  const ev = readLines(join(currentCycleDir(run), "events.jsonl")).map((l) => JSON.parse(l));
  const hits = ev.filter((e) => e.kind === kind && e.node === id);
  return Date.parse(hits[hits.length - 1].ts);
}

/** The time at which the file is set, in seconds, for utimes. */
const secs = (ms: number) => ms / 1000;

/** A spawn record with a terminal, so the live check is asked for this node. */
function liveSpawn(run: Run, id: string) {
  const cycle = currentCycleDir(run);
  const dir = join(cycle, ".spawn");
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, `${nodeSpawnId(id, 0)}.json`), JSON.stringify({ role: "law-proof", name: id, terminal: "t-live" }));
}

// grill

test("grill: a round with a fact question is answered when its find node is Finished", () => {
  const { run, grill } = inGrill();
  writeFileSync(join(grill, "round-1.md"), "Q1 [fact]: Where is the order written?\n");
  let g = grillView(run, fakeDeps());
  expect(g.snap).toMatchObject({ asked: 1, answered: 0, mode: "Auto", maxRounds: 3, spec: false });
  expect(g.rounds).toEqual([1]);

  addNode(run, "find-r1", "find-proof");
  start(run, "find-r1");
  finish(run, "find-r1");
  g = grillView(run, fakeDeps());
  expect(g.snap.answered).toBe(1);
});

test("grill: a round with only choice questions is answered without a find node; mode Me follows the run option", () => {
  const { run, grill } = inGrill();
  writeFileSync(join(grill, "round-1.md"), "Q1 [choice]: Which tax rule?\nDECISION: VAT\nREASON: the request says so\n");
  expect(grillView(run, fakeDeps()).snap).toMatchObject({ asked: 1, answered: 1, mode: "Auto" });
  setRunOptions(run, "me");
  expect(grillView(run, fakeDeps()).snap.mode).toBe("Me");
});

test("grill: spec is true for a valid recap, false without the 3rd section or without a REF or AGENT-DECISION line", () => {
  const { run, grill } = inGrill();
  expect(grillView(run, fakeDeps()).snap.spec).toBe(false);
  writeFileSync(join(grill, "SPEC.md"), SPEC);
  expect(grillView(run, fakeDeps()).snap.spec).toBe(true);
  writeFileSync(join(grill, "SPEC.md"), SPEC.replace("REF: src/pay.ts:10\n", ""));
  expect(grillView(run, fakeDeps()).snap.spec).toBe(false);
  writeFileSync(join(grill, "SPEC.md"), SPEC.replace("AGENT-DECISION: the request is silent\n", ""));
  expect(grillView(run, fakeDeps()).snap.spec).toBe(false);
  writeFileSync(join(grill, "SPEC.md"), SPEC.replace("## 4. Out of scope\nnone\n", ""));
  expect(grillView(run, fakeDeps()).snap.spec).toBe(false);
});

test("grill: the nodes map to core roles, a setup triage is left out, and a running round writer is More", () => {
  const { run, grill } = inGrill();
  addNode(run, "grill-r1", "grill");
  start(run, "grill-r1");
  writeFileSync(join(grill, "round-1.md"), "Q1 [fact]: Which file?\n");
  writeFileSync(join(grill, "grill-r1.md"), "NEXT: questions\nSTATUS: done\n");
  addNode(run, "triage-setup-1", "triage", { target: "setup" });
  const g = grillView(run, fakeDeps());
  expect(g.nodes).toHaveLength(1);
  expect(g.nodes[0]).toMatchObject({ id: "grill-r1", n: 1, role: "grill", gen: 0 });
  expect(g.snap.nodes).toEqual([expect.objectContaining({ id: 1, role: "Grill", status: "Running", outcome: { kind: "More" }, used: false })]);
});

test("grill: a running node whose output is older than its start is not read; it waits while live and is gone when not", () => {
  const { run, grill } = inGrill();
  addNode(run, "grill-r1", "grill");
  start(run, "grill-r1");
  writeFileSync(join(grill, "round-1.md"), "Q1 [fact]: Which file?\n");
  const out = join(grill, "grill-r1.md");
  writeFileSync(out, "NEXT: questions\nSTATUS: done\n");
  utimesSync(out, secs(eventMs(run, "node_start", "grill-r1") - 60_000), secs(eventMs(run, "node_start", "grill-r1") - 60_000));
  liveSpawn(run, "grill-r1");

  expect(grillView(run, fakeDeps({ live: () => true })).snap.nodes[0].outcome).toEqual({ kind: "Waiting" });
  expect(grillView(run, fakeDeps({ live: () => false })).snap.nodes[0].outcome).toMatchObject({ kind: "Broken", sig: 5 });
});

test("grill: verifyView refuses while the cycle is in grill", () => {
  const { run } = inGrill();
  expect(() => verifyView(run, fakeDeps())).toThrow("forge drive runs the verify phase, the cycle is in grill");
});

// verify

test("verify: laws come from laws.md; with no proof every law is NoProof and lawsOk is false", () => {
  const { run } = inVerify();
  const v = verifyView(run, fakeDeps());
  expect(v.laws).toEqual([
    { slug: "paid-once", sentence: "an order is paid once" },
    { slug: "refund-once", sentence: "a refund is given once" },
  ]);
  expect(v.snap.laws).toEqual([{ idx: 0, proof: { kind: "NoProof" } }, { idx: 1, proof: { kind: "NoProof" } }]);
  expect(v.snap.lawsOk).toBe(false);
  expect(v.snap.genRounds).toBe(0);
});

test("verify: a running proof with a PASS result is Running with outcome Pass, and its law is Valid", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  writeFileSync(join(verify, "prove-paid-once.md"), "STATUS: done\n");
  const dir = join(verify, "laws", "paid-once");
  mkdirSync(dir, { recursive: true });
  writeLaws(dir, "paid-once");
  writeFileSync(join(dir, "result.md"), PASS_RESULT);

  const calls: string[] = [];
  const v = verifyView(run, fakeDeps({ check: (d: string) => { calls.push(d); return "PASS"; } }));
  expect(v.snap.nodes[1]).toMatchObject({ id: 2, role: "Proof", law: 0, status: "Running", outcome: { kind: "Pass" } });
  expect(v.snap.laws[0].proof).toEqual({ kind: "Valid", node: 2 });
  expect(calls).toEqual([dir, join(dir, "mutant")]);
  expect(v.snap.lawsOk).toBe(true);
});

test("verify: a failed proof with a counterexample is Cex and is held: not Stale until a later law-generate changes its law", () => {
  const { run } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  add(run, "node_fail", "prove-paid-once", { sig: "counterexample paid-once", code: 1 });

  const calls: string[] = [];
  const v = verifyView(run, fakeDeps({ check: (d: string) => { calls.push(d); return "PASS"; } }));
  expect(v.snap.nodes[1]).toMatchObject({ status: "Failed", outcome: { kind: "Cex" }, same: 1 });
  expect(v.snap.laws[0].proof).toEqual({ kind: "Valid", node: 2 });
  expect(calls).toEqual([]);
});

test("verify: a fix round that marks a law with a counterexample same or new is Broken 3; changed for each such law is Pass", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  add(run, "node_fail", "prove-paid-once", { sig: "counterexample paid-once", code: 1 });
  addNode(run, "laws-r1", "law-generate");
  start(run, "laws-r1");
  write(join(verify, "model", "MODEL.bend"), "model\n");
  for (const s of ["paid-once", "refund-once"]) write(join(verify, "laws", s, "LAWS.bend"), `import ../../model/MODEL.bend as M\n\nlaw ${s.replace(/-/g, "_")}:\n  {M.inv_${s.replace(/-/g, "_")}(M.init()) == True{} : Bool}\n`);
  write(join(currentCycleDir(run), "grill", "SPEC.md"), SPEC);
  // A fix round needs its ## Changed decisions section; the marks below decide the verdict of the round.
  write(join(verify, "laws.md"), LAWS + "## Changed decisions\nD1: paid-once rule | was: old | why: a second refund\nD2: refund-once rule | was: old | why: a second refund\n");

  write(join(verify, "laws.r1.md"), LAWS);
  write(join(verify, "laws-r1.md"), "## Invariants\n- paid-once: same: kept\n- refund-once: changed: now capped\n## Fixes\nnone\nSTATUS: done\n");
  expect(verifyView(run, fakeDeps()).snap.nodes[2]).toMatchObject({ role: "LawGen", outcome: { kind: "Broken", sig: 3 } });

  write(join(verify, "laws-r1.md"), "## Invariants\n- paid-once: changed: no second refund\n- refund-once: changed: now capped\n## Fixes\nnone\nSTATUS: done\n");
  expect(verifyView(run, fakeDeps()).snap.nodes[2]).toMatchObject({ role: "LawGen", outcome: { kind: "Pass" } });
});

/** The LAWS.bend of a slug: it uses its invariant as M.<name>, which a PASS proof needs. */
function lawBend(slug: string): string {
  const name = slug.replace(/-/g, "_");
  return `import ../../model/MODEL.bend as M\n\nlaw ${name}:\n  {M.inv_${name}(M.init()) == True{} : Bool}\n`;
}

/** Writes the law and the mutant law of a proof folder, both using the invariant of the slug. */
function writeLaws(dir: string, slug: string): void {
  write(join(dir, "LAWS.bend"), lawBend(slug));
  write(join(dir, "mutant", "LAWS.bend"), lawBend(slug));
}

/** A law-proof node started, with its law folder. Returns the folder. */
function startedProof(run: Run, verify: string): string {
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  const dir = join(verify, "laws", "paid-once");
  writeLaws(dir, "paid-once");
  write(join(dir, "result.md"), PASS_RESULT);
  return dir;
}

test("verify: an idle law-proof agent with a fresh PASS result and no output file is judged Pass, and gets no message", () => {
  const { run, verify } = inVerify();
  startedProof(run, verify);
  liveSpawn(run, "prove-paid-once");
  const v = verifyView(run, fakeDeps({ agent: () => "idle" }));
  expect(v.snap.nodes[1]).toMatchObject({ role: "Proof", status: "Running", outcome: { kind: "Pass" } });
  expect(v.nudges).toEqual([]);
});

test("verify: a law-proof with a fresh PASS result and a gone agent is judged Pass", () => {
  const { run, verify } = inVerify();
  startedProof(run, verify);
  expect(verifyView(run, fakeDeps()).snap.nodes[1]).toMatchObject({ outcome: { kind: "Pass" } });
});

test("verify: a working law-proof agent with a fresh PASS result is Waiting, and gets no message", () => {
  const { run, verify } = inVerify();
  startedProof(run, verify);
  liveSpawn(run, "prove-paid-once");
  const v = verifyView(run, fakeDeps({ agent: () => "working" }));
  expect(v.snap.nodes[1]).toMatchObject({ status: "Running", outcome: { kind: "Waiting" } });
  expect(v.nudges).toEqual([]);
});

test("verify: a result.md from an earlier try does not count: an idle agent is Waiting and gets its message", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  const dir = join(verify, "laws", "paid-once");
  write(join(dir, "result.md"), PASS_RESULT);
  const past = Date.now() / 1000 - 3600;
  utimesSync(join(dir, "result.md"), past, past);
  start(run, "prove-paid-once");
  liveSpawn(run, "prove-paid-once");
  const v = verifyView(run, fakeDeps({ agent: () => "idle" }));
  expect(v.snap.nodes[1]).toMatchObject({ status: "Running", outcome: { kind: "Waiting" } });
  expect(v.nudges.map((n) => n.id)).toEqual(["prove-paid-once"]);
});

test("verify: a failed STATUS in the law-proof output file still fails the node, with a fresh PASS result", () => {
  const { run, verify } = inVerify();
  startedProof(run, verify);
  write(join(verify, "prove-paid-once.md"), "STATUS: failed: the tool broke\n");
  liveSpawn(run, "prove-paid-once");
  const v = verifyView(run, fakeDeps({ agent: () => "idle" }));
  expect(v.snap.nodes[1]).toMatchObject({ outcome: { kind: "Broken", sig: 4 } });
});

test("verify: an idle law-proof agent with no result gets the message that names its result.md", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  liveSpawn(run, "prove-paid-once");
  const v = verifyView(run, fakeDeps({ agent: () => "idle" }));
  const path = join(verify, "laws", "paid-once", "result.md");
  expect(v.nudges).toHaveLength(1);
  expect(v.nudges[0].path).toBe(path);
  expect(v.nudges[0].text).toBe(`forge: your result file ${path} is missing or has no VERDICT: line. Write it now, with VERDICT:, MUTATION:, the sections, a SUMMARY: line, and STATUS: done as the last line.`);
});

test("verify: a Refused thrown by a check is that node's Broken 8 with the message, and the other proofs still show", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  addNode(run, "prove-refund-once", "law-proof", { slug: "refund-once" });
  start(run, "prove-paid-once");
  start(run, "prove-refund-once");
  for (const slug of ["paid-once", "refund-once"]) {
    const dir = join(verify, "laws", slug);
    writeLaws(dir, slug);
    write(join(dir, "result.md"), PASS_RESULT);
    write(join(dir, "PROOF.bend"), "def L.x(): {==}\n");
    write(join(dir, "mutant", "PROOF.bend"), "def L.x(): {==}\n");
  }
  const check = (dir: string) => {
    if (dir.includes("paid-once")) throw new Refused("bend: boom");
    return "PASS" as const;
  };
  const v = verifyView(run, fakeDeps({ check }));
  expect(v.snap.nodes[1]).toMatchObject({ outcome: { kind: "Broken", sig: 8, detail: "bend: boom" } });
  expect(v.snap.nodes[2]).toMatchObject({ outcome: { kind: "Pass" } });
});

/** Writes a file, and its folder when it is missing. */
function write(file: string, text: string) {
  mkdirSync(join(file, ".."), { recursive: true });
  writeFileSync(file, text);
}

test("verify: a proof is Stale when a later law-generate marks its law changed or leaves it out; a new proof is Valid", () => {
  const { run } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  finish(run, "prove-paid-once");
  expect(verifyView(run, fakeDeps()).snap.laws[0].proof).toEqual({ kind: "Valid", node: 2 });

  lawGen(run, "laws-r1", { "paid-once": "changed", "refund-once": "same" });
  expect(verifyView(run, fakeDeps()).snap.laws[0].proof).toEqual({ kind: "Stale", node: 2 });
  expect(verifyView(run, fakeDeps()).snap.genRounds).toBe(1);

  addNode(run, "prove-paid-once-c1", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once-c1");
  finish(run, "prove-paid-once-c1");
  expect(verifyView(run, fakeDeps()).snap.laws[0].proof).toEqual({ kind: "Valid", node: 4 });
});

test("verify: a kept proof is Valid 0 when laws-r0 marks it same and its result says PASS; a later change makes it NoProof", () => {
  const { run, cycle } = inVerify();
  const dir = join(cycle, "verify", "laws", "paid-once");
  mkdirSync(dir, { recursive: true });
  writeFileSync(join(dir, "result.md"), PASS_RESULT);
  lawGen(run, "laws-r0", { "paid-once": "same", "refund-once": "new" });

  let v = verifyView(run, fakeDeps());
  expect(v.snap.laws).toEqual([{ idx: 0, proof: { kind: "Valid", node: 0 } }, { idx: 1, proof: { kind: "NoProof" } }]);

  lawGen(run, "laws-r1", { "paid-once": "changed", "refund-once": "new" });
  v = verifyView(run, fakeDeps());
  expect(v.snap.laws[0].proof).toEqual({ kind: "NoProof" });
});

test("verify: lawsOk needs a finished law-generate node whose laws Bend accepts; genRounds counts laws-r<n> from 1", () => {
  const { run } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  expect(verifyView(run, fakeDeps({ lawCheck: () => ({ ok: false, out: "" }) })).snap.lawsOk).toBe(false);
  expect(verifyView(run, fakeDeps({ lawCheck: () => ({ ok: true, out: "" }) })).snap.lawsOk).toBe(true);

  addNode(run, "laws-r1", "law-generate");
  start(run, "laws-r1");
  expect(verifyView(run, fakeDeps()).snap.lawsOk).toBe(false);
  expect(verifyView(run, fakeDeps()).snap.genRounds).toBe(1);
});

test("verify: a triage names its target by core id; used turns true after the target starts again", () => {
  const { run, verify } = inVerify();
  addNode(run, "prove-a", "law-proof", { slug: "paid-once" });
  addNode(run, "triage-1", "triage", { target: "prove-a" });
  start(run, "triage-1");
  writeFileSync(join(verify, "triage-1.md"), "RETRY: the model timed out\n## Task\nRun it again.\nSTATUS: done\n");
  add(run, "node_done", "triage-1");

  let v = verifyView(run, fakeDeps());
  expect(v.snap.nodes[1]).toMatchObject({ role: "Triage", target: 1, used: false, outcome: { kind: "Retry" } });

  start(run, "prove-a");
  v = verifyView(run, fakeDeps());
  expect(v.snap.nodes[1].used).toBe(true);
});

test("verify: a node skipped after 4 failures is Finished with outcome Pass", () => {
  const { run } = inVerify();
  addNode(run, "prove-a", "law-proof", { slug: "paid-once" });
  for (const sig of ["e1", "e2", "e3", "e4"]) {
    start(run, "prove-a");
    add(run, "node_fail", "prove-a", { sig });
  }
  add(run, "node_skip", "prove-a");
  expect(verifyView(run, fakeDeps()).snap.nodes[0]).toMatchObject({ status: "Finished", outcome: { kind: "Pass" } });
});

test("verify: a restarted proof reads no output or result older than its last start; Waiting while live, then the new files count", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  add(run, "node_fail", "prove-paid-once", { sig: "counterexample paid-once", code: 1 });
  start(run, "prove-paid-once");
  const dir = join(verify, "laws", "paid-once");
  mkdirSync(dir, { recursive: true });
  const out = join(verify, "prove-paid-once.md");
  const result = join(dir, "result.md");
  writeFileSync(out, "STATUS: done\n");
  writeFileSync(result, COUNTER);
  const old = secs(eventMs(run, "node_start", "prove-paid-once") - 60_000);
  utimesSync(out, old, old);
  utimesSync(result, old, old);
  liveSpawn(run, "prove-paid-once");

  const calls: string[] = [];
  const deps = fakeDeps({ live: () => true, check: (d: string) => { calls.push(d); return "PASS"; } });
  expect(verifyView(run, deps).snap.nodes[1]).toMatchObject({ status: "Running", outcome: { kind: "Waiting" } });
  expect(calls).toEqual([]);

  const fresh = secs(eventMs(run, "node_start", "prove-paid-once") + 1000);
  writeFileSync(out, "STATUS: done\n");
  writeFileSync(result, COUNTER);
  utimesSync(out, fresh, fresh);
  utimesSync(result, fresh, fresh);
  expect(verifyView(run, deps).snap.nodes[1]).toMatchObject({ status: "Running", outcome: { kind: "Cex" } });
});

test("verify: a judged proof keeps its Pass; its result overwritten with a counterexample is not read and no check runs", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  writeFileSync(join(verify, "prove-paid-once.md"), "SUMMARY: ok\nSTATUS: done\n");
  const dir = join(verify, "laws", "paid-once");
  mkdirSync(dir, { recursive: true });
  writeLaws(dir, "paid-once");
  writeFileSync(join(dir, "result.md"), PASS_RESULT);
  finish(run, "prove-paid-once", { kind: "Pass" }, { summary: "ok" });
  writeFileSync(join(dir, "result.md"), COUNTER);

  const calls: string[] = [];
  const v = verifyView(run, fakeDeps({ check: (d: string) => { calls.push(d); return "PASS"; } }));
  expect(v.snap.nodes[1]).toMatchObject({ status: "Finished", outcome: { kind: "Pass" } });
  expect(calls).toEqual([]);
});

test("verify: a setup triage is left out of the nodes", () => {
  const { run } = inVerify();
  addNode(run, "triage-setup-1", "triage", { target: "setup" });
  add(run, "node_start", "triage-setup-1");
  const v = verifyView(run, fakeDeps());
  expect(v.nodes).toEqual([]);
  expect(v.snap.nodes).toEqual([]);
});

test("exec: execView refuses while the cycle is in verify", () => {
  const { run } = inVerify();
  expect(() => execView(run, fakeDeps())).toThrow("forge drive runs the exec phase, the cycle is in verify");
});

// exec

test("exec: the plan lines, the waves of the nodes, and planned from the comment", () => {
  const { run, exec } = inExec();
  expect(execView(run, fakeDeps()).plan).toBeNull();
  writeFileSync(join(exec, "plan.md"), "- 01-a | wave 1 | files: src/a.ts | laws: paid-once\n- 02-b | wave 1 | files: src/b.ts | laws: refund-once\n");
  addNode(run, "brief", "brief");
  addNode(run, "impl-01-a", "implement", { wave: 1, files: ["src/a.ts"] });
  addNode(run, "impl-02-b", "implement", { wave: 1, files: ["src/b.ts"] });
  add(run, "comment", undefined, { text: "plan read", planned: true });

  const v = execView(run, fakeDeps());
  expect(v.plan).toEqual([
    { id: "01-a", wave: 1, files: ["src/a.ts"], laws: ["paid-once"] },
    { id: "02-b", wave: 1, files: ["src/b.ts"], laws: ["refund-once"] },
  ]);
  expect(v.nodes.map((n) => [n.id, n.role, n.wave])).toEqual([["brief", "brief", undefined], ["impl-01-a", "implement", 1], ["impl-02-b", "implement", 1]]);
  expect(v.snap.planned).toBe(true);
  expect(v.snap.nodes[1]).toMatchObject({ role: "Impl", status: "Pending", outcome: { kind: "Waiting" } });
  expect(v.laws.map((l) => l.slug)).toEqual(["paid-once", "refund-once"]);
});

test("exec: tests is true only when a tests file is not older than the newest finished implement node", () => {
  const { run, exec } = inExec();
  expect(execView(run, fakeDeps()).snap.tests).toBe(false);
  addNode(run, "impl-01-a", "implement", { wave: 1, files: ["src/a.ts"] });
  start(run, "impl-01-a");
  finish(run, "impl-01-a");
  const done = eventMs(run, "node_done", "impl-01-a");
  const file = join(exec, "tests-r1.json");
  writeFileSync(file, "[]");

  utimesSync(file, secs(done - 60_000), secs(done - 60_000));
  expect(execView(run, fakeDeps()).snap.tests).toBe(false);
  utimesSync(file, secs(done + 60_000), secs(done + 60_000));
  expect(execView(run, fakeDeps()).snap.tests).toBe(true);
});

test("exec: faults counts finished check nodes with Fault; fixRounds counts fix-r<k> from 1; maxFix is 2", () => {
  const { run } = inExec();
  addNode(run, "impl-01-a", "implement", { wave: 1, files: ["src/a.ts"] });
  start(run, "impl-01-a");
  finish(run, "impl-01-a");
  addNode(run, "check-r1", "check");
  start(run, "check-r1");
  finish(run, "check-r1", { kind: "Fault" });
  addNode(run, "fix-r0", "implement");
  addNode(run, "fix-r1", "implement", { wave: 2, files: ["src/a.ts"] });

  const v = execView(run, fakeDeps());
  expect(v.snap.faults).toBe(1);
  expect(v.snap.fixRounds).toBe(1);
  expect(v.snap.maxFix).toBe(2);
  expect(v.snap.nodes[1]).toMatchObject({ role: "Check", outcome: { kind: "Fault" } });
  expect(v.snap.passed).toBe(false);
});

test("exec: passed needs a newest check that passes, with no implement node finished after it", () => {
  const { run } = inExec();
  addNode(run, "impl-01-a", "implement", { wave: 1, files: ["src/a.ts"] });
  start(run, "impl-01-a");
  finish(run, "impl-01-a");
  addNode(run, "check-r1", "check");
  start(run, "check-r1");
  finish(run, "check-r1", { kind: "Pass" });
  expect(execView(run, fakeDeps()).snap.passed).toBe(true);

  addNode(run, "fix-r1", "implement", { wave: 2, files: ["src/a.ts"] });
  start(run, "fix-r1");
  finish(run, "fix-r1");
  expect(execView(run, fakeDeps()).snap.passed).toBe(false);
});

test("exec: report needs a finished commit, a report comment after it, and report.md", () => {
  const { run, cycle } = inExec();
  addNode(run, "commit", "commit");
  start(run, "commit");
  finish(run, "commit", { kind: "Pass" });
  expect(execView(run, fakeDeps()).snap.report).toBe(false);

  add(run, "comment", undefined, { text: "report written", report: true });
  expect(execView(run, fakeDeps()).snap.report).toBe(false);
  writeFileSync(join(cycle, "report.md"), "# Report\n");
  expect(execView(run, fakeDeps()).snap.report).toBe(true);
});

// ---- the last grill round, a proof of a gone law, and the hashes of a kept proof ----

test("grill: a round past the round limit is the last round, and a question round there is Broken 6 with its detail", () => {
  const { run, grill } = inGrill();
  addNode(run, "grill-r4", "grill");
  start(run, "grill-r4");
  write(join(grill, "round-4.md"), "Q1 [fact]: is it?\n");
  write(join(grill, "grill-r4.md"), "NEXT: questions\nSTATUS: done\n");
  expect(grillView(run, fakeDeps()).snap.nodes[0].outcome).toEqual({ kind: "Broken", sig: 6, detail: "the last round must write the recap" });
});

test("verify: a failed proof of a law that laws.md no longer has is left out of the snapshot", () => {
  const { run } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-gone", "law-proof", { slug: "gone" });
  start(run, "prove-gone");
  add(run, "node_fail", "prove-gone", { sig: "counterexample gone", code: 1 });
  expect(verifyView(run, fakeDeps()).snap.nodes.filter((n) => n.role === "Proof")).toEqual([]);
});

test("verify: a running proof of a law that laws.md no longer has refuses the round", () => {
  const { run } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-gone", "law-proof", { slug: "gone" });
  start(run, "prove-gone");
  expect(() => verifyView(run, fakeDeps())).toThrow("is for gone, which is not in laws.md");
});

test("verify: a kept proof counts only when the files match the hashes the earlier cycle stored", () => {
  const { run, verify } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "same", "refund-once": "same" });
  write(join(verify, "laws", "paid-once", "result.md"), PASS_RESULT);
  add(run, "comment", undefined, { text: "kept", keptHashes: { model: "old", laws: { "paid-once": "h", "refund-once": "h" } } });
  expect(verifyView(run, fakeDeps()).snap.laws[0].proof).toEqual({ kind: "NoProof" });
  add(run, "comment", undefined, { text: "kept", keptHashes: { model: "h", laws: { "paid-once": "h", "refund-once": "h" } } });
  expect(verifyView(run, fakeDeps()).snap.laws[0].proof).toEqual({ kind: "Valid", node: 0 });
});

test("verify: a proof gap counts as proven, and goes Stale when a later law-generate changes the model (D6)", () => {
  const { run } = inVerify();
  lawGen(run, "laws-r0", { "paid-once": "new", "refund-once": "new" });
  addNode(run, "prove-paid-once", "law-proof", { slug: "paid-once" });
  start(run, "prove-paid-once");
  add(run, "node_gap", "prove-paid-once", { reason: "no mutant is caught", outcome: { kind: "Pass" }, proved: { model: "h", law: "h" } });
  const v = verifyView(run, fakeDeps());
  expect(v.snap.laws[0].proof).toEqual({ kind: "Valid", node: 2 });
  expect(v.snap.nodes[1]).toMatchObject({ status: "Finished", outcome: { kind: "Pass" } });

  addNode(run, "laws-r1", "law-generate");
  start(run, "laws-r1");
  finish(run, "laws-r1", { kind: "Pass" }, { marks: { "paid-once": "same", "refund-once": "same" }, hashes: { model: "h2", laws: { "paid-once": "h", "refund-once": "h" } } });
  expect(verifyView(run, fakeDeps()).snap.laws[0].proof).toEqual({ kind: "Stale", node: 2 });
});
