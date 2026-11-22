import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { boxSize, historyGraph, oldFlowLine, parseTsGraph, runGraph, stageDetail, stageGraph, stepName, tsBlocks } from "../graph.js";

const spec = readFileSync(new URL("./spec-fixture.md", import.meta.url), "utf8");

test("tsBlocks finds every ts graph with its title", () => {
  const blocks = tsBlocks(spec);
  assert.deepEqual(blocks.map((b) => b.title), ["System flow", "Order state machine", "Exec plan"]);
  assert.equal(blocks[1].full, "Order state machine (after this change)");
});

test("parseTsGraph: nodes, parents by indent, details, and paths", () => {
  const g = parseTsGraph([
    "Run",
    "  → refund(order)  src/order.ts:26",
    "    guards the status",
    "    → throw  // a comment",
    "  → return",
  ].join("\n"));
  const labels = [...g.nodes.values()].map((n) => n.label);
  assert.deepEqual(labels, ["Run", "refund(order)", "throw", "return"]);
  const byLabel = (l) => [...g.nodes.values()].find((n) => n.label === l);
  assert.equal(byLabel("refund(order)").sub, "src/order.ts:26");
  assert.equal(byLabel("refund(order)").path, "src/order.ts:26");
  assert.deepEqual(byLabel("refund(order)").details, ["guards the status"]);
  const edge = (a, b) => g.edges.some((e) => e.from === byLabel(a).id && e.to === byLabel(b).id);
  assert.ok(edge("Run", "refund(order)") && edge("refund(order)", "throw") && edge("Run", "return"));
  assert.equal(g.edges.length, 3);
});

test("the fixture's state machine parses into one tree", () => {
  const g = parseTsGraph(tsBlocks(spec)[1].code);
  assert.equal(g.nodes.get("n0").label, "Order status");
  assert.equal(g.edges.length, g.nodes.size - 1);
});

test("stepName gives the words for a step of forge status", () => {
  assert.equal(stepName("GRILLING"), "grilling");
  assert.equal(stepName("RECAP"), "writing the recap");
  assert.equal(stepName("STOPPED"), "stopped");
  assert.equal(stepName(undefined), "");
  assert.equal(stepName("NOPE"), "");
});

test("runGraph: phases chain, nodes under phases, exec nodes under waves", () => {
  const g = runGraph({
    phase: "exec", step: "CODE",
    nodes: [
      { id: "grill-r1", phase: "grill", gen: 0, status: "done", role: "grill" },
      { id: "brief", phase: "exec", gen: 0, status: "done", role: "brief" },
      { id: "impl-01-a", phase: "exec", gen: 1, status: "running", wave: 1, role: "implement", files: ["a.ts"] },
    ],
  });
  assert.equal(g.nodes.get("phase:grill").status, "done");
  assert.equal(g.nodes.get("phase:verify").status, "done");
  assert.equal(g.nodes.get("phase:exec").status, "running");
  assert.equal(g.nodes.get("phase:exec").sub, "coding");
  assert.equal(g.nodes.get("phase:grill").sub, "");
  assert.equal(g.nodes.has("phase:done"), false);
  assert.equal(g.nodes.get("node:impl-01-a").label, "impl-01-a · g1");
  assert.equal(g.nodes.get("wave:1").status, "running");
  const has = (a, b) => g.edges.some((e) => e.from === a && e.to === b);
  assert.ok(has("phase:exec", "wave:1") && has("wave:1", "node:impl-01-a") && has("phase:grill", "node:grill-r1") && has("phase:exec", "node:brief"));
});

test("runGraph: the current phase shows its step; done ends the chain", () => {
  const g = runGraph({ phase: "grill", step: "RECAP", nodes: [] });
  assert.equal(g.nodes.get("phase:grill").status, "running");
  assert.equal(g.nodes.get("phase:grill").sub, "writing the recap");
  assert.equal(g.nodes.get("phase:verify").status, "pending");
  assert.equal(g.nodes.has("phase:done"), false);
  const d = runGraph({ phase: "done", step: "DONE", nodes: [] });
  assert.deepEqual(["phase:exec", "phase:done"].map((id) => d.nodes.get(id).status), ["done", "done"]);
});

