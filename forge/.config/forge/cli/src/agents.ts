import { existsSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { basename, join } from "node:path";
import { appendEvent, appendLegacyFollowup, cycleDirs, cycleEvents, isLegacyDir, loadState, readLines, Refused, type Run } from "./append";
import { replay, running } from "./events";
import { unregister } from "./registry";
import { dirtyWorktrees, removeWorktrees, runMeta, runOptions } from "./repos";
import { closeTerminal, hc, isLive, launch, launchProgram, nodeSpawnId, spawnInfo, terminalName, type Launched } from "./spawn";
import { routeTask } from "./write";

/**
 * The grill mode of the current cycle. A cycle that a follow-up opened runs in its --grill, and auto when the
 * follow-up has none. The first cycle of a run uses the run's own mode.
 */
export function grillMode(run: Run): "auto" | "me" {
  const { cycleDir } = loadState(run);
  const id = cycleEvents(cycleDir)[0]?.data?.followup;
  if (id === undefined) return runOptions(run).grill;
  const fu = cycleDirs(run).flatMap(cycleEvents).find((e) => e.kind === "followup" && String(e.data?.id) === String(id));
  return fu?.data?.grill === "me" ? "me" : "auto";
}

/**
 * A follow-up from the user (no FORGE_NODE) needs a clean tree: a new cycle's agents would build on top of
 * edits made by hand in the chat. An agent's own follow-up runs mid-cycle, where changes are expected.
 */
export function assertClean(run: Run) {
  if (process.env.FORGE_NODE) return;
  const dirty = dirtyWorktrees(run);
  if (dirty.length) throw new Refused(`commit or stash first, so the next cycle starts clean: ${dirty.map((d) => `${d.path} (${d.files.join(", ")}${d.files.length === 5 ? ", …" : ""})`).join("; ")}`);
}

/** The drivers and route agents started in the current cycle, oldest first. */
export function coordinators(run: Run) {
  const { cycleDir } = loadState(run);
  return cycleEvents(cycleDir).filter((e) => e.kind === "coord_start").map((e) => ({ role: String(e.data!.role), id: String(e.data!.id), cycleDir }));
}

/**
 * The driver (forge drive) that runs the current cycle, when its terminal is live. A run that is done has none:
 * its driver's terminal can stay open and idle after it stops, so a follow-up then starts route.
 */
export function liveDriver(run: Run) {
  const { state } = loadState(run);
  if (state.phase === "done") return undefined;
  return coordinators(run).reverse().find((c) => c.role === "drive" && isLive(spawnInfo(c.cycleDir, c.id)?.terminal ?? ""));
}

/** Start the driver of the current cycle: a program (forge drive) that runs every phase. Not a node: no cap, no barrier. */
export function startCoordinator(run: Run): Launched & { role: string; id: string } {
  const { state, cycleDir } = loadState(run);
  if (state.phase === "done") throw new Refused("the run is done: a follow-up opens a new cycle");
  if (state.paused) throw new Refused("the run is paused");
  const live = liveDriver(run);
  if (live) throw new Refused(`a driver already runs: ${live.id}`);
  const n = coordinators(run).filter((c) => c.role === "drive").length;
  const id = `drive-${n + 1}`;
  appendEvent(run, { kind: "coord_start", data: { role: "drive", id } });
  const name = terminalName(run.ticket, state.cycle, "drive", n + 1);
  const p = launchProgram(run, { role: "drive", id, name, cycleDir, label: `${run.ticket}/${state.cycle}/${id}`, argv: ["drive"] });
  return { ...p, role: "drive", id };
}

/**
 * Start the route agent for one follow-up. It decides whether the follow-up opens a grill cycle or an exec
 * cycle, opens it, and then runs forge coord to start the driver. Not a node: no cap, no barrier.
 */
export function startRoute(run: Run, followupId: string): Launched & { role: string; id: string } {
  const fu = followups(run).find((f) => f.id === followupId);
  if (!fu) throw new Refused(`no follow-up ${followupId} in this run`);
  const { state, cycleDir } = loadState(run);
  if (state.paused) throw new Refused("the run is paused");
  const n = coordinators(run).filter((c) => c.role === "route").length;
  const id = `route-${n + 1}`;
  appendEvent(run, { kind: "coord_start", data: { role: "route", id, followupId } });
  const name = terminalName(run.ticket, state.cycle, "route", n + 1);
  const l = launch(run, {
    role: "route", id, name, phase: state.phase, cycle: state.cycle, cycleDir,
    task: routeTask({ followupId, text: fu.text, source: fu.source, specPath: specs(run).spec, outputPath: join(cycleDir, `route-${followupId}.md`) }), label: `${run.ticket}/${state.cycle}/${id}`,
  });
  return { ...l, role: "route", id };
}

/**
 * The user's decision on a blocked node: retry it (a fresh generation, a new count) or skip it (counts as done).
 * The event is enough for a live driver, which reads the state at its next round. With no live driver, one starts.
 */
export function decide(run: Run, node: string, how: "retry" | "skip") {
  appendEvent(run, { kind: how === "retry" ? "node_retry" : "node_skip", node });
  const live = liveDriver(run);
  if (live) return { node, how, driver: live.id };
  if (loadState(run).state.phase === "done") return { node, how, driver: null };
  const c = startCoordinator(run);
  return { node, how, driver: c.id };
}

/**
 * A follow-up: QA bug, request, PR review, or a note. The event goes to the queue. A live driver handles it at
 * its next phase boundary. With no live driver (or when the run is done), route starts for it.
 */
export function followup(run: Run, text: string, source = "user", grill?: string) {
  if (grill !== undefined && grill !== "me" && grill !== "auto") throw new Refused(`--grill must be auto or me, not "${grill}"`);
  if (loadState(run).legacy) {
    // On an old run the follow-up opens a new grill cycle, and the driver runs it: no route agent. An agent of the
    // old flow that still runs would mix with that cycle, so it must be closed first.
    const live = cycleDirs(run).filter(isLegacyDir).flatMap((d) => spawnTerminals(join(d, ".spawn"))).find((t) => isLive(t));
    if (live !== undefined) throw new Refused(`an agent of the old flow still runs in this run (${live}): close it first`);
    const { event } = appendLegacyFollowup(run, { text, source, ...(grill ? { grill } : {}) });
    return { id: String(event.data!.id), driver: startCoordinator(run).id };
  }
  const { event } = appendEvent(run, { kind: "followup", data: { text, source, ...(grill ? { grill } : {}) } });
  const id = String(event.data!.id);
  const live = liveDriver(run);
  if (live) return { id, driver: live.id };
  const r = startRoute(run, id);
  return { id, route: r.id };
}

/** The terminals of the agents a cycle started, from its .spawn/<id>.json files. */
function spawnTerminals(spawnDir: string): string[] {
  if (!existsSync(spawnDir)) return [];
  const out: string[] = [];
  for (const f of readdirSync(spawnDir).filter((n) => n.endsWith(".json") && !/-(settings|mcp)\.json$/.test(n))) {
    try {
      const terminal = JSON.parse(readFileSync(join(spawnDir, f), "utf8")).terminal;
      if (typeof terminal === "string") out.push(terminal);
    } catch {
      continue;
    }
  }
  return out;
}

/**
 * Delete the .spawn folder (prompts, settings, saved screens: debug files) of every cycle before the current one.
 * A cycle keeps it while one of its terminals is live: the driver that opens the next cycle is closed only at
 * the next driver's start, so its cycle is cleaned when the cycle after that opens. A cycle with a blocked or
 * skipped node keeps it too, so the user can still see what went wrong. Returns the cleaned cycle folders.
 */
export function cleanSpawn(run: Run): string[] {
  const cleaned: string[] = [];
  for (const dir of cycleDirs(run).slice(0, -1)) {
    const spawnDir = join(dir, ".spawn");
    if (!existsSync(spawnDir)) continue;
    let state: ReturnType<typeof replay>;
    try {
      state = replay(readLines(join(dir, "events.jsonl")));
    } catch {
      continue; // a cycle whose log does not replay keeps its debug files; the later cycles are still cleaned
    }
    if ([...state.nodes.values()].some((n) => n.blocked || n.skipped)) continue;
    if (spawnTerminals(spawnDir).some(isLive)) continue;
    rmSync(spawnDir, { recursive: true, force: true });
    cleaned.push(basename(dir));
  }
  return cleaned;
}

/**
 * Remove a run: end its agents and its chat, remove the worktrees forge made (branches stay; a worktree with
 * changes not committed is skipped), take the run off the list, and delete its forge folder
 * (.forge/tickets/<ticket>: context, specs, history, refs). A removed run cannot be brought back.
 * keepWorktrees: a start that failed, so the worktree the start ran in stays as it is.
 */
export function removeRun(run: Run, keepWorktrees = false) {
  const killed: string[] = [];
  const kill = (terminal: unknown) => {
    if (typeof terminal === "string" && !killed.includes(terminal) && isLive(terminal) && hc(["kill", terminal]).code === 0) killed.push(terminal);
  };
  for (const dir of cycleDirs(run)) spawnTerminals(join(dir, ".spawn")).forEach(kill);
  let worktrees: ReturnType<typeof removeWorktrees> = { removed: [], skipped: [] };
  try {
    kill(runMeta(run).chat?.terminal);
    if (!keepWorktrees) worktrees = removeWorktrees(run);
  } catch {
    // no run.json: nothing more to end or remove
  }
  rmSync(run.dir, { recursive: true, force: true }); // first: when the delete fails, the run stays listed
  unregister(run.dir);
  return { removed: run.dir, killed, worktrees };
}

/**
 * At driver start: a running node whose agent is gone fails with "agent lost", so it can retry.
 * Coordinators of this run other than the caller are closed (their screens are saved first).
 */
export function reconcile(run: Run, self = process.env.FORGE_NODE) {
  // Close old drivers and route agents first: their node agents are their hc children and end with them.
  const closed: string[] = [];
  for (const dir of cycleDirs(run)) {
    for (const e of cycleEvents(dir).filter((x) => x.kind === "coord_start")) {
      const id = String(e.data!.id);
      if (id !== self && closeTerminal(dir, id)) closed.push(`${basename(dir)}/${id}`);
    }
  }
  const { state, cycleDir } = loadState(run);
  const lost: string[] = [];
  for (const n of running(state)) {
    const info = spawnInfo(cycleDir, nodeSpawnId(n.id, n.gen));
    if (info && isLive(info.terminal)) continue;
    appendEvent(run, { kind: "node_fail", node: n.id, data: { sig: "agent lost" } });
    lost.push(n.id);
  }
  return { lost, closed };
}

/**
 * At the first round of a driver in a cycle: the earlier drivers of the run and the route agents whose follow-up is
 * handled (a cycle_open names it) are closed, in every cycle, except the caller. A coordinator started before the caller
 * is earlier; when the caller is not in the log, every other one is a candidate. A route whose follow-up is not handled
 * yet stays open. Each screen is saved first (closeTerminal). Returns the closed `<cycle>/<id>`.
 */
export function closeEarlierCoordinators(run: Run, self: string): string[] {
  const { cycleDir: current } = loadState(run);
  const events = cycleDirs(run).flatMap((dir) => cycleEvents(dir).map((x) => ({ dir, ...x })));
  const handled = new Set(events.filter((x) => x.kind === "cycle_open" && x.data?.followup !== undefined).map((x) => String(x.data!.followup)));
  const all = events.filter((x) => x.kind === "coord_start")
    .map((x) => ({ dir: x.dir, id: String(x.data!.id), role: String(x.data!.role), followupId: String(x.data?.followupId ?? "") }));
  const own = all.findIndex((c) => c.dir === current && c.id === self);
  const earlier = own < 0 ? all : all.slice(0, own);
  const closed: string[] = [];
  for (const c of earlier) {
    if (c.role === "route" && !handled.has(c.followupId)) continue;
    if (c.role !== "route" && c.role !== "drive") continue;
    if (closeTerminal(c.dir, c.id)) closed.push(`${basename(c.dir)}/${c.id}`);
  }
  return closed;
}

/** Follow-ups of all cycles, each marked handled when a later event points at it with data.followup. */
export function followups(run: Run) {
  const all = cycleDirs(run).flatMap(cycleEvents);
  const handled = new Set(all.map((e) => e.data?.followup).filter(Boolean).map(String));
  return all.filter((e) => e.kind === "followup").map((e) => ({ id: String(e.data!.id), source: String(e.data!.source ?? "user"), text: String(e.data!.text), handled: handled.has(String(e.data!.id)) }));
}

/** The newest folder (of the given list, newest first) that holds rel. */
const newest = (dirs: string[], rel: string) => dirs.find((d) => existsSync(join(d, rel))) ?? null;

/**
 * The spec of an old run: gate/SPEC.md of the newest old cycle with an approved event, else the newest
 * gate/SPEC.md, else the newest grill/SPEC.draft.md. Null when no old cycle has one.
 */
function oldSpec(old: string[]): string | null {
  const approved = old.find((d) => existsSync(join(d, "gate", "SPEC.md")) && cycleEvents(d).some((e) => (e as { kind: string }).kind === "approved"));
  if (approved) return join(approved, "gate", "SPEC.md");
  const gate = newest(old, "gate/SPEC.md");
  if (gate) return join(gate, "gate", "SPEC.md");
  const draft = newest(old, "grill/SPEC.draft.md");
  return draft ? join(draft, "grill", "SPEC.draft.md") : null;
}

/**
 * The newest files of each kind: the spec, the laws, the plan, and the report. Laws and report come only from
 * cycles of this flow. The spec and the plan fall back to the old run's files when no cycle of this flow has them.
 */
export function specs(run: Run) {
  const dirs = cycleDirs(run).reverse();
  const current = dirs.filter((d) => !isLegacyDir(d));
  const old = dirs.filter((d) => isLegacyDir(d));
  const find = (rel: string) => {
    const d = newest(current, rel);
    return d ? join(d, rel) : null;
  };
  const planFallback = newest(old, "exec/plan.md");
  return {
    spec: find("grill/SPEC.md") ?? oldSpec(old),
    laws: find("verify/laws.md"),
    plan: find("exec/plan.md") ?? (planFallback ? join(planFallback, "exec", "plan.md") : null),
    report: find("report.md"),
  };
}

/**
 * The inputs of a grill of a follow-up cycle (any cycle after the first): the newest earlier laws.md, and, for the
 * first grill of a cycle that follows an old cycle, the first cycle's context.md, the newest old spec, the newest old
 * plan, and, when no old cycle has a spec, the grill folder of the newest old cycle. Null for the first cycle.
 */
export function oldInputs(run: Run, cycleDir: string): { context: string | null; spec: string | null; plan: string | null; findings: string | null; laws: string | null } | null {
  const dirs = cycleDirs(run);
  const i = dirs.indexOf(cycleDir);
  if (i < 1) return null;
  const earlier = dirs.slice(0, i).reverse();
  const lawsDir = newest(earlier.filter((d) => !isLegacyDir(d)), "verify/laws.md");
  const laws = lawsDir ? join(lawsDir, "verify", "laws.md") : null;
  if (!isLegacyDir(dirs[i - 1])) return { context: null, spec: null, plan: null, findings: null, laws };
  const old = earlier.filter(isLegacyDir);
  const first = join(dirs[0], "context.md");
  const spec = oldSpec(old);
  const planDir = newest(old, "exec/plan.md");
  const findings = spec === null && old.length && existsSync(join(old[0], "grill")) ? join(old[0], "grill") : null;
  return {
    context: existsSync(first) ? first : null,
    spec,
    plan: planDir ? join(planDir, "exec", "plan.md") : null,
    findings,
    laws,
  };
}
