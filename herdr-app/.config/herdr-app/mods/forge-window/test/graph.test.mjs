import { test } from "node:test";
import assert from "node:assert/strict";
import { GRAPH_DEFAULTS, boxBorder, boxPadY, boxHeight, layoutGraph, wrapTitle, subLine, statusWords, cutText, fenced, isMarkdown, opensOutput, OUTPUT_MAX } from "../graph.js";

const AREA_NAMES = ["explore", "prove", "plan", "execute"];

test("layoutGraph: 4 areas exist, in order, with an empty nodes list", () => {
  const g = layoutGraph({ nodes: [], edges: [] });
  assert.deepEqual(g.areas.map((a) => a.name), AREA_NAMES);
  assert.deepEqual(g.boxes, []);
  assert.deepEqual(g.edges, []);
  for (let i = 1; i < g.areas.length; i++) assert.ok(g.areas[i].x > g.areas[i - 1].x);
});

test("layoutGraph: 3 proofs are stacked in the prove area, in order", () => {
  const g = layoutGraph({
    nodes: [
      { id: "p1", step: "prove", title: "Prove one", status: "done" },
      { id: "p2", step: "prove", title: "Prove two", status: "running" },
      { id: "p3", step: "prove", title: "Prove three", status: "waiting" },
    ],
  });
  const prove = g.areas.find((a) => a.name === "prove");
  const boxes = g.boxes.filter((b) => b.id.startsWith("p"));
  assert.deepEqual(boxes.map((b) => b.id), ["p1", "p2", "p3"]);
  for (const b of boxes) assert.equal(b.x, prove.x);
  assert.ok(boxes[0].y < boxes[1].y && boxes[1].y < boxes[2].y);
});

test("layoutGraph: a note sits in the status line, so it does not change the box height", () => {
  const g = layoutGraph({
    nodes: [
      { id: "a", step: "explore", title: "With note", status: "failed", note: "3 tries, Coordinator: try again" },
      { id: "b", step: "explore", title: "No note", status: "done" },
    ],
  });
  const [a, b] = g.boxes;
  assert.equal(a.h, 48);
  assert.equal(b.h, 48);
  assert.equal(b.y, a.y + a.h + 14);
});

test("layoutGraph: a short title gives a 1-line box, 48 high", () => {
  const g = layoutGraph({ nodes: [{ id: "s", step: "explore", title: "Short title", status: "done" }] });
  assert.equal(g.boxes[0].titleLines, 1);
  assert.equal(g.boxes[0].h, 48);
});

test("layoutGraph: a long title gives a 2-line box, taller than a short one", () => {
  const g = layoutGraph({
    nodes: [
      { id: "s", step: "explore", title: "Short title", status: "done" },
      { id: "l", step: "explore", title: "A long title for the explore box that wraps onto a second line here", status: "done" },
    ],
  });
  const [s, l] = g.boxes;
  assert.equal(l.titleLines, 2);
  assert.equal(l.h, 64);
  assert.ok(l.h > s.h);
});

test("layoutGraph: a title of any length is at most 2 lines high", () => {
  const g = layoutGraph({ nodes: [{ id: "x", step: "explore", title: "word ".repeat(80), status: "done" }] });
  assert.equal(g.boxes[0].titleLines, 2);
  assert.equal(g.boxes[0].h, 64);
});

test("layoutGraph: boxes of different heights in one area keep the gap and do not overlap", () => {
  const g = layoutGraph({
    nodes: [
      { id: "s1", step: "explore", title: "Short", status: "done" },
      { id: "l", step: "explore", title: "A long title for the explore box that wraps onto a second line here", status: "done" },
      { id: "s2", step: "explore", title: "Short again", status: "done" },
    ],
  });
  const [s1, l, s2] = g.boxes;
  assert.equal(l.y, s1.y + s1.h + 14);
  assert.equal(s2.y, l.y + l.h + 14);
  assert.ok(s1.y + s1.h <= l.y && l.y + l.h <= s2.y);
});

test("boxHeight: one gap between the title and the status line, for 1 and 2 title lines", () => {
  const o = GRAPH_DEFAULTS;
  // Drawn stack: top pad, title (lines high), one gap, status line, bottom pad. A 2-line title adds 2 lines, no gap.
  assert.equal(boxHeight(1, o), 8 + 16 + 2 + 14 + 8);
  assert.equal(boxHeight(2, o), 8 + 32 + 2 + 14 + 8);
  assert.equal(boxHeight(2, o) - boxHeight(1, o), o.titleLineH);
});

test("layoutGraph: the metrics that main.js draws with are in the result", () => {
  const g = layoutGraph({ nodes: [] });
  assert.equal(g.metrics.padY, 8);
  assert.equal(g.metrics.titleLineH, 16);
  assert.equal(g.metrics.statusH, 14);
});

test("layoutGraph: an edge between areas starts at the right side and ends at the left side", () => {
  const g = layoutGraph({
    nodes: [
      { id: "e1", step: "explore", title: "Explore", status: "done" },
      { id: "p1", step: "prove", title: "Prove", status: "running" },
    ],
    edges: [["e1", "p1"]],
  });
  const src = g.boxes.find((b) => b.id === "e1");
  const dst = g.boxes.find((b) => b.id === "p1");
  assert.equal(g.edges.length, 1);
  const pts = g.edges[0].points;
  assert.deepEqual(pts[0], { x: src.x + src.w, y: src.y + src.h / 2 });
  assert.deepEqual(pts[pts.length - 1], { x: dst.x, y: dst.y + dst.h / 2 });
  assert.equal(g.edges[0].curve, true);
});

