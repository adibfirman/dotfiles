import { describe, expect, test } from "bun:test";
import { readFileSync, writeFileSync, readdirSync } from "node:fs";
import { join } from "node:path";
import { appendEvent, currentCycleDir, loadState, Refused } from "../src/append";
import { apply, emptyState, Event, GENESIS, HUMAN_KINDS } from "../src/events";
import { main } from "../src/main";
import { add, setup, toExec } from "./helpers";

const openAt = (start: string) => apply(emptyState(), { ts: "", cycle: 1, phase: start as never, kind: "cycle_open", data: { start }, prev: GENESIS } as Event);

const refused = (fn: () => unknown, msg: RegExp) => expect(fn).toThrow(msg);

describe("hash chain", () => {
  test("an edited old line is refused", () => {
    const { run } = setup();
    add(run, "followup", undefined, { text: "one" });
    add(run, "node_add", "a");
    const file = join(currentCycleDir(run), "events.jsonl");
    writeFileSync(file, readFileSync(file, "utf8").replace('"one"', '"two"'));
    refused(() => add(run, "node_add", "b"), /line 3: hash chain broken/);
  });

  test("an edited last line is refused", () => {
    const { run } = setup();
    add(run, "followup", undefined, { text: "one" });
    const file = join(currentCycleDir(run), "events.jsonl");
    writeFileSync(file, readFileSync(file, "utf8").replace('"one"', '"two"'));
    refused(() => add(run, "node_add", "b"), /last line differs/);
  });

  test("a removed line is refused", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "node_add", "b");
    const file = join(currentCycleDir(run), "events.jsonl");
    const lines = readFileSync(file, "utf8").split("\n").filter(Boolean);
    writeFileSync(file, [lines[0], lines[2]].join("\n") + "\n");
    refused(() => loadState(run), /line 2: hash chain broken/);
  });
});

describe("forward only", () => {
  test("a done node cannot start again", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "node_start", "a");
    add(run, "node_done", "a");
    refused(() => add(run, "node_start", "a"), /node a is done/);
  });

  test("a phase ends only when its nodes are done", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    refused(() => add(run, "phase_done"), /not done: a/);
  });

  test("an event of kind approved is refused as unknown", () => {
    const { run } = setup();
    refused(() => add(run, "approved" as never), /unknown kind approved/);
  });

  test("the phases run grill, verify, exec, done", () => {
    const { run } = setup();
    const phases = [loadState(run).state.phase];
    for (let i = 0; i < 3; i++) {
      add(run, "phase_done");
      phases.push(loadState(run).state.phase);
    }
    expect(phases).toEqual(["grill", "verify", "exec", "done"]);
  });

  test("the event cannot set its own cycle or phase", () => {
    const { run } = setup();
    const { event } = appendEvent(run, { kind: "node_add", node: "a", data: { phase: "exec" } as never });
    expect(event.phase).toBe("grill");
    expect(event.cycle).toBe(1);
  });
});

describe("retry and evolve", () => {
  test("retry after one error, evolve only after 2 identical errors", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "node_start", "a");
    add(run, "node_fail", "a", { sig: "E1" });
    refused(() => add(run, "node_evolve", "a"), /only after 2 identical/);
    add(run, "node_start", "a");
    add(run, "node_fail", "a", { sig: "E1" });
    refused(() => add(run, "node_start", "a"), /evolve it/);
    add(run, "node_evolve", "a");
    const n = loadState(run).state.nodes.get("a")!;
    expect([n.gen, n.status, n.sameErr]).toEqual([1, "pending", 0]);
  });

  test("a different error resets the count", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "node_start", "a");
    add(run, "node_fail", "a", { sig: "E1" });
    add(run, "node_start", "a");
    add(run, "node_fail", "a", { sig: "E2" });
    expect(loadState(run).state.nodes.get("a")!.sameErr).toBe(1);
  });

  test("node_fail needs a signature", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "node_start", "a");
    refused(() => add(run, "node_fail", "a"), /data.sig/);
  });
});

describe("cap and pause", () => {
  test("the cap refuses one more start", () => {
    const { run } = setup({ cap: 2 });
    for (const n of ["a", "b", "c"]) add(run, "node_add", n);
    add(run, "node_start", "a");
    add(run, "node_start", "b");
    refused(() => add(run, "node_start", "c"), /cap reached: 2/);
  });

  test("pause blocks starts until resume", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "pause");
    refused(() => add(run, "node_start", "a"), /paused/);
    add(run, "resume");
    add(run, "node_start", "a");
  });
});

