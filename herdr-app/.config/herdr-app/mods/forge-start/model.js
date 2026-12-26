// forge-start: pure helpers for the start dialog. No herdr import, so the tests run in plain node.

// forge-start: pure helpers for pasting a clipboard image into a forge run. These three helpers are copies of forge-refs:
// PASTE_SCRIPT from forge-refs/main.js:16-28, pasteName from forge-refs/model.js:184-193 (with pad2), and pasteLine from
// forge-refs/model.js:226-229. forge-start does not import from ../forge-refs/.

// Writes the clipboard PNG to the file path in argv. The file is closed and removed again when the write fails.
export const PASTE_SCRIPT = `on run argv
set f to open for access (POSIX file (item 1 of argv)) with write permission
try
set eof f to 0
write (the clipboard as «class PNGf») to f
close access f
on error errMsg number errNum
try
close access f
end try
error errMsg number errNum
end try
end run`;

function pad2(n) {
  return String(n).padStart(2, "0");
}

/** The file name for a pasted image: pasted-YYYYMMDD-HHMMSS.png, from the local time of `date`. */
export function pasteName(date) {
  const day = `${date.getFullYear()}${pad2(date.getMonth() + 1)}${pad2(date.getDate())}`;
  const time = `${pad2(date.getHours())}${pad2(date.getMinutes())}${pad2(date.getSeconds())}`;
  return `pasted-${day}-${time}.png`;
}

/** The path when the copy command exited with code 0, else null. The panel adds a form line only for a path. */
export function pasteLine(code, path) {
  return code === 0 ? path : null;
}

/** The slug of a goal: its first four words, lower case, joined by "-". "run" when no word is left. */
export function slugOf(goal) {
  return goal.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").split("-").slice(0, 4).join("-") || "run";
}

/** The request file text: front matter with branch, repos and refs, then the goal. One writer, read back by parseRequest. */
export function requestText({ branch, repos = [], refs = [], goal }) {
  const repoLines = repos.length ? `repos:\n${repos.map((x) => `  - ${x}`).join("\n")}\n` : "";
  const refLines = refs.length ? `refs:\n${refs.map((x) => `  - ${x}`).join("\n")}\n` : "";
  return `---\nbranch: ${branch || "none"}\n${repoLines}${refLines}---\n${goal}\n`;
}

/** Reads the text of requestText back. A text without front matter is all goal. */
export function parseRequest(text) {
  const lines = text.split("\n");
  const end = lines[0] === "---" ? lines.indexOf("---", 1) : -1;
  if (end < 0) return { branch: "", repos: [], refs: [], goal: text.trim() };
  let branch = "";
  const repos = [];
  const refs = [];
  let list = null;
  for (const line of lines.slice(1, end)) {
    if (line.startsWith("branch:")) {
      const value = line.slice("branch:".length).trim();
      branch = value === "none" ? "" : value;
      list = null;
    } else if (line === "repos:") {
      list = repos;
    } else if (line === "refs:") {
      list = refs;
    } else if (list && line.startsWith("  - ")) {
      list.push(line.slice("  - ".length));
    }
  }
  let goal = lines.slice(end + 1).join("\n");
  if (goal.endsWith("\n")) goal = goal.slice(0, -1);
  return { branch, repos, refs, goal };
}

/** True when a draft can be saved: a space and a repo are picked, and the goal is not blank. */
export function canSaveDraft({ space, repo, goal }) {
  return Boolean(space && repo && goal.trim());
}

/** The file for a draft. A bound file is kept, so later saves rewrite the same draft. Else a new name: slug plus suffix. */
export function draftFile(dir, bound, goal, suffix) {
  return typeof bound === "string" && bound ? bound : `${dir}/${slugOf(goal)}-${suffix}.md`;
}

/** The drafts to show: each file with its parsed request and a title (the goal's first line). Blank goals are dropped. */
export function draftRows(entries) {
  const rows = [];
  for (const { file, text } of entries) {
    const request = parseRequest(text);
    if (!request.goal.trim()) continue;
    rows.push({ file, text, title: request.goal.split("\n")[0], ...request });
  }
  return rows;
}

/** The draft file to delete after a Start: only when Start worked and the draft was bound. Else null. */
export function draftToRemove(bound, ok) {
  return ok && typeof bound === "string" && bound ? bound : null;
}

/** Saves a draft file. Resolves "Draft saved." only after the file reads back as the same text. io: { mkdir, write, rm, read }. */
export async function saveDraftFile(io, { dir, file, text, expected }) {
  await io.mkdir(dir);
  await io.write(file, text, expected);
  const back = await io.read(file).catch(() => null);
  if (back !== text) throw new Error("The draft file was not written: " + file);
  return "Draft saved.";
}

