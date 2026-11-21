import { existsSync, readdirSync, readFileSync, rmSync } from "node:fs";
import { basename, join } from "node:path";
import { appendEvent, cycleDirs, loadState, readLines, Refused, type Run } from "./append";
import { replay, running, type Event } from "./events";
import { approverVerdicts, confirmRepos, gateOwner } from "./gate";
import { unregister } from "./registry";
import { dirtyWorktrees, removeWorktrees, runMeta, runOptions } from "./repos";
import { projectCoord } from "./config";
import { closeTerminal, hc, isLive, launch, launchProgram, nodeSpawnId, spawnInfo, terminalName, type Launched } from "./spawn";

const PHASE_COORD: Record<string, string> = { grill: "grill-coord", verify: "verify-coord", exec: "exec-coord" };

/** The coordinator role of a phase. A run started "with me" grills with the user (grill-me-coord). */
export function phaseCoord(run: Run, phase: string): string | undefined {
  if (phase === "grill" && grillMode(run) === "me") return "grill-me-coord";
  return PHASE_COORD[phase];
}

/** The grill mode of the current cycle: the --grill of the follow-up that opened it, else the run's own. */
export function grillMode(run: Run): "auto" | "me" {
  const { cycleDir } = loadState(run);
  const id = events(cycleDir)[0]?.data?.followup;
  if (id !== undefined) {
    const fu = cycleDirs(run).flatMap(events).find((e) => e.kind === "followup" && String(e.data?.id) === String(id));
    const g = fu?.data?.grill;
    if (g === "me" || g === "auto") return g;
  }
  return runOptions(run).grill;
}

/**
 * A follow-up from the user (no FORGE_NODE) needs a clean tree: a new cycle's agents would build on top of
 * edits made by hand in the chat. A coordinator's own follow-up runs mid-cycle, where changes are expected.
 */
export function assertClean(run: Run) {
  if (process.env.FORGE_NODE) return;
  const dirty = dirtyWorktrees(run);
  if (dirty.length) throw new Refused(`commit or stash first, so the next cycle starts clean: ${dirty.map((d) => `${d.path} (${d.files.join(", ")}${d.files.length === 5 ? ", …" : ""})`).join("; ")}`);
}

function events(cycleDir: string): Event[] {
  return readLines(join(cycleDir, "events.jsonl")).map((l) => JSON.parse(l));
}

/** Coordinators and classifiers started in the current cycle, oldest first. */
export function coordinators(run: Run) {
  const { cycleDir } = loadState(run);
  return events(cycleDir).filter((e) => e.kind === "coord_start").map((e) => ({ role: String(e.data!.role), id: String(e.data!.id), cycleDir }));
}

/**
 * The coordinator still running the current phase. One whose phase has ended (its terminal can stay
 * open and idle after it stops) does not count, so at the gate or after done a classifier starts.
 */
export function liveCoordinator(run: Run, exceptId = process.env.FORGE_NODE) {
  const { state } = loadState(run);
  const role = phaseCoord(run, state.phase);
  if (!role) return undefined;
  return coordinators(run).reverse().find((c) => c.id !== exceptId && c.role === role && isLive(spawnInfo(c.cycleDir, c.id)?.terminal ?? ""));
}

const BOOT = "BOOT. Run `forge reconcile`, then `forge status`, then follow your protocol from the step that matches the state.";

/** Start the coordinator for the current phase, or a classifier. Not a node: no cap, no barrier. */
export function startCoordinator(run: Run, role?: string, task = BOOT): Launched & { role: string; id: string } {
  const { state, cycleDir } = loadState(run);
  const r = role ?? phaseCoord(run, state.phase);
  if (!r) throw new Refused(`no coordinator for phase ${state.phase}: at the gate use forge approve or forge followup`);
  if (r !== "classifier" && phaseCoord(run, state.phase) !== r) throw new Refused(`${r} does not run phase ${state.phase}`);
  if (state.paused) throw new Refused("the run is paused");
  const n = coordinators(run).filter((c) => c.role === r).length;
  const id = `${r}-${n + 1}`;
  appendEvent(run, { kind: "coord_start", data: { role: r, id } });
  const name = terminalName(run.ticket, state.cycle, r.replace("-coord", "c"), n + 1);
  // The verify phase runs as a program (forge drive) when the repo says so (forge config coord program).
  if (r === "verify-coord" && projectCoord(run.main) === "program") {
    const p = launchProgram(run, { role: r, id, name, cycleDir, label: `${run.ticket}/${state.cycle}/${id}`, argv: ["drive"] });
    return { ...p, role: r, id };
  }
  const l = launch(run, { role: r, id, name, phase: state.phase, cycle: state.cycle, cycleDir, task, label: `${run.ticket}/${state.cycle}/${id}` });
  return { ...l, role: r, id };
}

/** True when a spec-fix node was added after the last node_done of the approver node: its verdict is about an older spec. */
function specAddedAfter(cycleDir: string, approver: string): boolean {
  const ev = readLines(join(cycleDir, "events.jsonl")).map((l) => JSON.parse(l) as Event);
  let end = -1;
  ev.forEach((e, i) => {
    if (e.kind === "node_done" && e.node === approver) end = i;
  });
  return ev.some((e, i) => i > end && e.kind === "node_add" && e.data?.role === "spec-fix");
}

