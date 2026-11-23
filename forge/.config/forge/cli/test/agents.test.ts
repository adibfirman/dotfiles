import { describe, expect, test } from "bun:test";
import { appendFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { basename, join } from "node:path";
import { currentCycleDir, loadState, readLines } from "../src/append";
import { cleanSpawn, decide, followup, followups, liveDriver, reconcile, specs, startCoordinator, startRoute } from "../src/agents";
import { driveRound } from "../src/drive";
import { main } from "../src/main";
import { closeTerminal, isLive, nodeSpawnId, spawnInfo, spawnNode } from "../src/spawn";
import { status } from "../src/status";
import { add, hcCalls, setup } from "./helpers";

const quiet = async <T>(fn: () => T | Promise<T>): Promise<T> => {
  const log = console.log, err = console.error;
  console.log = console.error = () => {};
  try { return await fn(); } finally { console.log = log; console.error = err; }
};

/** Move the current cycle from grill to done: 3 phase_done events, no node needed. */
const toDone = (run: Parameters<typeof add>[0]) => {
  add(run, "phase_done");
  add(run, "phase_done");
  add(run, "phase_done");
};

describe("driver", () => {
  test("starts as a program (forge drive), outlives its parent, and is counted as drive-1", () => {
    const env = setup({ cap: 1 });
    const c = startCoordinator(env.run);
    expect([c.role, c.id]).toEqual(["drive", "drive-1"]);
    const run = hcCalls(env).find((x) => x[0] === "run")!;
    expect(run).toContain("--outlive-parent");
    expect(run).toContain("/usr/bin/env");
    expect(run).toContain("drive");
    expect(run).not.toContain("claude");
    expect(JSON.parse(readFileSync(join(currentCycleDir(env.run), ".spawn", "drive-1.json"), "utf8")).model).toBe("program");
    // not counted in the cap: a node can still start
    add(env.run, "node_add", "a");
    expect(spawnNode(env.run, "find-proof", "a", "x").status).toBe("started");
    expect(status(env.run).coordinators).toEqual([{ role: "drive", id: "drive-1" }]);
    expect(status(env.run).coordinator).toEqual({ id: "drive-1", terminal: c.terminal });
  });

  test("starts for any work phase; a live driver blocks a second start, also for the user; none when the run is done", () => {
    const env = setup();
    expect(startCoordinator(env.run).id).toBe("drive-1");
    expect(() => startCoordinator(env.run)).toThrow("a driver already runs: drive-1");
    // The first driver ends. A later phase can start the next one.
    expect(closeTerminal(currentCycleDir(env.run), "drive-1")).toBe(true);
    add(env.run, "phase_done");
    expect(startCoordinator(env.run).id).toBe("drive-2");
    add(env.run, "phase_done");
    add(env.run, "phase_done");
    expect(loadState(env.run).state.phase).toBe("done");
    expect(() => startCoordinator(env.run)).toThrow("the run is done");
  });

  test("a paused run does not start a driver", () => {
    const env = setup();
    add(env.run, "pause");
    expect(() => startCoordinator(env.run)).toThrow("the run is paused");
  });

  test("a node cannot be a driver or a route agent", () => {
    const env = setup();
    add(env.run, "node_add", "a");
    expect(() => spawnNode(env.run, "route", "a", "x")).toThrow("route is not a node role: use forge coord");
  });
});

describe("follow-ups", () => {
  test("with no live driver, a route agent starts for it", async () => {
    const env = setup();
    const r = followup(env.run, "QA: login fails after refresh", "qa");
    expect(r).toEqual({ id: "1-1", route: "route-1" });
    expect(followups(env.run)).toEqual([{ id: "1-1", source: "qa", text: "QA: login fails after refresh", handled: false }]);
    const run = hcCalls(env).filter((x) => x[0] === "run").pop()!;
    expect(run).toContain("--outlive-parent");
    expect(run.some((a) => a.includes("Follow-up id: 1-1") && a.includes("QA: login fails after refresh"))).toBe(true);
    expect(run.some((a) => a.includes("forge append cycle_open") && a.includes('"followup":"1-1"'))).toBe(true);
    const prompt = readFileSync(run[run.indexOf("--append-system-prompt-file") + 1], "utf8");
    expect(prompt).toContain("You are route.");
  });

  test("a live driver keeps it in the queue: no message is sent", async () => {
    const env = setup();
    const c = startCoordinator(env.run);
    expect(liveDriver(env.run)?.id).toBe("drive-1");
    const r = followup(env.run, "also support refunds");
    expect(r).toEqual({ id: "1-1", driver: "drive-1" });
    expect(hcCalls(env).some((x) => x[0] === "send")).toBe(false);
    expect(followups(env.run)[0]).toMatchObject({ id: "1-1", handled: false });
    expect(c.id).toBe("drive-1");
  });

  test("a done run has no live driver: a route agent starts", async () => {
    const env = setup();
    startCoordinator(env.run);
    toDone(env.run);
    const r = followup(env.run, "late input");
    expect(r).toEqual({ id: "1-1", route: "route-1" });
  });

  test("a grill follow-up option is stored with the follow-up", async () => {
    const env = setup();
    followup(env.run, "change the spec", "user", "me");
    expect(followups(env.run)[0]).toMatchObject({ id: "1-1", source: "user", text: "change the spec" });
    expect(() => followup(env.run, "x", "user", "maybe")).toThrow('--grill must be auto or me, not "maybe"');
  });

  test("status says why the cycle exists", async () => {
    const env = setup();
    followup(env.run, "QA: crash on refresh", "qa");
    add(env.run, "cycle_open", undefined, { start: "grill", slug: "qa crash", reason: "a QA bug", followup: "1-1" });
    expect(status(env.run).cycleOpen).toEqual({ start: "grill", slug: "qa-crash", reason: "a QA bug", followup: { id: "1-1", source: "qa", text: "QA: crash on refresh" } });
  });

  test("an event with data.followup marks it handled", async () => {
    const env = setup();
    followup(env.run, "x");
    add(env.run, "cycle_open", undefined, { start: "grill", slug: "x", followup: "1-1" });
    expect(followups(env.run)[0].handled).toBe(true);
  });

  test("startRoute starts a route agent for a known follow-up, and refuses an unknown one", () => {
    const env = setup();
    followup(env.run, "rename the button", "pr");
    const r = startRoute(env.run, "1-1");
    expect([r.role, r.id]).toEqual(["route", "route-2"]);
    expect(startRoute(env.run, "1-1").id).toBe("route-3");
    expect(() => startRoute(env.run, "9-9")).toThrow("no follow-up 9-9 in this run");
  });

  test("a paused run does not start a route agent", () => {
    const env = setup();
    followup(env.run, "x");
    add(env.run, "pause");
    expect(() => startRoute(env.run, "1-1")).toThrow("the run is paused");
  });
});

describe("reconcile", () => {
  test("a running node whose agent is gone fails with agent lost", async () => {
    const env = setup();
    add(env.run, "node_add", "a");
    const s = spawnNode(env.run, "find-proof", "a", "x");
    appendFileSync(env.log + ".dead", s.terminal + "\n");
    expect(reconcile(env.run).lost).toEqual(["a"]);
    const n = loadState(env.run).state.nodes.get("a")!;
    expect([n.status, n.lastSig]).toEqual(["failed", "agent lost"]);
  });

  test("closes other drivers, not the caller", async () => {
    const env = setup();
    startCoordinator(env.run);
    const r = reconcile(env.run, "drive-2");
    expect(r.closed).toEqual(["001-initial/drive-1"]);
    expect(reconcile(env.run, "drive-1").closed).toEqual([]);
  });
});

describe("closeEarlierCoordinators", () => {
  test("the first round of a driver closes a route whose follow-up is handled and an earlier driver, not a node; the second round adds no comment", () => {
    const env = setup();
    followup(env.run, "the price list is wrong");
    const routeCycle = currentCycleDir(env.run);
    const routeTerminal = spawnInfo(routeCycle, "route-1")!.terminal;
    add(env.run, "cycle_open", undefined, { start: "grill", slug: "price list", reason: "the price list", followup: "1-1" });
    const cycle = currentCycleDir(env.run);
    startCoordinator(env.run);
    const driveTerminal = spawnInfo(cycle, "drive-1")!.terminal;
    add(env.run, "node_add", "a");
    spawnNode(env.run, "find-proof", "a", "x");
    const nodeTerminal = spawnInfo(cycle, nodeSpawnId("a", 0))!.terminal;
    const deps = { check: () => "PASS" as const, lawCheck: () => ({ ok: true, out: "" }), fileLines: () => 10, isCommit: () => true, sleep: () => {}, log: () => {} };
    const drivers = () => readLines(join(cycle, "events.jsonl")).map((l) => JSON.parse(l) as { kind: string; data?: Record<string, unknown> })
      .filter((e) => e.kind === "comment" && e.data?.driver === "drive-2");

    process.env.FORGE_NODE = "drive-2";
    try {
      driveRound(env.run, deps);
      expect(drivers()).toHaveLength(1);
      expect(drivers()[0].data?.closed).toEqual([`${basename(routeCycle)}/route-1`, `${basename(cycle)}/drive-1`]);
      driveRound(env.run, deps);
    } finally {
      delete process.env.FORGE_NODE;
    }
    expect(drivers()).toHaveLength(1);
    expect(isLive(routeTerminal)).toBe(false);
    expect(isLive(driveTerminal)).toBe(false);
    expect(isLive(nodeTerminal)).toBe(true);
  });

  test("a route whose follow-up is not handled yet stays open; the earlier driver is still closed", () => {
    const env = setup();
    followup(env.run, "the price list is wrong");
    const cycle = currentCycleDir(env.run);
    const routeTerminal = spawnInfo(cycle, "route-1")!.terminal;
    startCoordinator(env.run);
    const driveTerminal = spawnInfo(cycle, "drive-1")!.terminal;
    const deps = { check: () => "PASS" as const, lawCheck: () => ({ ok: true, out: "" }), fileLines: () => 10, isCommit: () => true, sleep: () => {}, log: () => {} };
    const drivers = () => readLines(join(cycle, "events.jsonl")).map((l) => JSON.parse(l) as { kind: string; data?: Record<string, unknown> })
      .filter((e) => e.kind === "comment" && e.data?.driver === "drive-2");

    process.env.FORGE_NODE = "drive-2";
    try {
      driveRound(env.run, deps);
    } finally {
      delete process.env.FORGE_NODE;
    }
    expect(drivers()[0].data?.closed).toEqual(["001-initial/drive-1"]);
    expect(isLive(routeTerminal)).toBe(true);
    expect(isLive(driveTerminal)).toBe(false);
  });
});

test("node_done through the CLI closes the agent's terminal", async () => {
  const env = setup();
  process.env.FORGE_RUN = env.run.dir;
  add(env.run, "node_add", "a");
  spawnNode(env.run, "find-proof", "a", "x");
  expect(await quiet(() => main(["append", "node_done", "--node", "a"]))).toBe(0);
  expect(hcCalls(env).map((c) => c[0])).toContain("kill");
});

test("node_gap through the CLI closes the terminal of a running proof and frees its slot", async () => {
  const env = setup();
  process.env.FORGE_RUN = env.run.dir;
  add(env.run, "node_add", "prove-a", { role: "law-proof", slug: "a" });
  spawnNode(env.run, "law-proof", "prove-a", "x");
  expect(await quiet(() => main(["append", "node_gap", "--node", "prove-a", "--data", JSON.stringify({ reason: "no mutant is caught" })]))).toBe(0);
  expect(hcCalls(env).map((c) => c[0])).toContain("kill");
  expect(loadState(env.run).state.nodes.get("prove-a")?.status).toBe("done");
});

test("the driver that ends the run is closed after a delay", async () => {
  const env = setup();
  process.env.FORGE_RUN = env.run.dir;
  startCoordinator(env.run);
  add(env.run, "phase_done");
  add(env.run, "phase_done");
  Object.assign(process.env, { FORGE_NODE: "drive-1", FORGE_CLOSE_DELAY_S: "0" });
  expect(await quiet(() => main(["append", "phase_done"]))).toBe(0);
  delete process.env.FORGE_NODE;
  for (let i = 0; i < 40 && !hcCalls(env).some((c) => c[0] === "kill"); i++) await Bun.sleep(100);
  expect(hcCalls(env).filter((c) => c[0] === "kill")).toHaveLength(1);
});

test("specs: the spec, the laws, the plan, and the report of the newest cycle that has them", () => {
  const env = setup();
  const dir = currentCycleDir(env.run);
  expect(specs(env.run)).toEqual({ spec: null, laws: null, plan: null, report: null });
  mkdirSync(join(dir, "grill"), { recursive: true });
  writeFileSync(join(dir, "grill", "SPEC.md"), "s");
  expect(specs(env.run).spec).toBe(join(dir, "grill/SPEC.md"));
  mkdirSync(join(dir, "verify"), { recursive: true });
  writeFileSync(join(dir, "verify", "laws.md"), "l");
  mkdirSync(join(dir, "exec"), { recursive: true });
  writeFileSync(join(dir, "exec", "plan.md"), "p");
  writeFileSync(join(dir, "report.md"), "r");
  expect(specs(env.run)).toEqual({
    spec: join(dir, "grill/SPEC.md"), laws: join(dir, "verify/laws.md"), plan: join(dir, "exec/plan.md"), report: join(dir, "report.md"),
  });
});

test("retry, skip, and config changes are the user's: an agent shell (FORGE_NODE) is refused", async () => {
  const env = setup();
  process.env.FORGE_NODE = "drive-1";
  try {
    expect(await main(["append", "node_retry", "--run", env.run.dir])).toBe(1);
    expect(await main(["retry", "a", "--run", env.run.dir])).toBe(1);
    expect(await main(["config", "grill-rounds", "2", "--main", env.repo])).toBe(1);
  } finally {
    delete process.env.FORGE_NODE;
  }
});

test("decide: retry starts a driver when none is live; with a live driver it only records the decision", () => {
  const env = setup();
  add(env.run, "node_add", "a", { role: "law-proof", slug: "a" }); // a proof is the node the count blocks in a cycle with no cap (D8)
  for (const s of ["E1", "E2", "E3", "E4"]) {
    add(env.run, "node_start", "a");
    add(env.run, "node_fail", "a", { sig: s });
  }
  const r = decide(env.run, "a", "retry");
  expect(r).toMatchObject({ node: "a", how: "retry", driver: "drive-1" });
  expect(loadState(env.run).state.nodes.get("a")!.blocked).toBe(false);
  // the driver is live now: a skip after the next block is recorded, and no driver starts
  for (const s of ["E1", "E2", "E3", "E4"]) {
    add(env.run, "node_start", "a");
    add(env.run, "node_fail", "a", { sig: s });
  }
  const runs = hcCalls(env).filter((c) => c[0] === "run").length;
  const s = decide(env.run, "a", "skip");
  expect(s).toEqual({ node: "a", how: "skip", driver: "drive-1" });
  expect(hcCalls(env).filter((c) => c[0] === "run").length).toBe(runs);
  expect(loadState(env.run).state.nodes.get("a")!.status).toBe("done");
});

test("a driver outlives its starter and types no note into it; a node stays under its driver", () => {
  const env = setup();
  startCoordinator(env.run);
  const coordRun = hcCalls(env).find((c) => c[0] === "run" && c.includes("f-local-task-1-drive-g1"))!;
  expect(coordRun).toEqual(expect.arrayContaining(["--outlive-parent", "--no-notify"]));
  expect(coordRun).not.toContain("--parent");
  add(env.run, "node_add", "a", { role: "find-proof" });
  spawnNode(env.run, "find-proof", "a", "find it");
  const nodeRun = hcCalls(env).filter((c) => c[0] === "run").pop()!;
  expect(nodeRun.slice(0, nodeRun.indexOf("claude"))).not.toContain("--no-notify");
});

test("a run of the old flow (its cycle_open has no flow 2) is at rest: every state read works, a write is refused", () => {
  const env = setup();
  const file = join(currentCycleDir(env.run), "events.jsonl");
  const open = JSON.parse(readFileSync(file, "utf8").split("\n")[0]);
  delete open.data.flow;
  writeFileSync(file, JSON.stringify(open) + "\n");
  rmSync(join(env.run.dir, "HEAD"), { force: true });
  expect(status(env.run)).toMatchObject({ step: "OLD", oldFlow: true, phase: "done", oldPhase: "grill" });
  expect(loadState(env.run).state.phase).toBe("done");
  expect(() => add(env.run, "node_add", "x", { role: "grill" })).toThrow("this cycle is from the old flow: send a follow-up to continue");
});

test("status step: GRILLING at the start, then the running role, then STOPPED on a blocked note", () => {
  const env = setup();
  expect(status(env.run).step).toBe("GRILLING");
  add(env.run, "node_add", "f1", { role: "find-proof" });
  add(env.run, "node_start", "f1", { role: "find-proof" });
  expect(status(env.run).step).toBe("ANSWERS");
  add(env.run, "node_done", "f1");
  add(env.run, "comment", undefined, { text: "blocked: check needs git push: git push" });
  expect(status(env.run).step).toBe("STOPPED");
  expect(status(env.run).spec).toEqual({ spec: null, laws: null, plan: null, report: null });
});

test("a cycle starts at exec only after an earlier cycle has its laws and reached exec or done", () => {
  // cycle 1 done without laws: cycle 2 may not start at exec
  const without = setup();
  toDone(without.run);
  add(without.run, "cycle_open", undefined, { start: "grill", slug: "second" });
  toDone(without.run);
  expect(() => add(without.run, "cycle_open", undefined, { start: "exec", slug: "third" })).toThrow("a cycle can start at exec only after an earlier cycle has verify/laws.md");
  // cycle 1 done with its laws: cycle 2 may start at exec
  const withLaws = setup();
  mkdirSync(join(currentCycleDir(withLaws.run), "verify"), { recursive: true });
  writeFileSync(join(currentCycleDir(withLaws.run), "verify", "laws.md"), "## Invariants\n");
  toDone(withLaws.run);
  add(withLaws.run, "cycle_open", undefined, { start: "grill", slug: "second" });
  toDone(withLaws.run);
  add(withLaws.run, "cycle_open", undefined, { start: "exec", slug: "third" });
  expect(loadState(withLaws.run).state.phase).toBe("exec");
});

describe("debug files of old cycles", () => {
  test("cleanSpawn deletes .spawn of an older cycle once its terminals are gone", () => {
    const env = setup();
    const first = currentCycleDir(env.run);
    add(env.run, "node_add", "a", { role: "find-proof" });
    spawnNode(env.run, "find-proof", "a", "x");
    const terminal = JSON.parse(readFileSync(join(first, ".spawn", "a-g0.json"), "utf8")).terminal;
    add(env.run, "node_done", "a");
    add(env.run, "cycle_open", undefined, { start: "grill", slug: "next", reason: "r" });
    expect(cleanSpawn(env.run)).toEqual([]); // the terminal of node a is still live
    expect(existsSync(join(first, ".spawn"))).toBe(true);
    appendFileSync(env.log + ".dead", terminal + "\n");
    expect(cleanSpawn(env.run)).toEqual([basename(first)]);
    expect(existsSync(join(first, ".spawn"))).toBe(false);
    expect(existsSync(join(first, "events.jsonl"))).toBe(true);
  });

  test("cleanSpawn keeps .spawn of a cycle with a blocked node", () => {
    const env = setup();
    const first = currentCycleDir(env.run);
    add(env.run, "node_add", "b", { role: "law-proof", slug: "b" });
    for (const sig of ["e1", "e2", "e3", "e4"]) {
      add(env.run, "node_start", "b");
      add(env.run, "node_fail", "b", { sig });
    }
    expect(loadState(env.run).state.nodes.get("b")!.blocked).toBe(true);
    mkdirSync(join(first, ".spawn"), { recursive: true });
    writeFileSync(join(first, ".spawn", "b-g0-prompt.md"), "x");
    add(env.run, "cycle_open", undefined, { start: "grill", slug: "next", reason: "r" });
    expect(cleanSpawn(env.run)).toEqual([]);
    expect(existsSync(join(first, ".spawn"))).toBe(true);
  });

  test("forge append cycle_open deletes .spawn of the older cycles", async () => {
    const env = setup();
    const first = currentCycleDir(env.run);
    mkdirSync(join(first, ".spawn"), { recursive: true });
    writeFileSync(join(first, ".spawn", "a-g0-prompt.md"), "x");
    const code = await quiet(() => main(["append", "cycle_open", "--data", JSON.stringify({ start: "grill", slug: "next", reason: "r" }), "--run", env.run.dir]));
    expect(code).toBe(0);
    expect(currentCycleDir(env.run)).not.toBe(first);
    expect(existsSync(join(first, ".spawn"))).toBe(false);
  });
});
