// Pure graph code for the forge mod: no herdr imports, so `bun test` can load it.
//
// A graph is { nodes: Map<id, node>, edges: [{ from, to, arrow }] }, the shape layout.js takes.
// A node is { id, label, sub, status, details, path }.

const PATH = /([\w./~-]+\.[A-Za-z0-9]+):(\d+)/;

/** The ```ts blocks of a spec, each with a title: the line just above it, else the nearest heading. */
export function tsBlocks(markdown) {
  const out = [];
  const lines = markdown.split("\n");
  let heading = "", above = "", code = null;
  for (const line of lines) {
    if (code) {
      if (/^```\s*$/.test(line)) {
        const full = plain(above) || plain(heading) || `Graph ${out.length + 1}`;
        out.push({ title: full.replace(/\s*\([^)]*\)/g, "").trim().slice(0, 40) || full.slice(0, 40), full, code: code.join("\n") });
        code = null;
        above = "";
      } else code.push(line);
      continue;
    }
    if (/^```ts\s*$/.test(line)) {
      code = [];
      continue;
    }
    const h = /^#{1,6}\s+(.*)$/.exec(line);
    if (h) {
      heading = h[1];
      above = "";
    } else if (line.trim()) above = line;
  }
  return out;
}

// A title without heading marks, numbering, bold, or a trailing colon. Tabs drop "(…)" parts; the tooltip keeps them.
const plain = (s) => s.replace(/^#+\s*/, "").replace(/^\d+\.\s*/, "").replace(/\*\*/g, "").replace(/[:*`]+$/g, "").trim();

/**
 * The call-graph format: a line starting with → is a node, and its parent is the nearest node above
 * with less indent. Lines at the smallest indent are roots. Other indented lines are details of the
 * node above. `// comments` are dropped. Two or more spaces split a label from its second line.
 */
export function parseTsGraph(code) {
  const nodes = new Map();
  const edges = [];
  const raw = code.split("\n").map((l) => l.replace(/(^|\s)\/\/\s.*$/, "").replace(/\s+$/, "")).filter((l) => l.trim());
  if (!raw.length) return { nodes, edges };
  const indentOf = (l) => l.length - l.trimStart().length;
  const base = Math.min(...raw.map(indentOf));
  const stack = [];
  for (const line of raw) {
    const indent = indentOf(line);
    const text = line.trim();
    const isNode = text.startsWith("→") || indent === base;
    if (!isNode) {
      const owner = [...stack].reverse().find((s) => s.indent < indent);
      if (owner) {
        const n = nodes.get(owner.id);
        n.details.push(text);
        n.path ??= PATH.exec(text)?.[0] ?? null;
      }
      continue;
    }
    while (stack.length && stack[stack.length - 1].indent >= indent) stack.pop();
    const body = text.replace(/^→\s*/, "");
    const [label, ...rest] = body.split(/\s{2,}/);
    const id = `n${nodes.size}`;
    nodes.set(id, { id, label: label.trim(), sub: rest.join("  ").trim(), status: null, details: [], path: PATH.exec(body)?.[0] ?? null });
    if (stack.length) edges.push({ from: stack[stack.length - 1].id, to: id, arrow: true });
    stack.push({ indent, id });
  }
  return { nodes, edges };
}

export const PHASES = ["grill", "verify", "exec", "done"];

// The step of `forge status` (step), in words for the run window.
const STEP_NAME = {
  SETUP: "setting up", GRILLING: "grilling", ANSWERS: "finding answers", RECAP: "writing the recap",
  LAWS: "writing laws", PROOFS: "proving laws", BRIEF: "writing briefs", CODE: "coding",
  CHECK: "checking", COMMIT: "committing", DONE: "done", STOPPED: "stopped", OLD: "old flow",
};

/** The state line of an old-flow run: what to do next, and the phase the old cycle stopped in when it did not finish. */
export function oldFlowLine(st) {
  const phase = st.oldPhase;
  return `Old flow: send a follow-up to continue${phase && phase !== "done" ? `, stopped in ${phase}` : ""}`;
}

/** The words for a step of `forge status`, or "" when there is no known step. */
export function stepName(step) {
  return STEP_NAME[step] ?? "";
}

function groupStatus(list) {
  if (list.some((n) => n.blocked)) return "blocked";
  if (list.some((n) => n.status === "running")) return "running";
  if (list.some((n) => n.status === "failed")) return "failed";
  if (list.length && list.every((n) => n.status === "done")) return "done";
  return "pending";
}

/**
 * The run as a graph, from `forge status`: the phases as a chain, each node under its phase, and exec nodes
 * under their wave when they have one (waves chain in order, as forge runs them). The current phase says its step.
 */
export function runGraph(st) {
  const nodes = new Map();
  const edges = [];
  const cur = PHASES.indexOf(st.phase);
  const shown = PHASES.filter((p) => p !== "done" || st.phase === "done");
  shown.forEach((p, i) => {
    const k = PHASES.indexOf(p);
    // An old-flow run did not run these phases: its boxes are never done.
    const status = st.oldFlow === true ? "pending" : k < cur || st.phase === "done" ? "done" : k === cur ? "running" : "pending";
    const sub = p === st.phase ? stepName(st.step) : "";
    nodes.set(`phase:${p}`, { id: `phase:${p}`, label: p, sub, status, details: [], path: null, kind: "phase" });
    if (i) edges.push({ from: `phase:${shown[i - 1]}`, to: `phase:${p}`, arrow: true });
  });
  const waves = new Map();
  for (const n of st.nodes ?? []) {
    if (n.phase === "exec" && n.wave !== undefined) {
      if (!waves.has(n.wave)) waves.set(n.wave, []);
      waves.get(n.wave).push(n);
    }
  }
  const order = [...waves.keys()].sort((a, b) => a - b);
  order.forEach((w, i) => {
    const id = `wave:${w}`;
    nodes.set(id, { id, label: `wave ${w}`, sub: "", status: groupStatus(waves.get(w)), details: [], path: null, kind: "wave" });
    edges.push({ from: i ? `wave:${order[i - 1]}` : "phase:exec", to: id, arrow: true });
  });
  for (const n of st.nodes ?? []) {
    const id = `node:${n.id}`;
    nodes.set(id, {
      // A node blocked by the retry cap waits for the user (Retry or Skip); a skipped one says so.
      id, label: n.gen > 0 ? `${n.id} · g${n.gen}` : n.id,
      sub: n.blocked ? `blocked after ${n.fails} failures` : n.skipped ? `${n.role ?? ""} · skipped` : n.role ?? "",
      status: n.blocked ? "blocked" : n.status,
      details: n.files?.length ? [`files: ${n.files.join(", ")}`] : [], path: null, kind: "node", node: n,
    });
    const parent = n.phase === "exec" && n.wave !== undefined ? `wave:${n.wave}` : `phase:${n.phase}`;
    if (nodes.has(parent)) edges.push({ from: parent, to: id, arrow: true });
  }
  return { nodes, edges };
}

// Why a later cycle opened, as a short arc label and an arc kind (it picks the arc's colour).
function arcKind(c) {
  if (String(c.slug ?? "").startsWith("cex")) return ["counterexample", "cex"];
  const src = c.followup?.source;
  if (src === "qa" || src === "pr") return [`${src.toUpperCase()} follow-up`, "followup"];
  if (src) return ["follow-up", "followup"];
  return ["reopened", "other"];
}

/**
 * The whole run as one graph: the phases once; every cycle's nodes under their phase (a later cycle adds
 * nodes and never replaces them); and for each later cycle a back-arc from what caused it to the phase it
 * restarted at, labelled with why. Older cycles' nodes are marked old (drawn dimmed), and clicking one reads
 * its output from its own cycle folder. hist is `forge history`; onlyCurrent shows one cycle.
 */
export function historyGraph(st, hist, { onlyCurrent = false } = {}) {
  // An old-flow run shows only its old-flow cycle boxes, as the stage graph does.
  if (st.oldFlow === true) return stageGraph(st, hist, { onlyCurrent });
  const g = runGraph(st);
  if (onlyCurrent || !Array.isArray(hist) || hist.length < 2) return g;
  const idOf = (cycle, node) => (cycle === st.cycle ? `node:${node}` : `c${cycle}:node:${node}`);
  for (const c of hist) {
    // An old-flow cycle adds no nodes to the graph.
    if (c.cycle === st.cycle || c.legacy) continue;
    const waves = [...new Set(c.nodes.filter((n) => n.phase === "exec" && n.wave !== undefined).map((n) => n.wave))].sort((x, y) => x - y);
    waves.forEach((w, i) => {
      const id = `c${c.cycle}:wave:${w}`;
      g.nodes.set(id, { id, label: `wave ${w} · c${c.cycle}`, sub: "", status: groupStatus(c.nodes.filter((n) => n.wave === w)), details: [], path: null, kind: "wave", old: true });
      g.edges.push({ from: i ? `c${c.cycle}:wave:${waves[i - 1]}` : "phase:exec", to: id, arrow: true });
    });
    for (const n of c.nodes) {
      const id = idOf(c.cycle, n.id);
      g.nodes.set(id, {
        id, label: `${n.id}${n.gen > 0 ? ` · g${n.gen}` : ""} · c${c.cycle}`,
        sub: n.blocked ? `blocked after ${n.fails} failures` : n.skipped ? `${n.role ?? ""} · skipped` : n.role ?? "",
        status: n.blocked ? "blocked" : n.status, details: n.files?.length ? [`files: ${n.files.join(", ")}`] : [], path: null,
        kind: "node", node: { ...n, cycleDir: c.dir }, old: true, cycle: c.cycle,
      });
      const parent = n.phase === "exec" && n.wave !== undefined ? `c${c.cycle}:wave:${n.wave}` : `phase:${n.phase}`;
      if (g.nodes.has(parent)) g.edges.push({ from: parent, to: id, arrow: true });
    }
  }
  // One back-arc per later cycle, from the node that caused it (when forge recorded one) else the phase the earlier cycle was in.
  hist.forEach((c, i) => {
    if (!i) return;
    const prev = hist[i - 1];
    const node = c.from?.node ?? null;
    const from = node && g.nodes.has(idOf(prev.cycle, node)) ? idOf(prev.cycle, node) : `phase:${c.from?.phase ?? prev.phase}`;
    const to = `phase:${c.start ?? "grill"}`;
    if (!g.nodes.has(from) || !g.nodes.has(to)) return;
    const [word, kind] = arcKind(c);
    g.edges.push({ from, to, arrow: true, arc: kind, label: `cycle ${c.cycle}: ${word}`, reason: c.followup?.text ?? c.reason ?? "", cycle: c.cycle });
  });
  return g;
}

// ---------------------------------------------------------------- stage summary

const STAGE_NAME = { grill: "Grill", verify: "Verify", exec: "Exec", done: "Done" };
const count = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

// What an old-flow cycle's box says: its slug, the phase it reached (as given when the name is unknown), its node count.
const legacySub = (c) => [c.slug ?? "", `reached ${STAGE_NAME[c.phase] ?? c.phase ?? "?"}`, count((c.nodes ?? []).length, "node")].filter(Boolean).join(" · ");
// The click text of an old-flow cycle's box.
const LEGACY_NOTE = "This cycle ran on the old flow. Its agents and outputs stay in its cycle folder. Send a follow-up to continue the run.";

// Every cycle with its nodes. The current cycle's phase and nodes come from `forge status` (fresher). An old-flow
// cycle keeps its history entry: `forge status` gives it no nodes.
function cyclesOf(st, hist) {
  const cur = { cycle: st.cycle ?? 1, dir: null, start: "grill", slug: null, reason: null, from: null, followup: null, phase: st.phase, nodes: st.nodes ?? [], legacy: st.oldFlow === true };
  if (!Array.isArray(hist) || !hist.length) return [cur];
  return hist.map((c) => (c.cycle === cur.cycle && !c.legacy ? { ...c, phase: st.phase, nodes: st.nodes ?? c.nodes } : c));
}

// One cycle's stages in order: [{ key, phase, label, nodes, future }]. A cycle runs from its start phase. The
// current cycle also shows the phases still ahead of it (up to exec, or done when the run is done).
function stagesOf(c, isCurrent, stPhase) {
  const from = Math.max(0, PHASES.indexOf(c.start ?? "grill"));
  const reached = PHASES.indexOf(c.phase);
  const last = isCurrent ? PHASES.indexOf(stPhase === "done" ? "done" : "exec") : reached;
  const out = [];
  for (let i = from; i <= last; i++) {
    const p = PHASES[i];
    out.push({ key: p, phase: p, label: `Cycle ${c.cycle} · ${STAGE_NAME[p]}`, nodes: c.nodes.filter((n) => n.phase === p), future: i > reached });
  }
  return out;
}

// A stage box's second line: what happened in it, in counts. Node ids are the ones in the run's flow.
function stageSub(s) {
  const ids = s.nodes.map((n) => n.id);
  if (s.phase === "grill") {
    const rounds = Math.max(0, ...ids.map((id) => Number(/^(?:grill|find)-r(\d+)$/.exec(id)?.[1] ?? 0)));
    return [rounds ? count(rounds, "round") : "", s.nodes.length ? count(s.nodes.length, "agent") : ""].filter(Boolean).join(", ");
  }
  if (s.phase === "verify") {
    const laws = ids.filter((id) => /^prove-/.test(id) && !/-c\d+$/.test(id)).length;
    return laws ? count(laws, "law") : "";
  }
  if (s.phase === "exec") {
    const briefs = ids.filter((id) => /^impl-/.test(id)).length;
    const fixes = ids.filter((id) => /^fix-r\d+$/.test(id)).length;
    const committed = s.nodes.some((n) => n.id === "commit" && n.status === "done");
    return [briefs ? count(briefs, "brief") : "", fixes ? count(fixes, "fix round") : "", committed ? "committed" : ""].filter(Boolean).join(", ");
  }
  return "";
}

// The label on the arrow out of a stage: what moved the run on.
const STEP_LABEL = { grill: "spec written", verify: "laws proven", exec: "committed" };

/**
 * The run as stages, for the default Run view (drawn top to bottom): one box per cycle phase. Arrows say what
 * moved the run on. The arrow into a later cycle comes from the earlier cycle's last stage and says why the
 * cycle opened (coloured by kind).
 */
export function stageGraph(st, hist, { onlyCurrent = false } = {}) {
  const nodes = new Map();
  const edges = [];
  const curCycle = st.cycle ?? 1;
  const cycles = cyclesOf(st, hist).filter((c) => !onlyCurrent || c.cycle === curCycle);
  let prevLast = null;
  for (const c of cycles) {
    const isCurrent = c.cycle === curCycle;
    // An old-flow cycle is one dimmed box. Its nodes never go into the stage boxes.
    if (c.legacy || (isCurrent && st.oldFlow === true)) {
      const id = `c${c.cycle}:legacy`;
      nodes.set(id, {
        id, label: `Cycle ${c.cycle} · old flow`, sub: legacySub(c), status: "done", details: [LEGACY_NOTE], path: null,
        kind: "legacy", visited: true, old: true,
      });
      if (prevLast) {
        const [word, kind] = arcKind(c);
        edges.push({ from: prevLast, to: id, arrow: true, arc: kind, label: word, reason: c.followup?.text ?? c.reason ?? "", cycle: c.cycle });
      }
      prevLast = id;
      continue;
    }
    const stages = stagesOf(c, isCurrent, st.phase);
    let prev = null;
    for (const s of stages) {
      const id = `c${c.cycle}:${s.key}`;
      const gs = s.nodes.length ? groupStatus(s.nodes) : null;
      let status;
      if (s.future) status = "pending";
      else if (isCurrent && s.phase === st.phase && st.phase !== "done") status = gs === "blocked" || gs === "failed" ? gs : "running";
      else status = gs ?? "done";
      const ahead = s.future;
      nodes.set(id, {
        id, label: s.label, sub: stageSub(s), status, details: [], path: null,
        kind: "stage", visited: !ahead, stage: { cycle: c.cycle, key: s.key, dir: c.dir },
      });
      if (prev) {
        const e = { from: prev.id, to: id, arrow: true };
        if (!ahead) {
          const label = STEP_LABEL[prev.s.phase] ?? "";
          Object.assign(e, { arc: "step", label, reason: label });
        }
        edges.push(e);
      } else if (prevLast) {
        const [word, kind] = arcKind(c);
        edges.push({ from: prevLast, to: id, arrow: true, arc: kind, label: word, reason: c.followup?.text ?? c.reason ?? "", cycle: c.cycle });
      }
      prev = { id, s };
    }
    const lastSeen = [...stages].reverse().find((s) => nodes.get(`c${c.cycle}:${s.key}`)?.visited);
    if (lastSeen) prevLast = `c${c.cycle}:${lastSeen.key}`;
  }
  return { nodes, edges };
}

/**
 * One stage's agents, for the drill-down (drawn left to right): the stage box first, then each agent. Each
 * agent's sub line is its role. An older cycle's agent carries cycleDir, so a click reads its output from its
 * own cycle folder.
 */
export function stageDetail(st, hist, stageId) {
  const nodes = new Map();
  const edges = [];
  const m = /^c(\d+):(.+)$/.exec(stageId ?? "");
  if (!m) return { nodes, edges };
  const cycle = Number(m[1]), key = m[2];
  const c = cyclesOf(st, hist).find((x) => x.cycle === cycle);
  if (!c) return { nodes, edges };
  const isCurrent = cycle === (st.cycle ?? 1);
  const s = stagesOf(c, isCurrent, st.phase).find((x) => x.key === key);
  if (!s) return { nodes, edges };
  const root = `stage:${stageId}`;
  // The stage box has the same status as in the stage summary.
  const status = stageGraph(st, hist).nodes.get(stageId)?.status ?? "pending";
  nodes.set(root, { id: root, label: s.label, sub: stageSub(s), status, details: [], path: null, kind: "phase" });
  for (const n of s.nodes) {
    const id = `node:${n.id}`;
    nodes.set(id, {
      id, label: n.gen > 0 ? `${n.id} · g${n.gen}` : n.id,
      sub: n.blocked ? `blocked after ${n.fails} failures` : n.skipped ? `${n.role ?? ""} · skipped` : n.role ?? "",
      status: n.blocked ? "blocked" : n.status,
      details: n.files?.length ? [`files: ${n.files.join(", ")}`] : [], path: null, kind: "node",
      node: isCurrent ? n : { ...n, cycleDir: c.dir },
    });
    edges.push({ from: root, to: id, arrow: true });
  }
  return { nodes, edges };
}

/** Box size in layout px for a node: wide enough for its label, two lines when it has a second line. */
export function boxSize(n) {
  const chars = Math.max(n.label.length, Math.min(n.sub?.length ?? 0, 40) * 0.85);
  return { w: Math.max(110, Math.min(340, Math.round(chars * 8.6 + 30))), h: n.sub ? 50 : 36 };
}
