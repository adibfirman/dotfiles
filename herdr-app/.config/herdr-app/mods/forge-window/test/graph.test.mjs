import { test } from "node:test";
import assert from "node:assert/strict";
import { layoutGraph, wrapTitle, subLine, statusWords } from "../graph.js";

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

test("layoutGraph: a box with a note is taller, 64 against 48", () => {
  const g = layoutGraph({
    nodes: [
      { id: "a", step: "explore", title: "With note", status: "failed", note: "3 tries, Coordinator: try again" },
      { id: "b", step: "explore", title: "No note", status: "done" },
    ],
  });
  const [a, b] = g.boxes;
  assert.equal(a.h, 64);
  assert.equal(b.h, 48);
  assert.ok(a.h > b.h);
  assert.equal(b.y, a.y + a.h + 14);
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