test("boxSize grows with the label and has two lines with a sub", () => {
  assert.deepEqual(boxSize({ label: "x", sub: "" }), { w: 110, h: 36 });
  assert.equal(boxSize({ label: "a much longer label here", sub: "role" }).h, 50);
});

test("historyGraph: one graph for all cycles, old nodes kept, a back-arc from the phase that caused the loop", () => {
  const st = { cycle: 2, phase: "grill", nodes: [{ id: "grill-r1", phase: "grill", gen: 0, status: "running", role: "grill" }] };
  const hist = [
    { cycle: 1, dir: "001-initial", start: "grill", slug: "initial", reason: "start", from: null, phase: "verify",
      nodes: [{ id: "grill-r1", phase: "grill", gen: 0, status: "done", role: "grill" }, { id: "prove-a", phase: "verify", gen: 0, status: "done", role: "law-proof" }] },
    { cycle: 2, dir: "002-cex-a", start: "grill", slug: "cex-a", reason: "a fails on Linux", from: null, phase: "grill", nodes: [] },
  ];
  const g = historyGraph(st, hist);
  assert.equal(g.nodes.get("c1:node:grill-r1").old, true);
  assert.equal(g.nodes.get("c1:node:grill-r1").label, "grill-r1 · c1");
  assert.equal(g.nodes.get("c1:node:grill-r1").node.cycleDir, "001-initial");
  assert.equal(g.nodes.get("node:grill-r1").old, undefined);
  const arc = g.edges.find((e) => e.arc);
  assert.deepEqual([arc.from, arc.to, arc.arc, arc.label], ["phase:verify", "phase:grill", "cex", "cycle 2: counterexample"]);
  assert.equal(arc.reason, "a fails on Linux");
  // A recorded from.node wins; the follow-up source names the arc.
  hist[1].from = { cycle: 1, phase: "verify", node: "prove-a" };
  hist[1].slug = "qa-fix";
  hist[1].followup = { id: "1-1", source: "qa", text: "the CPU number is wrong" };
  const g2 = historyGraph(st, hist);
  const arc2 = g2.edges.find((e) => e.arc);
  assert.deepEqual([arc2.from, arc2.arc, arc2.label, arc2.reason], ["c1:node:prove-a", "followup", "cycle 2: QA follow-up", "the CPU number is wrong"]);
  // One cycle only: as before.
  assert.equal(historyGraph(st, hist, { onlyCurrent: true }).nodes.has("c1:node:grill-r1"), false);
});

test("stageGraph: one box per cycle stage, labelled arrows, the next cycle under its counterexample", () => {
  const st = { cycle: 2, phase: "grill", nodes: [{ id: "grill-r1", phase: "grill", gen: 0, status: "running", role: "grill" }] };
  const hist = [
    { cycle: 1, dir: "001-initial", start: "grill", slug: "initial", reason: null, from: null, phase: "verify",
      nodes: [
        { id: "grill-r1", phase: "grill", gen: 0, status: "done", role: "grill" },
        { id: "find-r1", phase: "grill", gen: 0, status: "done", role: "find-proof" },
        { id: "prove-a", phase: "verify", gen: 0, status: "done", role: "law-proof" },
        { id: "prove-b", phase: "verify", gen: 0, status: "done", role: "law-proof" },
      ] },
    { cycle: 2, dir: "002-cex-a", start: "grill", slug: "cex-a", reason: "a fails", from: { cycle: 1, phase: "verify", node: "prove-a" }, phase: "grill", nodes: [] },
  ];
  const g = stageGraph(st, hist);
  assert.deepEqual([...g.nodes.keys()], ["c1:grill", "c1:verify", "c2:grill", "c2:verify", "c2:exec"]);
  assert.equal(g.nodes.get("c1:grill").sub, "1 round, 2 agents");
  assert.equal(g.nodes.get("c1:verify").sub, "2 laws");
  assert.deepEqual([g.nodes.get("c2:grill").status, g.nodes.get("c2:grill").visited], ["running", true]);
  assert.deepEqual([g.nodes.get("c2:verify").status, g.nodes.get("c2:verify").visited], ["pending", false]);
  const edge = (a, b) => g.edges.find((e) => e.from === a && e.to === b);
  assert.equal(edge("c1:grill", "c1:verify").label, "spec written");
  assert.deepEqual([edge("c1:verify", "c2:grill").arc, edge("c1:verify", "c2:grill").label], ["cex", "counterexample"]);
  assert.equal(edge("c2:grill", "c2:verify").label, undefined);
  assert.deepEqual([...stageGraph(st, hist, { onlyCurrent: true }).nodes.keys()], ["c2:grill", "c2:verify", "c2:exec"]);
});

