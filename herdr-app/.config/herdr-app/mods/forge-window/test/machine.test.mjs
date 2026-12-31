import { test } from "node:test";
import assert from "node:assert/strict";
import { MACHINE_KINDS, kindName, groupStatus, groupNote, machineSubLine, loopLabel, layoutMachine, GRAPH_DEFAULTS } from "../graph.js";

const LOOPS = [
  { name: "explore.factRounds", from: "explore", to: "fact", count: 2, limit: 2 },
  { name: "audit.rounds", from: "audit", to: "model", count: 1, limit: 2 },
  { name: "pbt.repairs", from: "pbt", to: "pbt", count: 1, limit: 2 },
  { name: "pbt.returns", from: "pbt", to: "model", count: 1, limit: 0 },
  { name: "proof.unverifiedTries", from: "proof", to: "proof", count: 0, limit: 2 },
  { name: "proof.returns", from: "proof", to: "model", count: 3, limit: 0 },
];

const node = (id, step, kind, status, note = "") => ({ id, step, kind, status, note, title: id });

test("layoutMachine: one box for each kind, also with no node, in the order of the kinds", () => {
  const g = layoutMachine({ nodes: [], loops: [] });
  assert.deepEqual(g.boxes.map((b) => b.id), MACHINE_KINDS.map((k) => k.kind));
  for (const b of g.boxes) {
    assert.equal(b.status, "none");
    assert.deepEqual(b.nodes, []);
    assert.equal(machineSubLine(b), "not in this round");
  }
  const prove = g.areas.find((a) => a.name === "prove");
  const inProve = g.boxes.filter((b) => b.x === prove.x).map((b) => b.id);
  assert.deepEqual(inProve, ["model", "audit", "laws", "pbt", "proof"]);
});

test("layoutMachine: a kind box holds its nodes, their count in the title, and the status of the group", () => {
  const g = layoutMachine({
    nodes: [
      node("proof-a", "prove", "proof", "done"),
      node("proof-b", "prove", "proof", "running"),
      node("proof-c", "prove", "proof", "waiting"),
      node("model", "prove", "model", "done", "2 tries"),
    ],
  });
  const proof = g.boxes.find((b) => b.id === "proof");
  assert.equal(proof.title, "Proofs (3)");
  assert.deepEqual(proof.nodes, ["proof-a", "proof-b", "proof-c"]);
  assert.equal(proof.status, "running");
  assert.equal(machineSubLine(proof), "running · 1 of 3 done");
  const model = g.boxes.find((b) => b.id === "model");
  assert.equal(model.title, "Model");
  assert.equal(machineSubLine(model), "done · 2 tries");
});

test("layoutMachine: the arrows to the next kind follow the order, down in an area and across to the next area", () => {
  const g = layoutMachine({ nodes: [], loops: [] });
  const forward = g.edges.filter((e) => !e.loop).map((e) => `${e.from}>${e.to}`);
  assert.deepEqual(forward, [
    "questions>fact", "fact>explore", "explore>model", "model>audit", "audit>laws", "laws>pbt", "pbt>proof", "proof>plan",
    "plan>setup", "setup>code", "code>tests", "tests>checks", "checks>review", "review>commit", "commit>report", "report>publish",
  ]);
  // The arrow to the next step runs between the heads of the two areas, above every box.
  const step = g.edges.find((e) => e.from === "explore" && e.to === "model");
  const from = g.areas.find((a) => a.name === "explore");
  const to = g.areas.find((a) => a.name === "prove");
  const hy = from.y + GRAPH_DEFAULTS.headH / 2;
  assert.deepEqual(step.points, [{ x: from.x + from.w, y: hy }, { x: to.x, y: hy }]);
  assert.ok(g.boxes.every((b) => b.y > hy));
  const down = g.edges.find((e) => e.from === "model" && e.to === "audit");
  assert.equal(down.points[0].x, down.points[1].x);
});

test("layoutMachine: a loop to a box of another area stays at its own box", () => {
  const g = layoutMachine({ nodes: [], loops: [{ name: "plan.proveReturns", from: "plan", to: "model", count: 0, limit: 1 }] });
  const back = g.edges.find((e) => e.loop === "plan.proveReturns");
  const plan = g.boxes.find((b) => b.id === back.from);
  assert.equal(back.to, g.boxes.find((b) => b.kind === "model").id);
  assert.equal(back.points[3].x, plan.x + plan.w, "ends at its own box");
  assert.ok(back.points.every((p) => p.x >= plan.x + plan.w), "no part of the line is at the left of the plan box");
  assert.deepEqual(g.labels.map((l) => l.text), ["plan back to prove: 0 of 1"]);
});