/**
 * The gate: approve the spec, then start the exec coordinator. by "agent" (forge approve from an agent's shell)
 * passes only when the gate is the agent's now (gateOwner) and the newest approver node of the cycle is done
 * with VERDICT: APPROVE. The event records who approved. A user approval confirms the repos an agent added.
 */
export function approve(run: Run, by: "user" | "agent" = "user") {
  if (by === "agent") {
    const g = gateOwner(run);
    if (g.owner !== "agent") throw new Refused(`forge approve is the user's decision here: ${g.why ?? "this run's gate option is me"}`);
    const { state, cycleDir } = loadState(run);
    const verdicts = approverVerdicts(cycleDir);
    const last = verdicts[verdicts.length - 1];
    const node = last ? state.nodes.get(last.node) : undefined;
    if (!last || last.verdict !== "APPROVE" || node?.role !== "approver" || node.status !== "done")
      throw new Refused("an agent approval needs a done approver node whose output starts with VERDICT: APPROVE");
    if (specAddedAfter(cycleDir, last.node)) throw new Refused("the spec changed after the approver's verdict: run the approver again");
  }
  appendEvent(run, { kind: "approved", data: { by } });
  if (by === "user") confirmRepos(run);
  return startCoordinator(run);
}

/**
 * The user's decision on a blocked node: retry it (a fresh generation, a new count) or skip it (counts as done).
 * The live coordinator is told; with none running the phase, one starts and finds the node from the state.
 */
export function decide(run: Run, node: string, how: "retry" | "skip") {
  appendEvent(run, { kind: how === "retry" ? "node_retry" : "node_skip", node });
  const live = liveCoordinator(run, undefined);
  const note = how === "retry"
    ? `forge: the user unblocked ${node}. Spawn it again with a changed approach; its failure count starts over.`
    : `forge: the user skipped ${node}. It counts as done. Go on without its output; say so in your log and in the phase result.`;
  if (live) {
    hc(["send", spawnInfo(live.cycleDir, live.id)!.terminal, note]);
    return { node, how, sentTo: live.id };
  }
  const c = startCoordinator(run, undefined, `${BOOT}\n\n${note}`);
  return { node, how, coordinator: c.id };
}

/**
 * A follow-up: QA bug, request, gate comment, PR review. A live coordinator gets it with hc send and
 * handles it at its next phase boundary. With no live coordinator, a classifier starts.
 */
export function followup(run: Run, text: string, source = "user", grill?: string) {
  if (grill !== undefined && grill !== "me" && grill !== "auto") throw new Refused(`--grill must be auto or me, not "${grill}"`);
  const { event } = appendEvent(run, { kind: "followup", data: { text, source, ...(grill ? { grill } : {}) } });
  const id = String(event.data!.id);
  const live = liveCoordinator(run, undefined);
  if (live) {
    const terminal = spawnInfo(live.cycleDir, live.id)!.terminal;
    hc(["send", terminal, `forge followup ${id} (${source}): ${text}\nHandle it at your next phase boundary, as your protocol says.`]);
    return { id, sentTo: live.id };
  }
  const c = startCoordinator(run, "classifier", `Classify forge follow-up ${id} (${source}): ${text}\n\nRun \`forge reconcile\` and \`forge status\` first.`);
  return { id, classifier: c.id };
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
 * A cycle keeps it while one of its terminals is live: the coordinator that opens the next cycle is closed only at
 * the next coordinator's boot, so its cycle is cleaned when the cycle after that opens. A cycle with a blocked or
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
 * At coordinator boot: a running node whose agent is gone fails with "agent lost", so it can retry.
 * Coordinators of this run other than the caller are closed (their screens are saved first).
 */
export function reconcile(run: Run, self = process.env.FORGE_NODE) {
  // Close old coordinators first: their node agents are their hc children and end with them.
  const closed: string[] = [];
  for (const dir of cycleDirs(run)) {
    for (const e of events(dir).filter((x) => x.kind === "coord_start")) {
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

/** Follow-ups of all cycles, each marked handled when a later event points at it with data.followup. */
export function followups(run: Run) {
  const all = cycleDirs(run).flatMap(events);
  const handled = new Set(all.map((e) => e.data?.followup).filter(Boolean).map(String));
  return all.filter((e) => e.kind === "followup").map((e) => ({ id: String(e.data!.id), source: String(e.data!.source ?? "user"), text: String(e.data!.text), handled: handled.has(String(e.data!.id)) }));
}

/** The newest spec files: the draft from grill, the gate copy, the last approved one, and the newest exec plan. */
export function specs(run: Run) {
  const dirs = cycleDirs(run).reverse();
  const find = (rel: string, ok: (d: string) => boolean = () => true) => {
    const d = dirs.find((x) => existsSync(join(x, rel)) && ok(x));
    return d ? join(d, rel) : null;
  };
  return {
    draft: find("grill/SPEC.draft.md"),
    gate: find("gate/SPEC.md"),
    approved: find("gate/SPEC.md", (d) => events(d).some((e) => e.kind === "approved")),
    plan: find("exec/plan.md"),
  };
}
