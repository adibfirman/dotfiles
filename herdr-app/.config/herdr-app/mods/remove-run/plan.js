export function parsePlan(stdout) {
  let plan;
  try {
    plan = JSON.parse(stdout);
  } catch {
    throw new Error("forge remove --plan gave no plan");
  }
  if (!plan || typeof plan !== "object" || Array.isArray(plan)) {
    throw new Error("forge remove --plan gave no plan");
  }
  return plan;
}

const deletes = (plan) => plan.delete ?? [];
const keeps = (plan) => plan.keep ?? [];
const nameOf = (plan) => plan.title || plan.id;
const plural = (n, word) => `${n} ${word}${n === 1 ? "" : "s"}`;

export const totalChanges = (plan) =>
  deletes(plan).reduce((sum, w) => sum + (w.changes || 0), 0);

export function confirmLabel(plan, busy) {
  if (busy) return "Removing…";
  const n = totalChanges(plan);
  return n === 0 ? "Remove" : `Remove with ${plural(n, "change")}`;
}

export const confirmDanger = (plan) => totalChanges(plan) > 0;

export const enterConfirms = (plan) => totalChanges(plan) === 0;

export function messageLines(plan) {
  const agents = plan.agents?.length ?? 0;
  return [
    nameOf(plan),
    `Remove stops the driver and the ${plural(agents, "live agent")} of the run, closes its forge window, deletes the worktrees listed below, and deletes the run folder ${plan.folder || plan.dir}.`,
    "The branches stay.",
  ];
}

export const deleteRows = (plan) =>
  deletes(plan).map((w) => ({
    path: w.path,
    text: w.changes > 0 ? `${w.path} — ${plural(w.changes, "file")} changed` : w.path,
  }));

export const keepRows = (plan) =>
  keeps(plan).map((w) => ({ path: w.path, reason: w.reason }));

export const removeArgs = (dir, plan) => [
  "remove",
  "--run",
  dir,
  "--yes",
  ...(totalChanges(plan) > 0 ? ["--force"] : []),
];

export const successText = (plan) =>
  `${nameOf(plan)}: stopped, worktrees deleted, run folder deleted. The branches stay.`;

// ---- The clean mode: `forge pr clean` deletes the worktrees of the merged pull requests of a run. The run stays.

// The merged worktrees with uncommitted changes: Clean up keeps them, Delete anyway deletes them and the changes.
export const changedRows = (plan) =>
  deletes(plan).filter((w) => w.changes > 0).map((w) => ({ path: w.path, text: `${w.path} — ${plural(w.changes, "file")} changed` }));

// The number of worktrees that Clean up deletes: the ones with no uncommitted changes.
export const cleanCount = (plan) => deletes(plan).filter((w) => !(w.changes > 0)).length;

export function cleanMessageLines(plan) {
  return [
    nameOf(plan),
    "Clean up deletes the worktrees of the merged pull requests listed below and takes them out of the run. Each one gets a note in the references of the run.",
    "The run, the pull requests and the branches stay.",
  ];
}

export const cleanDeleteRows = (plan) =>
  deletes(plan).map((w) => ({ path: w.path, text: `#${w.pr} ${w.repo} — ${w.path}` }));

export const cleanKeepRows = (plan) =>
  keeps(plan).map((w) => ({ path: w.path || w.repo, reason: w.pr ? `#${w.pr} ${w.reason}` : w.reason }));

export const cleanArgs = (dir, force) => ["pr", "clean", "--run", dir, "--yes", ...(force ? ["--force"] : [])];

// The notification text after a clean up: the count of "cleaned pull request" lines that forge printed.
export function cleanSuccessText(plan, stdout) {
  const n = String(stdout ?? "").split("\n").filter((l) => l.startsWith("cleaned pull request")).length;
  return `${nameOf(plan)}: ${plural(n, "worktree")} of merged pull requests deleted. The run and the branches stay.`;
}
