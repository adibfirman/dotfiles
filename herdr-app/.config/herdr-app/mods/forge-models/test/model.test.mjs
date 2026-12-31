import { test } from "node:test";
import assert from "node:assert/strict";
import { MODEL_CHOICES, rowsOf, runRowsOf, hasRunOverride, hasAnyRunOverride, effectiveRunAgent, cellTextRun, optionsOfRun, stepRunRow, setRunArgs, resetRunArgs, groupRows, effectiveAgent, optionsOf, nextOption, stepRow, cellText, changedRows, setArgs, modelText, LOOP_MIN, LOOP_MAX, PBT_MAX, loopRowsOf, stepLoop, tabLabel, changedLoops, loopArgs } from "../model.js";

const EFFORTS = ["low", "medium", "high", "xhigh", "max"];
const settings = () => ({
  modelsFile: { default: { model: "sonnet", effort: "medium" }, roles: { plan: { model: "opus" }, proof: { effort: "low" } } },
  modelRoles: ["plan", "proof", "commit", "chat"],
  efforts: EFFORTS,
});

test("rowsOf: the default row first, then each role with the values of its own", () => {
  assert.deepEqual(rowsOf(settings()), [
    { role: "default", agent: "", model: "sonnet", effort: "medium" },
    { role: "plan", agent: "", model: "opus", effort: "" },
    { role: "proof", agent: "", model: "", effort: "low" },
    { role: "commit", agent: "", model: "", effort: "" },
    { role: "chat", agent: "", model: "", effort: "" },
  ]);
  assert.deepEqual(rowsOf({ ...settings(), agentsFile: { default: "claude", roles: { plan: "agy" } } }), [
    { role: "default", agent: "claude", model: "sonnet", effort: "medium" },
    { role: "plan", agent: "agy", model: "opus", effort: "" },
    { role: "proof", agent: "", model: "", effort: "low" },
    { role: "commit", agent: "", model: "", effort: "" },
    { role: "chat", agent: "", model: "", effort: "" },
  ]);
  assert.deepEqual(rowsOf({}), [{ role: "default", agent: "", model: "", effort: "" }]);
  assert.deepEqual(rowsOf(null), [{ role: "default", agent: "", model: "", effort: "" }]);
});

