import { test } from "node:test";
import assert from "node:assert/strict";
import { MODEL_CHOICES, rowsOf, groupRows, optionsOf, nextOption, cellText, changedRows, setArgs, modelText, LOOP_MIN, LOOP_MAX, PBT_RUNS_MAX, loopRowsOf, stepLoop, tabLabel, changedLoops, loopArgs } from "../model.js";

const EFFORTS = ["low", "medium", "high", "xhigh", "max"];
const settings = () => ({
  modelsFile: { default: { model: "sonnet", effort: "medium" }, roles: { plan: { model: "opus" }, proof: { effort: "low" } } },
  modelRoles: ["plan", "proof", "commit", "chat"],
  efforts: EFFORTS,
});

test("rowsOf: the default row first, then each role with the values of its own", () => {
  assert.deepEqual(rowsOf(settings()), [
    { role: "default", model: "sonnet", effort: "medium" },
    { role: "plan", model: "opus", effort: "" },
    { role: "proof", model: "", effort: "low" },
    { role: "commit", model: "", effort: "" },
    { role: "chat", model: "", effort: "" },
  ]);
  assert.deepEqual(rowsOf({}), [{ role: "default", model: "", effort: "" }]);
  assert.deepEqual(rowsOf(null), [{ role: "default", model: "", effort: "" }]);
});

test("groupRows: pins default and groups all forge roles by step, putting unknown roles in OTHER", () => {
  const allRoles = [
    "questions", "fact", "explore",
    "model", "audit", "laws", "proof",
    "plan",
    "code", "fix", "review", "commit",
    "coordinator", "chat", "custom",
  ];
  const rows = rowsOf({ modelsFile: { default: { model: "haiku" } }, modelRoles: allRoles });
  const { defaultRow, groups } = groupRows(rows);
  assert.equal(defaultRow, rows[0]);
  assert.deepEqual(
    groups.map((g) => [g.id, g.title, g.rows.map((r) => r.role)]),
    [
      ["explore", "EXPLORE", ["questions", "fact", "explore"]],
      ["prove", "PROVE", ["model", "audit", "laws", "proof"]],
      ["plan", "PLAN", ["plan"]],
      ["execute", "EXECUTE", ["code", "fix", "review", "commit"]],
      ["other", "OTHER", ["coordinator", "chat", "custom"]],
    ],
  );
});

test("groupRows: omits empty groups and handles missing default or null input", () => {
  const subset = rowsOf({ modelsFile: { default: { model: "sonnet" } }, modelRoles: ["plan", "future"] });
  const { defaultRow, groups } = groupRows(subset);
  assert.equal(defaultRow?.role, "default");
  assert.deepEqual(
    groups.map((g) => [g.id, g.rows.map((r) => r.role)]),
    [["plan", ["plan"]], ["other", ["future"]]],
  );
  assert.deepEqual(groupRows(rowsOf({})), { defaultRow: { role: "default", model: "", effort: "" }, groups: [] });
  assert.deepEqual(groupRows(null), { defaultRow: null, groups: [] });
});

test("optionsOf: a role cell can be empty, and the model of the default row cannot", () => {
  const [def, plan] = rowsOf(settings());
  assert.deepEqual(optionsOf(def, "model", EFFORTS, def.model), MODEL_CHOICES);
  assert.deepEqual(optionsOf(def, "effort", EFFORTS, def.effort), ["", ...EFFORTS]);
  assert.deepEqual(optionsOf(plan, "model", EFFORTS, plan.model), ["", ...MODEL_CHOICES]);
  assert.deepEqual(optionsOf(plan, "effort", EFFORTS, plan.effort), ["", ...EFFORTS]);
});

test("optionsOf: a full model name of the file stays a choice", () => {
  const row = { role: "plan", model: "claude-opus-5-5", effort: "" };
  assert.deepEqual(optionsOf(row, "model", EFFORTS, row.model), ["", ...MODEL_CHOICES, "claude-opus-5-5"]);
});

test("nextOption steps through the options and starts again at the end", () => {
  const options = ["", "low", "high"];
  assert.equal(nextOption(options, ""), "low");
  assert.equal(nextOption(options, "low"), "high");
  assert.equal(nextOption(options, "high"), "");
  assert.equal(nextOption(options, "gone"), "");
  assert.equal(nextOption([], "x"), "x");
});