describe("exec waves", () => {
  test("two units of one wave may not share a file", () => {
    const { run } = setup();
    toExec(run);
    add(run, "node_add", "u1", { wave: 1, files: ["src/a.ts", "src/b.ts"] });
    refused(() => add(run, "node_add", "u2", { wave: 1, files: ["src/b.ts"] }), /u2 and u1 both change src\/b.ts/);
    add(run, "node_add", "u3", { wave: 2, files: ["src/b.ts"] });
  });

  test("a wave starts only after earlier waves are done", () => {
    const { run } = setup();
    toExec(run);
    add(run, "node_add", "u1", { wave: 1, files: ["a"] });
    add(run, "node_add", "u2", { wave: 2, files: ["a"] });
    refused(() => add(run, "node_start", "u2"), /wave 2 waits for u1/);
    add(run, "node_start", "u1");
    add(run, "node_done", "u1");
    add(run, "node_start", "u2");
  });

  test("no node joins a wave lower than one that started", () => {
    const { run } = setup();
    toExec(run);
    add(run, "node_add", "u1", { wave: 2, files: ["a"] });
    add(run, "node_start", "u1");
    refused(() => add(run, "node_add", "u0", { wave: 1, files: ["b"] }), /lower than wave 2/);
  });

  test("an exec node without a wave starts while a wave node waits", () => {
    const { run } = setup();
    add(run, "phase_done");
    add(run, "phase_done");
    add(run, "node_add", "u1", { wave: 1, files: ["a"] });
    add(run, "node_add", "u2", { wave: 2, files: ["b"] });
    add(run, "node_add", "n1", { files: ["a"] });
    refused(() => add(run, "node_start", "u2"), /wave 2 waits for u1/);
    add(run, "node_start", "n1");
    add(run, "node_done", "n1");
  });
});

describe("reopen (Forge.tla Reopen)", () => {
  test("waits while an agent runs", () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "node_start", "a");
    refused(() => add(run, "cycle_open", undefined, { start: "grill", slug: "qa bug" }), /phase boundary: a still running/);
  });

  test("a start later than the current phase stays in this cycle", () => {
    const { run } = setup();
    refused(() => add(run, "cycle_open", undefined, { start: "exec" }), /later than the current phase grill/);
  });

  test("a cycle reopens at grill from verify", () => {
    const { run } = setup();
    add(run, "phase_done");
    add(run, "cycle_open", undefined, { start: "grill", slug: "add refunds" });
    const { state } = loadState(run);
    expect([state.cycle, state.phase]).toEqual([2, "grill"]);
    expect(readdirSync(join(run.dir, "cycles")).sort()).toEqual(["001-initial", "002-add-refunds"]);
  });

  test("HEAD follows the current cycle", () => {
    const { run } = setup();
    add(run, "phase_done");
    add(run, "cycle_open", undefined, { start: "grill", slug: "cex" });
    expect(JSON.parse(readFileSync(join(run.dir, "HEAD"), "utf8"))).toMatchObject({ cycle: 2, dir: "002-cex", phase: "grill", paused: false, events: 1 });
  });

  test("cycle_open starts at grill or exec, not at verify", () => {
    expect(openAt("grill")).toBeNull();
    expect(openAt("exec")).toBeNull();
    expect(openAt("verify")).toMatch(/needs data.start: grill or exec/);
  });
});

test("Refused is the error type for rules", () => {
  const { run } = setup();
  expect(() => add(run, "approved" as never)).toThrow(Refused);
});