test("groupRows: pins default and groups all forge roles by step, putting unknown roles in OTHER", () => {
  const allRoles = [
    "questions", "fact", "explore",
    "model", "audit", "laws", "pbt", "proof", "proof-retry",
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
      ["prove", "PROVE", ["model", "audit", "laws", "pbt", "proof", "proof-retry"]],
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
  assert.deepEqual(groupRows(rowsOf({})), { defaultRow: { role: "default", agent: "", model: "", effort: "" }, groups: [] });
  assert.deepEqual(groupRows(null), { defaultRow: null, groups: [] });
});

test("effectiveAgent: returns own agent or default row agent", () => {
  const rows = [
    { role: "default", agent: "claude", model: "sonnet", effort: "" },
    { role: "plan", agent: "agy", model: "gemini-4-neon-medium", effort: "" },
    { role: "proof", agent: "", model: "", effort: "" },
  ];
  assert.equal(effectiveAgent(rows[0], rows), "claude");
  assert.equal(effectiveAgent(rows[1], rows), "agy");
  assert.equal(effectiveAgent(rows[2], rows), "claude");
  assert.equal(effectiveAgent({ role: "proof", agent: "" }, []), "");
});

test("optionsOf: a role cell can be empty, and the model of the default row cannot", () => {
  const [def, plan] = rowsOf(settings());
  assert.deepEqual(optionsOf(def, "model", EFFORTS, def.model), MODEL_CHOICES);
  assert.deepEqual(optionsOf(def, "effort", EFFORTS, def.effort), ["", ...EFFORTS]);
  assert.deepEqual(optionsOf(plan, "model", EFFORTS, plan.model), ["", ...MODEL_CHOICES]);
  assert.deepEqual(optionsOf(plan, "effort", EFFORTS, plan.effort), ["", ...EFFORTS]);
});

test("optionsOf: supports agent options and per-agent model choices", () => {
  const rows = [
    { role: "default", agent: "claude", model: "sonnet", effort: "" },
    { role: "plan", agent: "agy", model: "gemini-4-neon-medium", effort: "" },
    { role: "proof", agent: "", model: "", effort: "" },
  ];
  const ctx = {
    rows,
    agents: ["claude", "agy"],
    agentModels: {
      claude: ["opus", "sonnet"],
      agy: ["gemini-4-neon-medium", "gemini-4-flash"],
    },
  };
  assert.deepEqual(optionsOf(rows[0], "agent", EFFORTS, rows[0].agent, ctx), ["claude", "agy"]);
  assert.deepEqual(optionsOf(rows[1], "agent", EFFORTS, rows[1].agent, ctx), ["", "agy"]);
  assert.deepEqual(optionsOf({ role: "plan", agent: "codex" }, "agent", EFFORTS, "codex", ctx), ["", "agy", "codex"]);

  assert.deepEqual(optionsOf(rows[0], "model", EFFORTS, rows[0].model, ctx), ["opus", "sonnet"]);
  assert.deepEqual(optionsOf(rows[1], "model", EFFORTS, rows[1].model, ctx), ["", "gemini-4-neon-medium", "gemini-4-flash"]);
  assert.deepEqual(optionsOf(rows[2], "model", EFFORTS, rows[2].model, ctx), ["", "opus"]);
  assert.deepEqual(optionsOf(rows[2], "model", EFFORTS, "custom-model", ctx), ["", "opus", "custom-model"]);
});

test("optionsOf: a full model name of the file stays a choice", () => {
  const row = { role: "plan", model: "claude-opus-5-5", effort: "" };
  assert.deepEqual(optionsOf(row, "model", EFFORTS, row.model), ["", ...MODEL_CHOICES, "claude-opus-5-5"]);
});

test("optionsOf: excludes inherited default from explicit list on role rows so clicking never hits default twice", () => {
  const rows = [
    { role: "default", agent: "agy", model: "haiku", effort: "medium" },
    { role: "plan", agent: "", model: "", effort: "" },
    { role: "proof", agent: "agy", model: "haiku", effort: "medium" },
    { role: "chat", agent: "", model: "", effort: "" },
  ];
  const ctx = {
    rows,
    agents: ["claude", "agy"],
    agentModels: {
      agy: ["haiku", "sonnet"],
    },
  };
  assert.deepEqual(optionsOf(rows[1], "agent", EFFORTS, "", ctx), ["", "claude"]);
  assert.deepEqual(optionsOf(rows[1], "model", EFFORTS, "", ctx), ["", "sonnet"]);
  assert.deepEqual(optionsOf(rows[1], "effort", EFFORTS, "", ctx), ["", "low", "high", "xhigh", "max"]);

  // When a role row explicitly holds the default value, keep it in options so nextOption can step past it.
  assert.deepEqual(optionsOf(rows[2], "agent", EFFORTS, "agy", ctx), ["", "claude", "agy"]);
  assert.deepEqual(optionsOf(rows[2], "model", EFFORTS, "haiku", ctx), ["", "haiku", "sonnet"]);
  assert.deepEqual(optionsOf(rows[2], "effort", EFFORTS, "medium", ctx), ["", ...EFFORTS]);

  // Chat row keeps all model and effort options, and excludes inherited default agent.
  assert.deepEqual(optionsOf(rows[3], "agent", EFFORTS, "", ctx), ["", "claude"]);
  assert.deepEqual(optionsOf(rows[3], "model", EFFORTS, "", ctx), ["", "haiku", "sonnet"]);
  assert.deepEqual(optionsOf(rows[3], "effort", EFFORTS, "", ctx), ["", ...EFFORTS]);
});

test("nextOption steps through the options and starts again at the end", () => {
  const options = ["", "low", "high"];
  assert.equal(nextOption(options, ""), "low");
  assert.equal(nextOption(options, "low"), "high");
  assert.equal(nextOption(options, "high"), "");
  assert.equal(nextOption(options, "gone"), "");
  assert.equal(nextOption([], "x"), "x");
});

test("stepRow: stepping agent resets model on role rows and adapts model on default row", () => {
  const ctx = {
    efforts: EFFORTS,
    agents: ["claude", "agy"],
    agentModels: {
      claude: ["opus", "sonnet"],
      agy: ["gemini-4-neon-medium", "gemini-4-flash"],
    },
  };
  const def = { role: "default", agent: "claude", model: "sonnet", effort: "medium" };
  const loadedDef = { ...def };
  stepRow(def, "agent", loadedDef, { ...ctx, rows: [def] });
  assert.deepEqual(def, { role: "default", agent: "agy", model: "gemini-4-neon-medium", effort: "medium" });

  // Keeps model on default row when the new agent supports it.
  const defShared = { role: "default", agent: "claude", model: "shared", effort: "" };
  stepRow(defShared, "agent", defShared, {
    agents: ["claude", "agy"],
    agentModels: { claude: ["shared"], agy: ["gemini", "shared"] },
  });
  assert.equal(defShared.agent, "agy");
  assert.equal(defShared.model, "shared");

  // Role row resets model to "" when switching agent.
  const plan = { role: "plan", agent: "", model: "opus", effort: "" };
  const loadedPlan = { ...plan };
  stepRow(plan, "agent", loadedPlan, { ...ctx, rows: [def, plan] });
  assert.deepEqual(plan, { role: "plan", agent: "claude", model: "", effort: "" });
});

test("stepRow: after switching agent from claude to agy, stepping model cycles only through agy models", () => {
  const ctx = {
    efforts: EFFORTS,
    agents: ["claude", "agy"],
    agentModels: {
      claude: ["opus", "sonnet"],
      agy: ["gemini-4-neon-medium", "gemini-4-flash"],
    },
  };
  const def = { role: "default", agent: "claude", model: "sonnet", effort: "" };
  const row = { role: "plan", agent: "claude", model: "opus", effort: "" };
  const loadedRow = { ...row };
  const rowCtx = { ...ctx, rows: [def, row] };

  stepRow(row, "agent", loadedRow, rowCtx);
  assert.equal(row.agent, "agy");
  assert.equal(row.model, "");

  const seen = [];
  for (let i = 0; i < 4; i++) {
    seen.push(stepRow(row, "model", loadedRow, rowCtx));
  }
  assert.deepEqual(seen, ["gemini-4-neon-medium", "gemini-4-flash", "", "gemini-4-neon-medium"]);
  assert.equal(seen.includes("opus"), false);
});

test("cellText: an empty cell says what the row gets", () => {
  const rows = rowsOf(settings());
  const by = (role) => rows.find((r) => r.role === role);
  assert.equal(cellText(by("plan"), "model", rows), "opus");
  assert.equal(cellText(by("plan"), "effort", rows), "medium (default)");
  assert.equal(cellText(by("proof"), "model", rows), "sonnet (default)");
  assert.equal(cellText(by("chat"), "model", rows), "your default");
  assert.equal(cellText(by("default"), "effort", rows), "medium");
  assert.equal(cellText(by("default"), "agent", rows), "claude");
  assert.equal(cellText(by("plan"), "agent", rows), "default");
  assert.equal(cellText(by("chat"), "agent", rows), "default");
  const bare = rowsOf({ modelsFile: { default: { model: "sonnet" } }, modelRoles: ["plan"] });
  assert.equal(cellText(bare[0], "effort", bare), "none");
  assert.equal(cellText(bare[1], "effort", bare), "none (default)");

  const withAgent = rowsOf({ ...settings(), agentsFile: { default: "agy", roles: { plan: "claude" } } });
  const byA = (role) => withAgent.find((r) => r.role === role);
  assert.equal(cellText(byA("default"), "agent", withAgent), "agy");
  assert.equal(cellText(byA("plan"), "agent", withAgent), "claude");
  assert.equal(cellText(byA("proof"), "agent", withAgent), "agy (default)");
  assert.equal(cellText(byA("chat"), "agent", withAgent), "agy (default)");
});

test("changedRows gives only the rows that differ from the loaded ones", () => {
  const loaded = rowsOf(settings());
  const edited = loaded.map((r) => ({ ...r }));
  assert.deepEqual(changedRows(loaded, edited), []);
  edited[1].effort = "high";
  edited[2].agent = "agy";
  edited[4].model = "fable";
  assert.deepEqual(changedRows(loaded, edited), [
    { role: "plan", agent: "", model: "opus", effort: "high" },
    { role: "proof", agent: "agy", model: "", effort: "low" },
    { role: "chat", agent: "", model: "fable", effort: "" },
  ]);
});

test("setArgs: the word default takes a value away, and the default row keeps its model", () => {
  assert.deepEqual(setArgs({ role: "plan", model: "opus", effort: "high" }), ["models", "set", "plan", "--model", "opus", "--effort", "high"]);
  assert.deepEqual(setArgs({ role: "plan", model: "", effort: "" }), ["models", "set", "plan", "--model", "default", "--effort", "default"]);
  assert.deepEqual(setArgs({ role: "default", model: "sonnet", effort: "" }), ["models", "set", "default", "--model", "sonnet", "--effort", "default"]);
  assert.deepEqual(setArgs({ role: "default", model: "", effort: "low" }), ["models", "set", "default", "--effort", "low"]);

  assert.deepEqual(setArgs({ role: "plan", agent: "agy", model: "gemini-4-neon-medium", effort: "high" }), ["models", "set", "plan", "--agent", "agy", "--model", "gemini-4-neon-medium", "--effort", "high"]);
  assert.deepEqual(setArgs({ role: "plan", agent: "", model: "", effort: "" }), ["models", "set", "plan", "--agent", "default", "--model", "default", "--effort", "default"]);
  assert.deepEqual(setArgs({ role: "default", agent: "agy", model: "gemini-4-neon-medium", effort: "" }), ["models", "set", "default", "--agent", "agy", "--model", "gemini-4-neon-medium", "--effort", "default"]);
  assert.deepEqual(setArgs({ role: "default", agent: "", model: "sonnet", effort: "" }), ["models", "set", "default", "--model", "sonnet", "--effort", "default"]);
});

test("modelText: the agent, model, and effort of a role on one line", () => {
  assert.equal(modelText({ model: "opus", effort: "high" }), "opus · effort high");
  assert.equal(modelText({ model: "sonnet" }), "sonnet");
  assert.equal(modelText({ effort: "low" }), "default · effort low");
  assert.equal(modelText({ agent: "agy", model: "gemini-4-neon-medium", effort: "high" }), "agy · gemini-4-neon-medium · effort high");
  assert.equal(modelText({ agent: "claude", model: "sonnet" }), "claude · sonnet");
  assert.equal(modelText({ agent: "agy", effort: "low" }), "agy · default · effort low");
  assert.equal(modelText({ agent: "agy" }), "agy");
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

test("stepLoop: one up or one down, and the two limits of the random tests have bigger steps and a higher maximum", () => {
  assert.equal(stepLoop(2, 1), 3);
  assert.equal(stepLoop(2, -1), 1);
  assert.equal(stepLoop(LOOP_MIN, -1), LOOP_MIN);
  assert.equal(stepLoop(LOOP_MAX, 1), LOOP_MAX);
  assert.equal(stepLoop(20000, 1, "pbt.runs"), 21000);
  assert.equal(stepLoop(500, -1, "pbt.runs"), LOOP_MIN);
  assert.equal(stepLoop(PBT_MAX, 1, "pbt.runs"), PBT_MAX);
  assert.equal(stepLoop(100, -1, "pbt.minHits"), 90);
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

test("runRowsOf and hasRunOverride: reads sparse per-run overrides only", () => {
  const s = {
    ...settings(),
    runOverrides: {
      models: { default: { effort: "high" }, roles: { plan: { model: "haiku" } } },
      agents: { roles: { plan: "agy" } },
    },
  };
  const rows = runRowsOf(s);
  assert.deepEqual(rows, [
    { role: "default", agent: "", model: "", effort: "high" },
    { role: "plan", agent: "agy", model: "haiku", effort: "" },
    { role: "proof", agent: "", model: "", effort: "" },
    { role: "commit", agent: "", model: "", effort: "" },
    { role: "chat", agent: "", model: "", effort: "" },
  ]);
  assert.equal(hasRunOverride(rows[0]), true);
  assert.equal(hasRunOverride(rows[1]), true);
  assert.equal(hasRunOverride(rows[2]), false);
  assert.equal(hasAnyRunOverride(rows), true);
  assert.equal(hasAnyRunOverride(runRowsOf(settings())), false);
});

test("cellTextRun, optionsOfRun, stepRunRow, setRunArgs, resetRunArgs", () => {
  const gSettings = {
    ...settings(),
    agentsFile: { default: "claude", roles: {} },
    agents: ["agy", "claude"],
    agentModels: { agy: ["gemini-4-neon-high"], claude: ["opus", "sonnet", "haiku"] },
  };
  const globalRows = rowsOf(gSettings);
  const runRows = runRowsOf({
    ...gSettings,
    runOverrides: {
      models: { default: { model: "opus" }, roles: { plan: { effort: "high" } } },
      agents: { roles: { plan: "agy" } },
    },
  });
  assert.equal(cellTextRun(runRows[0], "model", globalRows, runRows), "opus");
  assert.equal(cellTextRun(runRows[0], "agent", globalRows, runRows), "claude (global)");
  assert.equal(cellTextRun(runRows[2], "model", globalRows, runRows), "opus (run default)");
  assert.equal(cellTextRun(runRows[4], "model", globalRows, runRows), "your default (global)");
  assert.equal(effectiveRunAgent(runRows[1], runRows, globalRows), "agy");
  assert.deepEqual(optionsOfRun(runRows[0], "model", EFFORTS, "", { agents: gSettings.agents, agentModels: gSettings.agentModels, rows: runRows, globalRows }), ["", "opus", "sonnet", "haiku"]);

  const row = { role: "plan", agent: "agy", model: "gemini-4-neon-high", effort: "" };
  stepRunRow(row, "agent", { ...row }, { efforts: EFFORTS, agents: gSettings.agents, agentModels: gSettings.agentModels, rows: [runRows[0], row], globalRows });
  assert.equal(row.agent, "claude");
  assert.equal(row.model, "");

  assert.deepEqual(setRunArgs("/runs/r1", { role: "plan", agent: "agy", model: "", effort: "high" }), [
    "models", "set", "--run", "/runs/r1", "plan", "--agent", "agy", "--model", "global", "--effort", "high",
  ]);
  assert.deepEqual(resetRunArgs("/runs/r1"), ["models", "reset", "--run", "/runs/r1"]);
  assert.deepEqual(resetRunArgs("/runs/r1", "plan"), ["models", "reset", "--run", "/runs/r1", "plan"]);
});