test("cellText: an empty cell says what the row gets", () => {
  const rows = rowsOf(settings());
  const by = (role) => rows.find((r) => r.role === role);
  assert.equal(cellText(by("plan"), "model", rows), "opus");
  assert.equal(cellText(by("plan"), "effort", rows), "default (medium)");
  assert.equal(cellText(by("proof"), "model", rows), "default (sonnet)");
  assert.equal(cellText(by("chat"), "model", rows), "your default");
  assert.equal(cellText(by("default"), "effort", rows), "medium");
  const bare = rowsOf({ modelsFile: { default: { model: "sonnet" } }, modelRoles: ["plan"] });
  assert.equal(cellText(bare[0], "effort", bare), "none");
  assert.equal(cellText(bare[1], "effort", bare), "default (none)");
});

test("changedRows gives only the rows that differ from the loaded ones", () => {
  const loaded = rowsOf(settings());
  const edited = loaded.map((r) => ({ ...r }));
  assert.deepEqual(changedRows(loaded, edited), []);
  edited[1].effort = "high";
  edited[4].model = "fable";
  assert.deepEqual(changedRows(loaded, edited), [
    { role: "plan", model: "opus", effort: "high" },
    { role: "chat", model: "fable", effort: "" },
  ]);
});

test("setArgs: the word default takes a value away, and the default row keeps its model", () => {
  assert.deepEqual(setArgs({ role: "plan", model: "opus", effort: "high" }), ["models", "set", "plan", "--model", "opus", "--effort", "high"]);
  assert.deepEqual(setArgs({ role: "plan", model: "", effort: "" }), ["models", "set", "plan", "--model", "default", "--effort", "default"]);
  assert.deepEqual(setArgs({ role: "default", model: "sonnet", effort: "" }), ["models", "set", "default", "--model", "sonnet", "--effort", "default"]);
  assert.deepEqual(setArgs({ role: "default", model: "", effort: "low" }), ["models", "set", "default", "--effort", "low"]);
});

test("modelText: the model and the effort of a role on one line", () => {
  assert.equal(modelText({ model: "opus", effort: "high" }), "opus · effort high");
  assert.equal(modelText({ model: "sonnet" }), "sonnet");
  assert.equal(modelText({ effort: "low" }), "default · effort low");
  assert.equal(modelText({}), "not set");
  assert.equal(modelText("sonnet"), "sonnet");
});

test("loopRowsOf: one row for each key of loopKeys, in that order, with the number of the loops file", () => {
  const s = { loopKeys: ["explore.factRounds", "audit.rounds", "parallel"], loops: { parallel: 4, "audit.rounds": 2, "explore.factRounds": 3, other: 9 } };
  assert.deepEqual(loopRowsOf(s), [
    { key: "explore.factRounds", value: 3 },
    { key: "audit.rounds", value: 2 },
    { key: "parallel", value: 4 },
  ]);
  assert.deepEqual(loopRowsOf({}), []);
  assert.deepEqual(loopRowsOf(null), []);
});

test("stepLoop: one up or one down, and proof.pbtMinRuns steps by 100 up to 10000", () => {
  assert.equal(stepLoop(2, 1), 3);
  assert.equal(stepLoop(2, -1), 1);
  assert.equal(stepLoop(LOOP_MIN, -1), LOOP_MIN);
  assert.equal(stepLoop(LOOP_MAX, 1), LOOP_MAX);
  assert.equal(stepLoop(1000, 1, "proof.pbtMinRuns"), 1100);
  assert.equal(stepLoop(1000, -1, "proof.pbtMinRuns"), 900);
  assert.equal(stepLoop(50, -1, "proof.pbtMinRuns"), LOOP_MIN);
  assert.equal(stepLoop(PBT_RUNS_MAX, 1, "proof.pbtMinRuns"), PBT_RUNS_MAX);
});

test("tabLabel: shows unsaved change count only when positive", () => {
  assert.equal(tabLabel("Models", 0), "Models");
  assert.equal(tabLabel("Loop limits", 2), "Loop limits (2)");
});

test("changedLoops and loopArgs: only a row with a new number is written, as forge loops set", () => {
  const loaded = [{ key: "audit.rounds", value: 2 }, { key: "parallel", value: 4 }];
  const edited = [{ key: "audit.rounds", value: 3 }, { key: "parallel", value: 4 }];
  assert.deepEqual(changedLoops(loaded, edited), [{ key: "audit.rounds", value: 3 }]);
  assert.deepEqual(changedLoops(loaded, loaded), []);
  assert.deepEqual(loopArgs({ key: "audit.rounds", value: 3 }), ["loops", "set", "audit.rounds", "3"]);
});