/** Deletes a draft file. Resolves only when the file is gone. A read that fails or returns null counts as gone. */
export async function deleteDraftFile(io, file) {
  await io.rm(file);
  const back = await io.read(file).catch(() => null);
  if (back !== null) throw new Error("Could not delete the draft: " + file);
}

/** Removes the bound draft after a Start that worked. Never throws: a failed delete does not block the run. */
export async function removeDraftAfterStart(io, bound, ok) {
  const file = draftToRemove(bound, ok);
  if (!file) return;
  await io.rm(file).catch(() => {});
}

/** The references in the field text: one per line, each trimmed, blank lines and repeats dropped, in order. */
export function parseRefs(text) {
  const refs = [];
  for (const line of text.split("\n")) {
    const ref = line.trim();
    if (ref && !refs.includes(ref)) refs.push(ref);
  }
  return refs;
}

/**
 * The argument list of `forge start`. A repo run with no branch starts --here; a repo run with a branch uses --branch;
 * a workspace run always has a branch (see startBlocked), so it gets no --here. Each repo is one --repo.
 * explore is "auto" or "me". space is added only when set. Each reference is one --ref, after the other flags.
 */
export function startArgs({ file, workspace = false, branch = "", repos = [], explore = "auto", space = "", refs = [] }) {
  const name = branch.trim();
  const where = name ? ["--branch", name] : workspace ? [] : ["--here"];
  const repoArgs = repos.flatMap((r) => ["--repo", r]);
  const spaceArgs = space ? ["--space", space] : [];
  const refArgs = refs.flatMap((r) => ["--ref", r]);
  return ["start", file, ...where, ...repoArgs, "--explore", explore, ...spaceArgs, ...refArgs];
}

/**
 * The argument list of `forge begin` for an existing 0-round run, using `--run` instead of `--space`.
 */
export function beginArgs({ run, file, workspace = false, branch = "", repos = [], explore = "auto", refs = [] }) {
  const name = branch.trim();
  const where = name ? ["--branch", name] : workspace ? [] : ["--here"];
  const repoArgs = repos.flatMap((r) => ["--repo", r]);
  const refArgs = refs.flatMap((r) => ["--ref", r]);
  return ["begin", "--run", run, file, ...where, ...repoArgs, "--explore", explore, ...refArgs];
}

/**
 * Returns `forge models set --run <runDir>` argument arrays for each role that has at least one non-empty override field.
 */
export function overrideSetArgs(runDir, overrides) {
  const out = [];
  const entries = Object.entries(overrides ?? {}).sort(([a], [b]) => (a === "default" ? -1 : b === "default" ? 1 : 0));
  for (const [role, o] of entries) {
    if (!o || (!o.agent && !o.model && !o.effort)) continue;
    const args = ["models", "set", "--run", runDir, role];
    if (o.agent) args.push("--agent", o.agent);
    if (o.model) args.push("--model", o.model);
    if (o.effort) args.push("--effort", o.effort);
    out.push(args);
  }
  return out;
}

/** The reason Start is off, or null when Start can run. A workspace run needs a branch name. */
export function startBlocked({ workspace = false, branch = "" }) {
  return workspace && !branch.trim() ? "A workspace run needs a branch name. Type one above." : null;
}

/**
 * The branch text of a run row. A workspace run shows its repos: the one branch they all share, or
 * `workspace · <n> branches` when they differ, and the run branch only when no repo has one (else `workspace`).
 * Any other run shows its run branch, or `none` when it has none.
 * A copy of forge-runs/spaces.js branchText: forge-start does not import from ../forge-runs/.
 */
export function branchText(run, none) {
  if (run.mode !== "workspace") return run.branch || none;
  const branches = new Set((run.repos ?? []).map((r) => r.branch).filter(Boolean));
  if (branches.size === 0) return run.branch || "workspace";
  if (branches.size === 1) return [...branches][0];
  return `workspace · ${branches.size} branches`;
}

/**
 * One line for a person: the model and the effort of a role, as `forge settings --json` gives them in `models`.
 * A copy of forge-models/model.js modelText: forge-start does not import from ../forge-models/.
 */
export function modelText(choice) {
  if (typeof choice === "string") return choice;
  const agent = String(choice?.agent ?? "");
  const model = String(choice?.model ?? "");
  const effort = String(choice?.effort ?? "");
  const parts = [];
  if (agent) parts.push(agent);
  if (model) parts.push(model);
  else if (effort) parts.push("default");
  if (effort) parts.push(`effort ${effort}`);
  return parts.length ? parts.join(" · ") : "not set";
}