describe("retry cap", () => {
  const failOnce = (run: any, sig: string) => {
    add(run, "node_start", "a");
    add(run, "node_fail", "a", { sig });
  };

  test("4 failures block the node across evolves; only the user's retry or skip moves it", () => {
    const { run } = setup();
    add(run, "node_add", "a", { role: "law-proof", slug: "a" });
    failOnce(run, "E1");
    failOnce(run, "E1");
    add(run, "node_evolve", "a");
    failOnce(run, "E2");
    failOnce(run, "E3");
    let n = loadState(run).state.nodes.get("a")!;
    expect([n.fails, n.blocked]).toEqual([4, true]);
    refused(() => add(run, "node_start", "a"), /blocked after 4 failures/);
    refused(() => add(run, "node_evolve", "a"), /blocked/);
    expect(JSON.parse(readFileSync(join(run.dir, "HEAD"), "utf8")).blocked).toEqual(["a"]);

    add(run, "node_retry", "a");
    n = loadState(run).state.nodes.get("a")!;
    expect([n.gen, n.status, n.fails, n.blocked]).toEqual([2, "pending", 0, false]);
    refused(() => add(run, "node_retry", "a"), /not blocked/);
    add(run, "node_start", "a");
  });

  test("skip counts as done, so the phase can end", () => {
    const { run } = setup();
    add(run, "node_add", "a", { role: "law-proof", slug: "a" });
    for (const s of ["E1", "E2", "E3", "E4"]) failOnce(run, s);
    refused(() => add(run, "phase_done"), /not done: a/);
    add(run, "node_skip", "a");
    const n = loadState(run).state.nodes.get("a")!;
    expect([n.status, n.skipped, n.blocked]).toEqual(["done", true, false]);
    add(run, "phase_done");
  });

  test("FORGE_RETRY_CAP sets the cap for new cycles", () => {
    process.env.FORGE_RETRY_CAP = "2";
    const { run } = setup();
    delete process.env.FORGE_RETRY_CAP;
    add(run, "node_add", "a", { role: "law-proof", slug: "a" });
    failOnce(run, "E1");
    failOnce(run, "E2");
    expect(loadState(run).state.nodes.get("a")!.blocked).toBe(true);
  });

  test("a cycle with the nocap flag: a node other than a proof is never blocked by the count, with alternating errors (the same-error path is not tested here) (D8)", () => {
    const { run } = setup();
    expect(loadState(run).state.noCap).toBe(true);
    add(run, "node_add", "impl-1", { role: "implement" });
    for (let i = 0; i < 8; i++) {
      add(run, "node_start", "impl-1");
      add(run, "node_fail", "impl-1", { sig: `E${i % 2}` });
    }
    const n = loadState(run).state.nodes.get("impl-1")!;
    expect([n.fails, n.blocked, n.status]).toEqual([8, false, "failed"]);
    add(run, "node_start", "impl-1");
  });

  test("a cycle with the nocap flag: a proof is still blocked by the count, with four different errors (the same-error path is not tested here)", () => {
    const { run } = setup();
    add(run, "node_add", "p", { role: "law-proof", slug: "p" });
    for (const sig of ["E1", "E2", "E3", "E4"]) {
      add(run, "node_start", "p");
      add(run, "node_fail", "p", { sig });
    }
    expect(loadState(run).state.nodes.get("p")!.blocked).toBe(true);
  });

  test("a cycle with no flag keeps the count rule for every node, applied to synthetic events (not a replay of an old file)", () => {
    const s = emptyState();
    const ev = (kind: Event["kind"], node?: string, data?: Record<string, unknown>) => ({ ts: "", cycle: 1, phase: "grill" as const, kind, node, data, prev: GENESIS }) as Event;
    expect(apply(s, ev("cycle_open", undefined, { start: "grill" }))).toBeNull();
    s.count = 1; // replay counts the cycle_open line; apply alone does not
    expect(s.noCap).toBe(false);
    expect(apply(s, ev("node_add", "impl-1", { role: "implement" }))).toBeNull();
    for (let i = 0; i < 4; i++) {
      expect(apply(s, ev("node_start", "impl-1"))).toBeNull();
      expect(apply(s, ev("node_fail", "impl-1", { sig: `E${i}` }))).toBeNull();
    }
    expect(s.nodes.get("impl-1")!.blocked).toBe(true);
  });
});