test("stageGraph counts the exec stage: briefs, fix rounds, and the commit", () => {
  const st = { cycle: 1, phase: "exec", step: "CHECK", nodes: [
    { id: "grill-r1", phase: "grill", gen: 0, status: "done", role: "grill" },
    { id: "brief", phase: "exec", gen: 0, status: "done", role: "brief" },
    { id: "impl-01-a", phase: "exec", gen: 0, status: "done", wave: 1, role: "implement" },
    { id: "impl-02-b", phase: "exec", gen: 0, status: "running", wave: 2, role: "implement" },
    { id: "fix-r1", phase: "exec", gen: 0, status: "pending", wave: 3, role: "implement" },
  ] };
  const g = stageGraph(st, null);
  assert.deepEqual([...g.nodes.keys()], ["c1:grill", "c1:verify", "c1:exec"]);
  assert.equal(g.nodes.get("c1:exec").sub, "2 briefs, 1 fix round");
  assert.equal(g.nodes.get("c1:exec").status, "running");
  const edge = (a, b) => g.edges.find((e) => e.from === a && e.to === b);
  assert.deepEqual([edge("c1:grill", "c1:verify").label, edge("c1:verify", "c1:exec").label], ["spec written", "laws proven"]);
  const d = stageDetail(st, null, "c1:exec");
  assert.deepEqual([...d.nodes.keys()], ["stage:c1:exec", "node:brief", "node:impl-01-a", "node:impl-02-b", "node:fix-r1"]);
  assert.equal(d.nodes.get("stage:c1:exec").label, "Cycle 1 · Exec");
  assert.deepEqual([d.nodes.get("node:impl-02-b").status, d.nodes.get("node:impl-02-b").sub], ["running", "implement"]);
  assert.equal(stageDetail(st, null, "c9:grill").nodes.size, 0);
});

test("stageGraph: a finished run shows its exec stage as committed", () => {
  const st = { cycle: 1, phase: "done", step: "DONE", nodes: [
    { id: "brief", phase: "exec", gen: 0, status: "done", role: "brief" },
    { id: "commit", phase: "exec", gen: 0, status: "done", role: "commit" },
  ] };
  const g = stageGraph(st, null);
  assert.deepEqual([...g.nodes.keys()], ["c1:grill", "c1:verify", "c1:exec", "c1:done"]);
  assert.equal(g.nodes.get("c1:exec").sub, "committed");
  assert.equal(g.nodes.get("c1:done").status, "done");
});

test("stageDetail gives each agent its node output in its own cycle folder", () => {
  const st = { cycle: 2, phase: "grill", nodes: [] };
  const hist = [
    { cycle: 1, dir: "001-initial", start: "grill", slug: "initial", reason: null, from: null, phase: "verify",
      nodes: [{ id: "grill-r1", phase: "grill", gen: 0, status: "done", role: "grill" }] },
    { cycle: 2, dir: "002-cex-a", start: "grill", slug: "cex-a", reason: "a fails", from: null, phase: "grill", nodes: [] },
  ];
  const d = stageDetail(st, hist, "c1:grill");
  assert.deepEqual([d.nodes.get("stage:c1:grill").status, d.nodes.get("node:grill-r1").status, d.nodes.get("node:grill-r1").sub], ["done", "done", "grill"]);
  assert.equal(d.nodes.get("node:grill-r1").node.cycleDir, "001-initial");
});

