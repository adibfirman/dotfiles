// Pure layout of the forge run graph: no herdr imports, so `node --test` can load it.
// The input is the JSON of `forge status --json`. The output is in layout px; main.js applies the zoom.

// The box metrics (layout px) match the font sizes that main.js draws: a title line is 12.5 px, the status line 10.5 px.
// charW is the average width of a title character at 12.5 px semibold. A box is padY + title lines + titleGap + statusH + padY high.
export const GRAPH_DEFAULTS = {
  w: 260, gap: 14, areaGap: 72, pad: 24, headH: 44, lane: 12, titleChars: 34,
  charW: 7, padX: 8, padY: 8, titleLineH: 16, titleGap: 2, statusH: 14,
};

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

/** The output file's text is at most this many characters: the last ones when the file is longer. */
export const OUTPUT_MAX = 400_000;

/** { text, cut } for an output file's text: the last OUTPUT_MAX characters when it is longer. `cut` says it was cut. */
export function cutText(text) {
  if (text.length <= OUTPUT_MAX) return { text, cut: false };
  return { text: text.slice(text.length - OUTPUT_MAX), cut: true };
}

/** A text as a code block. The fence is longer than any run of backticks in the text, so the text cannot close it. */
export function fenced(text) {
  const longest = (String(text).match(/`+/g) ?? []).reduce((n, r) => Math.max(n, r.length), 0);
  const fence = "`".repeat(Math.max(3, longest + 1));
  return `${fence}\n${text}\n${fence}`;
}

/** True for a file name that ends in .md (any case). Other files are shown as code. */
export const isMarkdown = (file) => /\.md$/i.test(String(file ?? ""));

/** A markdown text where each single line break shows as a line break: a line outside a fenced code block ends with two spaces. */
export function hardBreaks(text) {
  const lines = String(text ?? "").replace(/\r\n?/g, "\n").split("\n");
  let fence = null;
  let prevBlank = true;
  let inList = false;
  const out = [];
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i];
    const m = /^\s*(`{3,}|~{3,})(.*)$/.exec(l);
    if (fence) {
      out.push(l);
      if (m && m[1][0] === fence.ch && m[1].length >= fence.len && m[2].trim() === "") fence = null;
      prevBlank = false;
      continue;
    }
    if (m && !(m[1][0] === "`" && m[2].includes("`"))) {
      fence = { ch: m[1][0], len: m[1].length };
      out.push(l);
      prevBlank = false;
      continue;
    }
    if (l.trim() === "") {
      out.push(l);
      prevBlank = true;
      inList = false;
      continue;
    }
    inList = /^\s*([-*+]|\d+[.)])\s/.test(l) || (inList && !prevBlank);
    const next = lines[i + 1];
    const keep =
      /^\s*\|/.test(l) ||
      /^\s{0,3}#{1,6}(\s|$)/.test(l) ||
      /( {2}|\\)$/.test(l) ||
      (prevBlank && !inList && /^( {4}|\t)/.test(l)) ||
      next === undefined ||
      next.trim() === "";
    out.push(keep ? l : `${l}  `);
    prevBlank = false;
  }
  return out.join("\n");
}

/** True when a box opens its output: a node that is done, failed, or stopped, with an output file, in a run that is not old. */
export function opensOutput(node, runInfo) {
  return !runInfo?.old && ["done", "failed", "stopped"].includes(node?.status) && Boolean(node?.output);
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
 * The number of title lines (1 or 2) of a box: the estimate from the title length and the box width, or the lines
 * that wrapTitle gives, whichever is more. The box draws those lines, so its height must hold them.
 */
export function titleLines(title, wrapped, o) {
  const avail = Math.max(1, o.w - 2 * o.padX);
  const est = Math.ceil((String(title ?? "").trim().length * o.charW) / avail);
  return Math.min(2, Math.max(1, est, String(wrapped ?? "").split("\n").length));
}

/** The height of a box with `lines` title lines: top pad, the title lines, the gap, the status line, bottom pad. */
export function boxHeight(lines, o) {
  return o.padY + lines * o.titleLineH + o.titleGap + o.statusH + o.padY;
}

/** The border width of a box in px: 2 for a running box, 1 for the others. main.js draws with this width. */
export function boxBorder(status) {
  return status === "running" ? 2 : 1;
}

/** The vertical padding to draw with. The border is inside the box height, so the padding gives up the border width. */
export function boxPadY(o, border) {
  return o.padY - border;
}

/**
 * The 4 areas (explore, prove, plan, execute, from left to right), the boxes stacked in each area in the order of
 * `nodes`, and the edges between the boxes. A box is as high as its title needs (1 or 2 lines) and its status line.
 * An edge inside one area goes from the bottom of its source to the top of
 * the box below it, else it runs along the left side of the area. An edge between areas is a curve from the right
 * side of its source to the left side of its target. An edge with a missing end is skipped.
 * The result has `metrics`: the padding, line heights, and gap that main.js draws the boxes with.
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
      const title = wrapTitle(n.title || n.id, o.titleChars);
      const lines = titleLines(n.title || n.id, title, o);
      const box = {
        id: n.id, x: area.x, y, w: o.w, h: boxHeight(lines, o), titleLines: lines,
        title, status: n.status || "waiting", note,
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
  const metrics = { padX: o.padX, padY: o.padY, titleLineH: o.titleLineH, titleGap: o.titleGap, statusH: o.statusH };
  return { width, height, areas, boxes, edges, metrics };
}
