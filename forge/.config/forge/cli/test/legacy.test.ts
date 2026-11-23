import { describe, expect, test } from "bun:test";
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { appendEvent, currentCycleDir, cycleDirs, loadState, Refused } from "../src/append";
import { followup, grillMode, oldInputs, reconcile, specs } from "../src/agents";
import { eventsOf, ctxOf, runAct } from "../src/acts";
import { driveRound } from "../src/drive";
import { needsOf } from "../src/checks";
import { hashLine } from "../src/events";
import { history, status } from "../src/status";
import { coordinatorOf, runs } from "../src/registry";
import { add, hcCalls, setup } from "./helpers";

/** Write one cycle file of the old flow: each row is an event; the chain of prev hashes is kept. */
function writeCycle(dir: string, rows: Record<string, unknown>[]) {
  mkdirSync(dir, { recursive: true });
  let prev = "genesis";
  const lines = rows.map((r) => {
    const line = JSON.stringify({ ts: "2026-01-01T00:00:00.000Z", prev, ...r });
    prev = hashLine(line);
    return line;
  });
  writeFileSync(join(dir, "events.jsonl"), lines.join("\n") + "\n");
}

/**
 * An old run: cycle 001 was approved and reached done (its open has no flow), and cycle 002 stopped in grill.
 * Its spec, plan, and context are real files, so the new inputs can name them.
 */
function oldRun() {
  const env = setup();
  rmSync(join(env.run.dir, "cycles"), { recursive: true, force: true });
  rmSync(join(env.run.dir, "HEAD"), { force: true });
  const c1 = join(env.run.dir, "cycles", "001-first-request");
  const c2 = join(env.run.dir, "cycles", "002-second-try");
  writeCycle(c1, [
    { cycle: 1, phase: "grill", kind: "cycle_open", data: { start: "grill", slug: "first-request", cap: 4, retryCap: 4, reason: "first request" } },
    { cycle: 1, phase: "grill", kind: "node_add", node: "grill-me", data: { role: "grill" } },
    { cycle: 1, phase: "grill", kind: "node_done", node: "grill-me" },
    { cycle: 1, phase: "grill", kind: "phase_done" },
    { cycle: 1, phase: "gate", kind: "approved" },
    { cycle: 1, phase: "gate", kind: "phase_done" },
    { cycle: 1, phase: "verify", kind: "node_add", node: "laws-r0", data: { role: "law-generate" } },
    { cycle: 1, phase: "verify", kind: "node_done", node: "laws-r0" },
    { cycle: 1, phase: "verify", kind: "phase_done" },
    { cycle: 1, phase: "exec", kind: "node_add", node: "impl-01", data: { role: "implement", wave: 1, files: ["a.ts"] } },
    { cycle: 1, phase: "exec", kind: "node_done", node: "impl-01" },
    { cycle: 1, phase: "exec", kind: "phase_done" },
  ]);
  writeFileSync(join(c1, "context.md"), "First request text.\n");
  mkdirSync(join(c1, "gate"), { recursive: true });
  writeFileSync(join(c1, "gate", "SPEC.md"), "# Spec\n");
  mkdirSync(join(c1, "exec"), { recursive: true });
  writeFileSync(join(c1, "exec", "plan.md"), "- impl-01 | wave 1 | files: a.ts | laws: none\n");
  writeCycle(c2, [
    { cycle: 2, phase: "grill", kind: "cycle_open", data: { start: "grill", slug: "second-try", cap: 4, retryCap: 4, reason: "second try" } },
    { cycle: 2, phase: "grill", kind: "node_add", node: "grill-r1", data: { role: "grill" } },
    { cycle: 2, phase: "grill", kind: "node_start", node: "grill-r1", data: { role: "grill" } },
  ]);
  mkdirSync(join(c2, "grill"), { recursive: true });
  writeFileSync(join(c2, "grill", "round-1.md"), "Q1 [fact]: where is it?\n");
  return { env, c1, c2 };
}

const read = (file: string) => readFileSync(file, "utf8");

