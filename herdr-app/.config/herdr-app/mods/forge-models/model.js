// Pure logic for the forge-models mod: no herdr imports, so `node --test` can load it.
// The data is `forge settings --json`: modelsFile (the models file as it is written), models (each agent role with
// the default of the file filled in), modelRoles (the rows in order), and efforts (the levels a row can have).

/** The model names that a row offers. A full model name that the file has is offered too. */
export const MODEL_CHOICES = ["fable", "opus", "sonnet", "haiku"];

export const DEFAULT_ROW = "default";
const CHAT_ROW = "chat";

/**
 * The rows of the dialog, in order: the default row, then each role. A row is { role, agent, model, effort }, with
 * the values that the row has of its own. "" means that the row has no value of its own: a role then takes the value
 * of the default row, and the default row then names no effort.
 */
export function rowsOf(settings) {
  const file = settings?.modelsFile ?? {};
  const own = file.roles ?? {};
  const agentsFile = settings?.agentsFile ?? {};
  const ownAgents = agentsFile.roles ?? {};
  const row = (role, c, a) => ({
    role,
    agent: String(a ?? ""),
    model: String(c?.model ?? ""),
    effort: String(c?.effort ?? ""),
  });
  return [
    row(DEFAULT_ROW, file.default, agentsFile.default),
    ...(settings?.modelRoles ?? []).map((role) => row(role, own[role], ownAgents[role])),
  ];
}

/** The effective agent of a row: its own agent, or the default row's agent, or "". */
export function effectiveAgent(row, rows = []) {
  return row?.agent || (rows ?? []).find((r) => r.role === DEFAULT_ROW)?.agent || "";
}

/** The step groups of the Models tab, in flow order, with cross-step roles last. */
export const ROLE_GROUPS = [
  { id: "explore", title: "EXPLORE", roles: ["questions", "fact", "explore"] },
  { id: "prove", title: "PROVE", roles: ["model", "audit", "laws", "pbt", "proof", "proof-retry"] },
  { id: "plan", title: "PLAN", roles: ["plan"] },
  { id: "execute", title: "EXECUTE", roles: ["code", "fix", "review", "commit"] },
  { id: "other", title: "OTHER", roles: ["coordinator", "chat"] },
];

/**
 * Splits rows into the pinned default row and the non-empty step groups in ROLE_GROUPS order.
 * Any role not listed in ROLE_GROUPS goes into the OTHER group, keeping its input order.
 */
export function groupRows(rows) {
  let defaultRow = null;
  const byRole = new Map();
  const known = new Set(ROLE_GROUPS.flatMap((g) => g.roles));
  const extra = [];
  for (const row of rows ?? []) {
    if (row.role === DEFAULT_ROW) {
      defaultRow = row;
    } else if (known.has(row.role)) {
      byRole.set(row.role, row);
    } else {
      extra.push(row);
    }
  }
  const groups = [];
  for (const g of ROLE_GROUPS) {
    const items = g.roles.map((r) => byRole.get(r)).filter(Boolean);
    if (g.id === "other") items.push(...extra);
    if (items.length) groups.push({ id: g.id, title: g.title, rows: items });
  }
  return { defaultRow, groups };
}

/** The values a cell can have, in the order that a click steps through them. "" is "no value of its own". */
export function optionsOf(row, field, efforts, current, ctx = {}) {
  let list;
  if (field === "agent") {
    list = [...(ctx?.agents ?? [])];
  } else if (field === "model") {
    const agent = effectiveAgent(row, ctx?.rows ?? []);
    const forAgent = ctx?.agentModels?.[agent];
    list = forAgent?.length ? [...forAgent] : [...MODEL_CHOICES];
  } else {
    list = [...(efforts ?? [])];
  }
  if (current && !list.includes(current)) list.push(current);
  if (row.role !== DEFAULT_ROW && !(row.role === CHAT_ROW && field !== "agent") && ctx?.rows) {
    const base = ctx.rows.find((r) => r.role === DEFAULT_ROW)?.[field];
    if (base && row[field] !== base) {
      list = list.filter((v) => v !== base);
    }
  }
  // The default row always has a model (and agent). Every other cell can be empty.
  return row.role === DEFAULT_ROW && (field === "model" || field === "agent") ? list : ["", ...list];
}

/** The value after `current` in the options: a click on a cell steps to it. A value that is not in the list steps to the first one. */
export function nextOption(options, current) {
  if (!options.length) return current;
  return options[(options.indexOf(current) + 1) % options.length];
}

/**
 * Steps one cell of `row` to the next option. When switching `agent`, resets or adapts `row.model` so it stays valid
 * for the new agent.
 */