describe("node_gap (D6)", () => {
  test("a running proof ends done with its gap, and the grill phase can end", () => {
    const { run } = setup();
    add(run, "node_add", "p", { role: "law-proof", slug: "p" });
    add(run, "node_start", "p");
    add(run, "node_gap", "p", { reason: "the model cannot reach the state", outcome: { kind: "Pass" } });
    const n = loadState(run).state.nodes.get("p")!;
    expect([n.status, n.blocked, n.gap]).toEqual(["done", false, "the model cannot reach the state"]);
    add(run, "phase_done");
  });

  test("a blocked proof ends done with its gap; a proof that is not blocked or not failed is refused", () => {
    const { run } = setup();
    add(run, "node_add", "p", { role: "law-proof", slug: "p" });
    add(run, "node_add", "q", { role: "law-proof", slug: "q" });
    refused(() => add(run, "node_gap", "p", { reason: "x" }), /only a running or blocked proof/);
    for (const s of ["E1", "E2", "E3", "E4"]) {
      add(run, "node_start", "p");
      add(run, "node_fail", "p", { sig: s });
    }
    expect(loadState(run).state.nodes.get("p")!.blocked).toBe(true);
    add(run, "node_gap", "p", { reason: "no mutant is caught" });
    const n = loadState(run).state.nodes.get("p")!;
    expect([n.status, n.blocked, n.gap]).toEqual(["done", false, "no mutant is caught"]);
    refused(() => add(run, "node_gap", "q", { reason: "x" }), /only a running or blocked proof/);
  });

  test("only a proof ends with a gap, and the gap needs a reason", () => {
    const { run } = setup();
    add(run, "node_add", "i", { role: "implement" });
    add(run, "node_add", "p", { role: "law-proof", slug: "p" });
    add(run, "node_start", "i");
    refused(() => add(run, "node_gap", "i", { reason: "x" }), /only a proof ends with a gap/);
    add(run, "node_start", "p");
    refused(() => add(run, "node_gap", "p"), /node_gap needs data.reason/);
  });

  test("the gap kind is the user's or the program's: an agent is refused", async () => {
    expect(HUMAN_KINDS).toContain("node_gap");
    const { run } = setup();
    add(run, "node_add", "p", { role: "law-proof", slug: "p" });
    add(run, "node_start", "p");
    Object.assign(process.env, { FORGE_RUN: run.dir, FORGE_NODE: "p" });
    const log = console.log, err = console.error;
    console.log = console.error = () => {};
    try {
      expect(await main(["append", "node_gap", "--node", "p", "--data", JSON.stringify({ reason: "x" })])).toBe(1);
    } finally {
      console.log = log;
      console.error = err;
      delete process.env.FORGE_RUN;
      delete process.env.FORGE_NODE;
    }
    expect(loadState(run).state.nodes.get("p")?.status).toBe("running");
  });
});

describe("one-graph history", () => {
  test("cycle_open records where it came from; an unknown from.node is refused; history lists every cycle", async () => {
    const { run } = setup();
    add(run, "node_add", "a");
    add(run, "node_start", "a");
    add(run, "node_done", "a");
    add(run, "phase_done");
    add(run, "node_add", "tla-x");
    add(run, "node_start", "tla-x");
    add(run, "node_done", "tla-x");
    refused(() => appendEvent(run, { kind: "cycle_open", data: { start: "grill", slug: "cex x", reason: "x fails", from: { node: "nope" } } }), /not a node of cycle 1/);
    appendEvent(run, { kind: "cycle_open", data: { start: "grill", slug: "cex x", reason: "x fails", from: { node: "tla-x" } } });
    const { history } = await import("../src/status");
    const h = history(run);
    expect(h.map((c) => [c.cycle, c.slug, c.phase])).toEqual([[1, "initial", "verify"], [2, "cex-x", "grill"]]);
    expect(h[1].from).toEqual({ cycle: 1, phase: "verify", node: "tla-x" });
    expect(h[1].reason).toBe("x fails");
    expect(h[0].nodes.map((n) => [n.id, n.status])).toEqual([["a", "done"], ["tla-x", "done"]]);
    expect(h[0].from).toBeNull();
  });
});

test("node_block: a failed node is blocked at once; then only the user's retry or skip moves it", () => {
  const { run } = setup();
  add(run, "node_add", "a");
  refused(() => add(run, "node_block", "a"), /only a failed node can be blocked/);
  add(run, "node_start", "a");
  add(run, "node_fail", "a", { sig: "E1" });
  expect(loadState(run).state.nodes.get("a")!.blocked).toBe(false);
  add(run, "node_block", "a");
  expect(loadState(run).state.nodes.get("a")!.blocked).toBe(true);
  refused(() => add(run, "node_block", "a"), /already blocked/);
  refused(() => add(run, "node_start", "a"), /is blocked/);
  refused(() => add(run, "node_evolve", "a"), /blocked/);
  add(run, "node_retry", "a");
  const n = loadState(run).state.nodes.get("a")!;
  expect([n.status, n.blocked, n.fails]).toEqual(["pending", false, 0]);
});