test("stageGraph: an old-flow cycle is one dimmed box, and its nodes stay out of the stage boxes", () => {
  const st = { cycle: 2, phase: "grill", nodes: [{ id: "grill-r1", phase: "grill", gen: 0, status: "running", role: "grill" }] };
  const hist = [
    { cycle: 1, legacy: true, dir: "001-old", start: "grill", slug: "old-run", reason: null, from: null, followup: null, phase: "gate",
      nodes: [
        { id: "prove-a", phase: "gate", gen: 0, status: "done", role: "law-gate-old" },
        { id: "exec-x", phase: "exec", gen: 0, status: "done", wave: 1, role: "old-implement" },
        { id: "odd", phase: "mystery", gen: 0, status: "done" },
      ] },
    { cycle: 2, dir: "002-follow", start: "grill", slug: "follow-up", reason: "the spec changes", from: { cycle: 1, phase: "gate" }, phase: "grill", nodes: [] },
  ];
  const g = stageGraph(st, hist);
  assert.deepEqual([...g.nodes.keys()], ["c1:legacy", "c2:grill", "c2:verify", "c2:exec"]);
  const old = g.nodes.get("c1:legacy");
  assert.deepEqual([old.label, old.sub, old.status, old.kind, old.old], ["Cycle 1 · old flow", "old-run · reached gate · 3 nodes", "done", "legacy", true]);
  const edge = g.edges.find((e) => e.from === "c1:legacy");
  assert.deepEqual([edge.to, edge.arc, edge.label], ["c2:grill", "other", "reopened"]);
  assert.deepEqual([...stageDetail(st, hist, "c2:grill").nodes.keys()], ["stage:c2:grill", "node:grill-r1"]);
  assert.equal(stageDetail(st, hist, "c1:legacy").nodes.size, 0);
});

test("stageGraph: a run that is only old flow shows one box, with or without its history", () => {
  const st = { cycle: 1, phase: "done", step: "DONE", oldFlow: true, nodes: [] };
  const hist = [{ cycle: 1, legacy: true, dir: "001-old", start: "grill", slug: "old-run", phase: "exec",
    nodes: [{ id: "brief", phase: "exec", gen: 0, status: "done", role: "brief-old" }] }];
  const g = stageGraph(st, hist);
  assert.deepEqual([...g.nodes.keys()], ["c1:legacy"]);
  assert.equal(g.nodes.get("c1:legacy").sub, "old-run · reached Exec · 1 node");
  assert.equal(g.edges.length, 0);
  const bare = stageGraph(st, null);
  assert.deepEqual([...bare.nodes.keys()], ["c1:legacy"]);
  assert.equal(bare.nodes.get("c1:legacy").sub, "reached Done · 0 nodes");
});

test("historyGraph: an old-flow cycle adds no nodes", () => {
  const st = { cycle: 2, phase: "grill", nodes: [{ id: "grill-r1", phase: "grill", gen: 0, status: "running", role: "grill" }] };
  const hist = [
    { cycle: 1, legacy: true, dir: "001-old", start: "grill", slug: "old-run", phase: "gate",
      nodes: [{ id: "prove-a", phase: "gate", gen: 0, status: "done", role: "law-gate-old" }] },
    { cycle: 2, dir: "002-follow", start: "grill", slug: "follow-up", reason: "x", from: null, phase: "grill", nodes: [] },
  ];
  const g = historyGraph(st, hist);
  assert.equal([...g.nodes.keys()].some((k) => k.startsWith("c1:")), false);
  assert.ok(g.nodes.has("node:grill-r1"));
});

test("the old-flow state line says where the old cycle stopped, and OLD has its words", () => {
  assert.equal(oldFlowLine({ oldFlow: true, oldPhase: "grill" }), "Old flow: send a follow-up to continue, stopped in grill");
  assert.equal(oldFlowLine({ oldFlow: true, oldPhase: "done" }), "Old flow: send a follow-up to continue");
  assert.equal(oldFlowLine({ oldFlow: true, oldPhase: null }), "Old flow: send a follow-up to continue");
  assert.equal(stepName("OLD"), "old flow");
});

test("an old-flow run marks no phase box done, in the run graph or the history graph", () => {
  const st = { cycle: 2, phase: "done", step: "OLD", oldFlow: true, oldPhase: "grill", nodes: [] };
  const phases = [...runGraph(st).nodes.values()].filter((n) => n.kind === "phase");
  assert.ok(phases.length > 0);
  assert.equal(phases.some((n) => n.status === "done"), false);
  const hist = [
    { cycle: 1, legacy: true, dir: "001-old", start: "grill", slug: "old-run", phase: "gate", nodes: [] },
    { cycle: 2, legacy: true, dir: "002-old", start: "grill", slug: "second", phase: "grill", nodes: [] },
  ];
  assert.deepEqual([...historyGraph(st, hist).nodes.keys()], ["c1:legacy", "c2:legacy"]);
});