test("layoutMachine: each loop is an arrow that goes back at the right of its area, with a label", () => {
  const g = layoutMachine({ nodes: [], loops: LOOPS });
  const back = g.edges.filter((e) => e.loop);
  assert.deepEqual(back.map((e) => `${e.loop}:${e.from}>${e.to}`), [
    "explore.factRounds:explore>fact", "audit.rounds:audit>model", "pbt.repairs:pbt>pbt", "pbt.returns:pbt>model",
    "proof.unverifiedTries:proof>proof", "proof.returns:proof>model",
  ]);
  const box = (id) => g.boxes.find((b) => b.id === id);
  for (const e of back) {
    const a = box(e.from);
    const b = box(e.to);
    assert.equal(e.points[0].x, a.x + a.w, "starts at the right side of its source");
    assert.equal(e.points[3].x, b.x + b.w, "ends at the right side of its target");
    assert.ok(e.points[1].x > a.x + a.w && e.points[1].x === e.points[2].x, "runs in a lane at the right");
    assert.ok(e.points[3].y < e.points[0].y, "ends above its start");
  }
  // Five loops start in the prove area: each has its own lane, and the three that end at the model end at different heights.
  const lanes = back.filter((e) => ["audit", "pbt", "proof"].includes(e.from)).map((e) => e.points[1].x);
  assert.equal(new Set(lanes).size, 5);
  const atModel = back.filter((e) => e.to === "model").map((e) => e.points[3].y);
  assert.ok(atModel[1] < atModel[0] && atModel[2] < atModel[1]);
  assert.deepEqual(g.labels.map((l) => l.text), ["fact round: 2 of 2", "audit: 1 of 2", "weak test: 1 of 2", "law is false: 1 time", "unverified: 0 of 2", "law came back: 3 times"]);
  const proveLabels = g.labels.slice(1);
  assert.ok(proveLabels.every((l) => l.x > Math.max(...lanes)), "the labels are at the right of every lane");
  assert.equal(new Set(proveLabels.map((l) => l.y)).size, 5);
  // No arrow to the next step is at the height of a loop arrow or of a label.
  const stepYs = g.edges.filter((e) => e.step).map((e) => e.points[0].y);
  assert.equal(stepYs.length, 3);
  for (const e of back) assert.ok(e.points.every((q) => stepYs.every((y) => q.y > y)));
  assert.ok(g.labels.every((l) => stepYs.every((y) => l.y > y)));
});

test("layoutMachine: a loop with an unknown end is skipped, and an unknown kind gets a box at the end of its area", () => {
  const g = layoutMachine({
    nodes: [node("lint", "execute", "lint", "done")],
    loops: [{ name: "x", from: "nowhere", to: "model", count: 1, limit: 0 }],
  });
  assert.equal(g.edges.filter((e) => e.loop).length, 0);
  assert.deepEqual(g.labels, []);
  const ids = g.boxes.map((b) => b.id);
  assert.equal(ids[ids.length - 1], "lint");
  assert.equal(g.boxes[g.boxes.length - 1].title, "lint");
});

test("groupStatus, groupNote, loopLabel, kindName: the small rules", () => {
  assert.equal(groupStatus([]), "none");
  assert.equal(groupStatus([{ status: "done" }, { status: "done" }]), "done");
  assert.equal(groupStatus([{ status: "done" }, { status: "failed" }]), "failed");
  assert.equal(groupStatus([{ status: "failed" }, { status: "running" }]), "running");
  assert.equal(groupStatus([{ status: "done" }, {}]), "waiting");
  assert.equal(groupNote([]), "");
  assert.equal(groupNote([{ note: " 2 tries " }]), "2 tries");
  assert.equal(groupNote([{ status: "done" }, { status: "running" }]), "1 of 2 done");
  assert.equal(loopLabel({ name: "proof.returns", count: 1, limit: 0 }), "law came back: 1 time");
  assert.equal(loopLabel({ name: "conformance.repairs", count: 1, limit: 2 }), "test repair: 1 of 2");
  assert.equal(loopLabel({ name: "fix.tries", count: 2, limit: 2 }), "fix of a failure: 2 of 2");
  assert.equal(loopLabel({ name: "plan.proveReturns", count: 0, limit: 1 }), "plan back to prove: 0 of 1");
  assert.equal(loopLabel({ name: "review.proveReturns", count: 1, limit: 1 }), "review back to prove: 1 of 1");
  assert.equal(loopLabel({ name: "other.loop", count: 2, limit: 5 }), "other.loop: 2 of 5");
  assert.equal(kindName("commit"), "Commits");
  assert.equal(kindName("lint"), "lint");
});

test("layoutMachine: a status with no loops (an old run, an old forge) has no loop arrow and no label", () => {
  for (const status of [{ nodes: [], loops: null }, { nodes: [] }, null]) {
    const g = layoutMachine(status);
    assert.equal(g.edges.filter((e) => e.loop).length, 0);
    assert.deepEqual(g.labels, []);
    assert.equal(g.boxes.length, MACHINE_KINDS.length);
  }
});