export function stepRow(row, field, loadedRow, ctx = {}) {
  const prev = row[field];
  const sameAgent = !loadedRow || (row.agent === loadedRow.agent && (row.agent !== "" || row.role === DEFAULT_ROW));
  const current = field === "model" && !sameAgent ? row.model : loadedRow?.[field];
  const next = nextOption(optionsOf(row, field, ctx?.efforts, current, ctx), prev);
  row[field] = next;
  if (field === "agent" && next !== prev) {
    if (row.role === DEFAULT_ROW) {
      const models = ctx?.agentModels?.[next];
      const valid = models?.length ? models : MODEL_CHOICES;
      if (!valid.includes(row.model)) {
        row.model = valid[0] ?? MODEL_CHOICES[0];
      }
    } else {
      row.model = "";
    }
  }
  return next;
}

/**
 * The text of a cell. A value of its own shows as it is. An empty cell of a role shows what the role gets from the
 * default row. An empty cell of the chat shows that claude uses the user's own default. An empty effort of the
 * default row shows that forge sends no effort.
 */
export function cellText(row, field, rows) {
  const value = row[field];
  if (value) return value;
  if (field === "agent") {
    if (row.role === DEFAULT_ROW) return "claude";
    const base = rows.find((r) => r.role === DEFAULT_ROW)?.agent;
    return base ? `${base} (default)` : "default";
  }
  if (row.role === DEFAULT_ROW) return "none";
  if (row.role === CHAT_ROW) return "your default";
  const base = rows.find((r) => r.role === DEFAULT_ROW)?.[field];
  return base ? `${base} (default)` : "none (default)";
}

/** The rows whose agent, model, or effort differ from the loaded ones. */
export function changedRows(loaded, edited) {
  return edited.filter((row) => {
    const was = loaded.find((r) => r.role === row.role);
    return !was || was.agent !== row.agent || was.model !== row.model || was.effort !== row.effort;
  });
}

/**
 * The arguments of `forge models set` for one row. The word "default" takes a value away. The default row always
 * names its model, because the command refuses a default row with no model.
 */
export function setArgs(row) {
  const args = ["models", "set", row.role];
  if (row.agent || (Object.hasOwn(row, "agent") && row.agent !== undefined && row.role !== DEFAULT_ROW)) {
    args.push("--agent", row.agent || "default");
  }
  if (row.model || row.role !== DEFAULT_ROW) args.push("--model", row.model || "default");
  args.push("--effort", row.effort || "default");
  return args;
}

/** One line for a person: the agent, the model, and the effort of a role, as `forge settings --json` gives them in `models`. */
export function modelText(choice) {
  if (typeof choice === "string") return choice;
  const agent = String(choice?.agent ?? "");
  const model = String(choice?.model ?? "");
  const effort = String(choice?.effort ?? "");
  if (!agent && !model && !effort) return "not set";
  const base = !model && !effort ? "" : effort ? `${model || "default"} · effort ${effort}` : model;
  if (agent && base) return `${agent} · ${base}`;
  return agent || base;
}

/** The lowest and the highest number that forge accepts for a loop limit. */
export const LOOP_MIN = 1;
export const LOOP_MAX = 1000;
/** The highest number for the two limits that count random inputs, and the size of one step of each. */
export const PBT_MAX = 100000;
const PBT_STEPS = { "pbt.runs": 1000, "pbt.minHits": 10 };

/** The loop rows of the dialog, in the order of loopKeys: { key, value } with the number that the loops file has. */
export function loopRowsOf(settings) {
  const values = settings?.loops ?? {};
  return (settings?.loopKeys ?? []).map((key) => ({ key, value: Number(values[key]) || 0 }));
}

/** The step size and upper bound of one loop limit key. The limits that count random inputs have bigger steps. */
export function loopBounds(key) {
  if (PBT_STEPS[key]) return { min: LOOP_MIN, max: PBT_MAX, step: PBT_STEPS[key] };
  return { min: LOOP_MIN, max: LOOP_MAX, step: 1 };
}

/** The value of a loop row after a click on minus (by = -1) or plus (by = 1), inside the limits of forge. */
export function stepLoop(value, by, key = "") {
  const { min, max, step } = loopBounds(key);
  return Math.max(min, Math.min(max, (Number(value) || 0) + by * step));
}

/** The label of one settings tab, with its unsaved change count when positive. */
export function tabLabel(title, count) {
  return count > 0 ? `${title} (${count})` : title;
}

