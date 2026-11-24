// Pure layout of the forge run graph: no herdr imports, so `node --test` can load it.
// The input is the JSON of `forge status --json`. The output is in layout px; main.js applies the zoom.

export const GRAPH_DEFAULTS = { w: 260, hNote: 64, hPlain: 48, gap: 14, areaGap: 72, pad: 24, headH: 44, lane: 12, titleChars: 34 };

const AREAS = ["explore", "prove", "plan", "execute"];

/** A title in at most 2 lines of `chars` characters. A cut line ends with "…". The two lines are joined with "\n". */
export function wrapTitle(title, chars = GRAPH_DEFAULTS.titleChars) {
  const lines = [];
  for (const word of String(title ?? "").split(/\s+/).filter(Boolean)) {
    const last = lines.length - 1;
    if (last >= 0 && `${lines[last]} ${word}`.length <= chars) lines[last] += ` ${word}`;
    else lines.push(word);
  }
  const cut = (s) => (s.length > chars ? `${s.slice(0, chars - 1)}…` : s);
  if (lines.length <= 2) return lines.map(cut).join("\n");
  return [lines[0], `${lines[1]} ${lines.slice(2).join(" ")}`].map(cut).join("\n");
}

/** The text under a box's title: its status word, then its note. */
export function subLine(box) {
  return box.note ? `${box.status} · ${box.note}` : box.status;
}

const STEP_WORD = { explore: "Explore", prove: "Prove", plan: "Plan", execute: "Execute" };

/** A step name with a capital, for the status words. */
export const cap = (s) => STEP_WORD[s] ?? String(s ?? "");

/** The short status of the shown round: Old run, Old run, not finished, Done, Stopped, or Running: <Step>. A stop reason is not in it. */
export function statusWords(st) {
  if (st.run?.old) return st.status === "done" ? "Old run" : "Old run, not finished";
  if (st.status === "done") return "Done";
  if (st.status === "stopped") return "Stopped";
  const now = (st.steps ?? []).find((s) => s.status === "running");
  return now ? `Running: ${cap(now.name)}` : "Running";
}

// An edge is [from, to] in forge status, or { from, to }.
const endsOf = (e) => (Array.isArray(e) ? [e[0], e[1]] : [e?.from, e?.to]);

// The path of one edge, in layout px. A curve has 4 points: start, two controls, end.
function route(a, b, sameArea, isNext, o) {
  if (!sameArea) {
    const s = { x: a.x + a.w, y: a.y + a.h / 2 };
    const e = { x: b.x, y: b.y + b.h / 2 };
    const dx = (e.x - s.x) / 2;
    return { curve: true, points: [s, { x: s.x + dx, y: s.y }, { x: e.x - dx, y: e.y }, e] };
  }
  if (isNext) return { curve: false, points: [{ x: a.x + a.w / 2, y: a.y + a.h }, { x: b.x + b.w / 2, y: b.y }] };
  const lane = a.x - o.lane;
  const sy = a.y + a.h / 2;
  const ey = b.y + b.h / 2;
  return { curve: false, points: [{ x: a.x, y: sy }, { x: lane, y: sy }, { x: lane, y: ey }, { x: b.x, y: ey }] };
}

/**
 * The 4 areas (explore, prove, plan, execute, from left to right), the boxes stacked in each area in the order of
 * `nodes`, and the edges between the boxes. An edge inside one area goes from the bottom of its source to the top of
 * the box below it, else it runs along the left side of the area. An edge between areas is a curve from the right
 * side of its source to the left side of its target. An edge with a missing end is skipped.
 */
export function layoutGraph(status, opts = {}) {
  const o = { ...GRAPH_DEFAULTS, ...opts };
  const nodes = Array.isArray(status?.nodes) ? status.nodes : [];
  const steps = Array.isArray(status?.steps) ? status.steps : [];
  const areas = AREAS.map((name, i) => ({
    name,
    status: steps.find((s) => s.name === name)?.status ?? "waiting",
    x: o.pad + i * (o.w + o.areaGap),
    y: o.pad,
    w: o.w,
    h: o.headH,
  }));
  const boxes = [];
  const byId = new Map();
  const areaOf = new Map();
  const nextOf = new Map();
  for (const area of areas) {
    const list = nodes.filter((n) => n.step === area.name);
    let y = area.y + o.headH;
    list.forEach((n, i) => {
      const note = String(n.note ?? "").trim();
      const box = {
        id: n.id, x: area.x, y, w: o.w, h: note ? o.hNote : o.hPlain,
        title: wrapTitle(n.title || n.id, o.titleChars), status: n.status || "waiting", note,
      };
      boxes.push(box);
      byId.set(n.id, box);
      areaOf.set(n.id, area.name);
      if (i + 1 < list.length) nextOf.set(n.id, list[i + 1].id);
      y += box.h + o.gap;
    });
    if (list.length) area.h = y - o.gap - area.y;
  }
  const edges = [];
  for (const raw of Array.isArray(status?.edges) ? status.edges : []) {
    const [from, to] = endsOf(raw);
    const a = byId.get(from);
    const b = byId.get(to);
    if (!a || !b || from === to) continue;
    edges.push({ from, to, ...route(a, b, areaOf.get(from) === areaOf.get(to), nextOf.get(from) === to, o) });
  }
  const width = areas[areas.length - 1].x + o.w + o.pad;
  const height = Math.max(...areas.map((a) => a.y + a.h)) + o.pad;
  return { width, height, areas, boxes, edges };
}