test("layoutGraph: an edge to a missing node is skipped", () => {
  const g = layoutGraph({
    nodes: [{ id: "e1", step: "explore", title: "Explore", status: "done" }],
    edges: [["e1", "missing"], ["missing", "e1"]],
  });
  assert.deepEqual(g.edges, []);
});

test("layoutGraph: the total width and height hold every box", () => {
  const nodes = [];
  AREA_NAMES.forEach((step) => {
    for (let i = 0; i < 4; i++) {
      nodes.push({ id: `${step}-${i}`, step, title: `A long title for ${step} box number ${i} that wraps`, status: "done", note: i % 2 ? "" : "2 tries" });
    }
  });
  const g = layoutGraph({ nodes });
  for (const b of g.boxes) {
    assert.ok(b.x >= 0 && b.y >= 0, `box ${b.id} starts inside`);
    assert.ok(b.x + b.w <= g.width, `box ${b.id} fits the width`);
    assert.ok(b.y + b.h <= g.height, `box ${b.id} fits the height`);
  }
});

test("wrapTitle: at most 2 lines, each within the limit, the cut line ends with an ellipsis", () => {
  const out = wrapTitle("one two three four five six seven eight nine ten eleven twelve thirteen", 20);
  const lines = out.split("\n");
  assert.ok(lines.length <= 2);
  for (const line of lines) assert.ok(line.length <= 20, `line too long: ${line}`);
  assert.ok(lines[lines.length - 1].endsWith("…"));
  assert.equal(wrapTitle("Short title", 20), "Short title");
});

test("subLine: the status word, then the note", () => {
  assert.equal(subLine({ status: "done", note: "" }), "done");
  assert.equal(subLine({ status: "failed", note: "3 tries, Coordinator: try again" }), "failed · 3 tries, Coordinator: try again");
});

test("statusWords: a running round names its step", () => {
  assert.equal(statusWords({ status: "running", steps: [{ name: "prove", status: "running" }] }), "Running: Prove");
});

test("statusWords: a done round says Done", () => {
  assert.equal(statusWords({ status: "done", steps: [] }), "Done");
});

test("statusWords: a stopped round with a long reason says only Stopped", () => {
  assert.equal(statusWords({ status: "stopped", stopReason: "x".repeat(400), steps: [] }), "Stopped");
});

test("statusWords: an old run that is not finished", () => {
  assert.equal(statusWords({ status: "running", run: { old: true }, steps: [] }), "Old run, not finished");
});

test("opensOutput: a finished box with an output file opens it", () => {
  for (const status of ["done", "failed", "stopped"]) {
    assert.equal(opensOutput({ status, output: "/r/out.md" }, { old: false }), true, status);
  }
});

test("opensOutput: a running box, a box with no output, and a box of an old run do not open it", () => {
  assert.equal(opensOutput({ status: "running", output: "/r/out.md" }, {}), false);
  assert.equal(opensOutput({ status: "done", output: "" }, {}), false);
  assert.equal(opensOutput({ status: "done" }, {}), false);
  assert.equal(opensOutput({ status: "done", output: "/r/out.md" }, { old: true }), false);
});

test("cutText: a short text is kept whole", () => {
  assert.deepEqual(cutText("hello"), { text: "hello", cut: false });
});

test("cutText: a long text keeps its last OUTPUT_MAX characters and says it was cut", () => {
  const long = "a".repeat(OUTPUT_MAX) + "END";
  const out = cutText(long);
  assert.equal(out.cut, true);
  assert.equal(out.text.length, OUTPUT_MAX);
  assert.ok(out.text.endsWith("END"));
});

test("cutText: a text of exactly OUTPUT_MAX characters is not cut", () => {
  assert.deepEqual(cutText("x".repeat(OUTPUT_MAX)).cut, false);
});

test("isMarkdown: .md in any case, and nothing else", () => {
  assert.equal(isMarkdown("/r/out.md"), true);
  assert.equal(isMarkdown("/r/OUT.MD"), true);
  assert.equal(isMarkdown("/r/out.json"), false);
  assert.equal(isMarkdown("/r/out.bend"), false);
});

test("fenced: the fence is longer than any run of backticks in the text", () => {
  const out = fenced("a ``` b");
  assert.equal(out, "````\na ``` b\n````");
  assert.equal(fenced("plain"), "```\nplain\n```");
});

test("boxPadY: the content room inside the border and padding equals the stack, so the status line is not cut", () => {
  const o = GRAPH_DEFAULTS;
  for (const lines of [1, 2]) {
    for (const border of [1, 2]) {
      assert.equal(boxHeight(lines, o) - 2 * border - 2 * boxPadY(o, border), lines * o.titleLineH + o.titleGap + o.statusH);
    }
  }
});

test("boxBorder: 2 px for a running box, 1 px for the others", () => {
  assert.equal(boxBorder("running"), 2);
  assert.equal(boxBorder("done"), 1);
});

test("layoutGraph: a running box and a done box with the same title have the same height", () => {
  const long = "A very long title that needs two lines to be shown in the box of the graph";
  for (const title of ["Short", long]) {
    const g = layoutGraph({ nodes: [
      { id: "a", step: "execute", title, status: "running" },
      { id: "b", step: "execute", title, status: "done" },
    ], edges: [] });
    assert.equal(g.boxes[0].h, g.boxes[1].h);
  }
});