describe("old flow runs", () => {
  test("an old run is at rest and status reads it", () => {
    const { env } = oldRun();
    const { state, legacy } = loadState(env.run);
    expect(legacy).toBe(true);
    expect(state.phase).toBe("done");
    expect(state.cycle).toBe(2);
    expect(state.paused).toBe(false);
    expect(state.nodes.size).toBe(0);
    const s = status(env.run);
    expect(s.step).toBe("OLD");
    expect(s.phase).toBe("done");
    expect(s.oldFlow).toBe(true);
    expect(s.oldPhase).toBe("grill");
    expect(s.cycle).toBe(2);
    expect(s.cycleOpen.start).toBe("grill");
  });

  test("history marks each old cycle legacy and reads its phase and nodes", () => {
    const { env, c2 } = oldRun();
    // a line that is not JSON is skipped by the reader of an old cycle
    writeFileSync(join(c2, "events.jsonl"), "not json\n" + read(join(c2, "events.jsonl")));
    const h = history(env.run);
    expect(h.map((c) => c.legacy)).toEqual([true, true]);
    expect(h[0]).toEqual({
      cycle: 1, dir: "001-first-request", legacy: true, start: "grill", slug: "first-request", reason: "first request",
      from: null, followup: null, phase: "done",
      nodes: [
        { id: "grill-me", status: "done", role: "grill", wave: null },
        { id: "laws-r0", status: "done", role: "law-generate", wave: null },
        { id: "impl-01", status: "done", role: "implement", wave: 1 },
      ],
    });
    expect(h[1].phase).toBe("grill");
    expect(h[1].nodes).toEqual([{ id: "grill-r1", status: "running", role: "grill", wave: null }]);
  });

  test("the first round of a driver in an old-flow cycle closes nothing and writes no comment", () => {
    const { env, c2 } = oldRun();
    const deps = { check: () => "PASS" as const, lawCheck: () => ({ ok: true, out: "" }), fileLines: () => 10, isCommit: () => true, sleep: () => {}, log: () => {} };
    process.env.FORGE_NODE = "drive-9";
    let refused: string | null | undefined;
    try {
      refused = driveRound(env.run, deps).refused;
    } finally {
      delete process.env.FORGE_NODE;
    }
    expect(refused).toBeNull();
    expect(read(join(c2, "events.jsonl")).includes('"driver":"drive-9"')).toBe(false);
  });

  test("a follow-up opens a flow 2 cycle at grill and starts the driver, with no route agent", () => {
    const { env, c1, c2 } = oldRun();
    const before = [read(join(c1, "events.jsonl")), read(join(c2, "events.jsonl"))];
    const r = followup(env.run, "Change the title of the page");
    expect(r).toEqual({ id: "3-1", driver: "drive-1" });
    const cur = loadState(env.run);
    expect([cur.legacy, cur.state.cycle, cur.state.phase]).toEqual([false, 3, "grill"]);
    const open = JSON.parse(read(join(cur.cycleDir, "events.jsonl")).split("\n")[0]);
    expect(open.data).toMatchObject({ start: "grill", reason: "Change the title of the page", followup: "3-1", flow: 2, from: { cycle: 2, phase: "grill" } });
    expect(status(env.run).cycleOpen.followup).toEqual({ id: "3-1", source: "user", text: "Change the title of the page" });
    expect(hcCalls(env).some((x) => x[0] === "run" && x.includes("drive"))).toBe(true);
    expect(cycleDirs(env.run).flatMap((d) => read(join(d, "events.jsonl")).split("\n")).some((l) => l.includes('"route"'))).toBe(false);
    expect([read(join(c1, "events.jsonl")), read(join(c2, "events.jsonl"))]).toEqual(before);
  });

  test("a legacy cycle refuses every event but a follow-up, and a cycle cannot start at exec", () => {
    const { env } = oldRun();
    expect(() => appendEvent(env.run, { kind: "node_add", node: "x", data: { role: "grill" } })).toThrow(Refused);
    expect(() => appendEvent(env.run, { kind: "node_add", node: "x", data: { role: "grill" } })).toThrow(
      "this cycle is from the old flow: send a follow-up to continue",
    );
    expect(() => appendEvent(env.run, { kind: "coord_start", data: { role: "drive", id: "drive-1" } })).toThrow("old flow");
    expect(() => appendEvent(env.run, { kind: "cycle_open", data: { start: "exec", slug: "x", reason: "x" } })).toThrow(
      "this cycle is from the old flow: send a follow-up to continue",
    );
    expect(() => appendEvent(env.run, { kind: "cycle_open", data: { start: "grill", slug: "x", reason: "x" } })).toThrow(
      "this cycle is from the old flow: send a follow-up to continue",
    );
  });

  test("forge append followup on an old run is refused, with the hint to use forge followup", () => {
    const { env, c2 } = oldRun();
    const before = read(join(c2, "events.jsonl"));
    expect(() => appendEvent(env.run, { kind: "followup", data: { text: "x", source: "user" } })).toThrow(
      "this cycle is from the old flow: send a follow-up to continue (use forge followup)",
    );
    expect(read(join(c2, "events.jsonl"))).toBe(before);
  });

  test("a line that is not JSON does not stop the readers of an old run", async () => {
    const { env, c1, c2 } = oldRun();
    // a damaged line first in the newest old cycle, and one in the middle of the first
    writeFileSync(join(c2, "events.jsonl"), "not json\n" + read(join(c2, "events.jsonl")));
    writeFileSync(join(c1, "events.jsonl"), read(join(c1, "events.jsonl")).replace('{"ts"', "garbage\n{\"ts\""));
    expect(status(env.run).oldPhase).toBe("grill");
    expect(history(env.run).map((c) => c.phase)).toEqual(["done", "grill"]);
    expect(grillMode(env.run)).toBe("auto");
    expect(needsOf(env.run)).toBeNull();
    expect(coordinatorOf(env.run.dir, { dir: "002-second-try" })).toBeNull();
    expect(eventsOf(c1).length).toBe(12);
    expect(reconcile(env.run, "drive-9")).toEqual({ lost: [], closed: [] });
  });

  test("a follow-up on an old run is refused while an agent of the old flow still runs", () => {
    const { env, c2 } = oldRun();
    mkdirSync(join(c2, ".spawn"), { recursive: true });
    writeFileSync(join(c2, ".spawn", "grill-r1-1.json"), JSON.stringify({ terminal: "t-live" }));
    expect(() => followup(env.run, "Change the title of the page")).toThrow(
      "an agent of the old flow still runs in this run (t-live): close it first",
    );
    expect(loadState(env.run).state.cycle).toBe(2);
    writeFileSync(`${env.log}.dead`, "t-live\n");
    expect(followup(env.run, "Change the title of the page")).toEqual({ id: "3-1", driver: "drive-1" });
  });

  test("a follow-up on an old run copies no laws of an old cycle", () => {
    const { env, c1 } = oldRun();
    mkdirSync(join(c1, "verify"), { recursive: true });
    writeFileSync(join(c1, "verify", "laws.md"), "## Invariants\n1. paid-once: an order is paid once\n   promise: P1\n");
    followup(env.run, "Change the title of the page");
    add(env.run, "phase_done"); // grill to verify
    const cycle = currentCycleDir(env.run);
    runAct(ctxOf(env.run, { sleep: () => {}, log: () => {} }, "verify", { snap: { nodes: [] }, nodes: [], cycleDir: cycle, specPath: join(cycle, "grill", "SPEC.md") }), { kind: "AddLawGen", fix: "Free" });
    expect(existsSync(join(cycle, "verify", "laws.md"))).toBe(false);
  });

  test("specs of an old run name its approved spec and its plan, and no laws or report", () => {
    const { env, c1 } = oldRun();
    expect(specs(env.run)).toEqual({ spec: join(c1, "gate", "SPEC.md"), laws: null, plan: join(c1, "exec", "plan.md"), report: null });
  });

  test("the grill of a follow-up on an old run names the old inputs", () => {
    const { env, c1, c2 } = oldRun();
    followup(env.run, "Change the title of the page");
    const cur = loadState(env.run).cycleDir;
    expect(oldInputs(env.run, cur)).toEqual({
      context: join(c1, "context.md"), spec: join(c1, "gate", "SPEC.md"), plan: join(c1, "exec", "plan.md"), findings: null, laws: null,
    });
    expect(oldInputs(env.run, c1)).toBeNull();
    expect(oldInputs(env.run, c2)).not.toBeNull();
  });

  test("forge runs gives an old run oldFlow true, and leaves the field out of a run of this flow", () => {
    const { env } = oldRun();
    expect(runs().find((r) => r.dir === env.run.dir)?.oldFlow).toBe(true);
    const fresh = setup();
    const entry = runs().find((r) => r.dir === fresh.run.dir);
    expect(entry).toBeDefined();
    expect("oldFlow" in entry!).toBe(false);
  });

  test("a run of this flow still starts route for a follow-up", () => {
    const env = setup();
    add(env.run, "node_add", "a");
    const r = followup(env.run, "Fix the typo");
    expect(r.route).toBe("route-1");
    expect(r.driver).toBeUndefined();
    expect(loadState(env.run).legacy).toBe(false);
    expect(status(env.run).oldFlow).toBe(false);
  });
});