/** The loop rows whose number differs from the loaded one. */
export function changedLoops(loaded, edited) {
  return edited.filter((row) => loaded.find((r) => r.key === row.key)?.value !== row.value);
}

/** The arguments of `forge loops set` for one loop row. */
export function loopArgs(row) {
  return ["loops", "set", row.key, String(row.value)];
}

/**
 * Sparse per-run override rows from `forge settings --run <dir> --json`.
 * An empty field ("") means inherited from the run's default row or global config.
 */
export function runRowsOf(settings) {
  const ov = settings?.runOverrides ?? {};
  const m = ov.models ?? {};
  const mRoles = m.roles ?? {};
  const a = ov.agents ?? {};
  const aRoles = a.roles ?? {};
  const row = (role, c, ag) => ({
    role,
    agent: String(ag ?? ""),
    model: String(c?.model ?? ""),
    effort: String(c?.effort ?? ""),
  });
  return [
    row(DEFAULT_ROW, m.default, a.default),
    ...(settings?.modelRoles ?? []).map((role) => row(role, mRoles[role], aRoles[role])),
  ];
}

export function hasRunOverride(row) {
  return Boolean(row?.agent || row?.model || row?.effort);
}

export function hasAnyRunOverride(rows) {
  return (rows ?? []).some(hasRunOverride);
}

/** Effective agent for a role in run-override mode: run role -> run default -> global role -> global default. */
export function effectiveRunAgent(row, runRows = [], globalRows = []) {
  if (row?.agent) return row.agent;
  if (row?.role !== DEFAULT_ROW) {
    const runDef = (runRows ?? []).find((r) => r.role === DEFAULT_ROW)?.agent;
    if (runDef) return runDef;
  }
  const gRow = (globalRows ?? []).find((r) => r.role === row?.role);
  return effectiveAgent(gRow ?? { role: row?.role, agent: "" }, globalRows);
}

/** Display text for a cell in per-run override mode. */
export function cellTextRun(row, field, globalRows = [], runRows = []) {
  if (row?.[field]) return row[field];
  if (row?.role !== DEFAULT_ROW && !(row?.role === CHAT_ROW && field !== "agent")) {
    const runDef = (runRows ?? []).find((r) => r.role === DEFAULT_ROW)?.[field];
    if (runDef) return `${runDef} (run default)`;
  }
  const gRow = (globalRows ?? []).find((r) => r.role === row?.role) ?? { role: row?.role, agent: "", model: "", effort: "" };
  const base = cellText(gRow, field, globalRows);
  return base.includes("(") ? base.replace("(default)", "(global)") : `${base} (global)`;
}

/** Stepping options in per-run mode: "" (inherit global/run default) is always first, including on the default row. */
export function optionsOfRun(row, field, efforts, current, ctx = {}) {
  let list;
  if (field === "agent") {
    list = [...(ctx?.agents ?? [])];
  } else if (field === "model") {
    const agent = effectiveRunAgent(row, ctx?.rows ?? [], ctx?.globalRows ?? []);
    const forAgent = ctx?.agentModels?.[agent];
    list = forAgent?.length ? [...forAgent] : [...MODEL_CHOICES];
  } else {
    list = [...(efforts ?? [])];
  }
  if (current && !list.includes(current)) list.push(current);
  return ["", ...list];
}

/** Steps one cell in per-run override mode. Changing agent resets model to "" if incompatible. */
export function stepRunRow(row, field, loadedRow, ctx = {}) {
  const prev = row[field];
  const sameAgent = !loadedRow || row.agent === loadedRow.agent;
  const current = field === "model" && !sameAgent ? row.model : loadedRow?.[field];
  const next = nextOption(optionsOfRun(row, field, ctx?.efforts, current, ctx), prev);
  row[field] = next;
  if (field === "agent" && next !== prev && row.model) {
    const eff = effectiveRunAgent(row, ctx?.rows ?? [], ctx?.globalRows ?? []);
    const valid = ctx?.agentModels?.[eff]?.length ? ctx.agentModels[eff] : MODEL_CHOICES;
    if (!valid.includes(row.model)) row.model = "";
  }
  return next;
}

/** Arguments of `forge models set --run <dir>` for one row. Empty values pass "global" to clear run overrides. */
export function setRunArgs(runDir, row) {
  return [
    "models", "set", "--run", runDir, row.role,
    "--agent", row.agent || "global",
    "--model", row.model || "global",
    "--effort", row.effort || "global",
  ];
}

/** Arguments of `forge models reset --run <dir> [role]`. */
export function resetRunArgs(runDir, role = "") {
  return role ? ["models", "reset", "--run", runDir, role] : ["models", "reset", "--run", runDir];
}
