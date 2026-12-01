/**
 * Review logic for the pr-review section.
 *
 * Every function here is pure. The runner runs the commands and reads the files.
 */

export const FIRST_MESSAGE = "Read ./brief.md and follow it.";
export const AGENT_GONE = "the agent stopped without a result";

const NO_SLACK_STEP = "3. Do not post to Slack: this PR has no Slack thread.";
const SLACK_STEP =
  '3. Post the recap to the Slack thread in the "Chat recap" format. Reply in the thread, not in the channel. Do not ask before you post.';
const SHA_PATTERN = /^[0-9a-f]{7,40}$/;
const VERDICTS = ["approve", "request_changes", "comment"];

/** The review folder of a PR. */
export function reviewDir(root, pr) {
  return `${root}/reviews/${pr.owner}/${pr.repo}-${pr.number}`;
}

/** True only when the path is below the root and has no `..` segment. */
export function insideRoot(root, path) {
  if (typeof path !== "string" || typeof root !== "string") return false;
  if (path.split("/").includes("..")) return false;
  const clean = path.replace(/\/{2,}/g, "/");
  const base = root.replace(/\/+$/, "");
  return clean.startsWith(`${base}/`) && clean.length > base.length + 1;
}

/** The `rm` command for a folder, or an error when the folder is outside the root. */
export function safeRemoveArgs(root, path) {
  if (!insideRoot(root, path)) throw new Error(`refusing to remove a path outside ${root}: ${path}`);
  return ["rm", ["-rf", path]];
}

/** The ordered commands that clone the PR head blobless. */
export function cloneSteps(pr, dir) {
  const repoDir = `${dir}/repo`;
  return [
    { cmd: "gh", args: ["repo", "clone", `${pr.owner}/${pr.repo}`, repoDir, "--", "--filter=blob:none"] },
    { cmd: "git", args: ["fetch", "origin", `pull/${pr.number}/head`], cwd: repoDir },
    { cmd: "git", args: ["checkout", "--detach", "FETCH_HEAD"], cwd: repoDir },
  ];
}

/** The herdr space name of a review. */
export function spaceName(card) {
  return `🔍 ${card.pr.repo} #${card.pr.number} ${card.title}`;
}

/** The brief text of a card. A card without a thread gets no Slack step. */
export function renderReviewBrief(template, card, url) {
  const thread = card.thread_url || "";
  const values = {
    PR: `${card.pr.owner}/${card.pr.repo}#${card.pr.number}`,
    URL: url,
    HEAD_SHA: card.head_sha || "",
    THREAD: thread ? ` · Slack thread: ${thread}` : "",
    SLACK_STEP: thread ? SLACK_STEP : NO_SLACK_STEP,
    SLACK_URL: thread ? "..." : "",
  };
  return template.replace(/\{\{(\w+)\}\}/g, (all, name) => (name in values ? values[name] : all));
}

/** What a `result.json` text says. `null` means the file does not exist. */
export function parseReviewResult(text) {
  if (text === null || text === undefined) return { kind: "none" };
  let data;
  try {
    data = JSON.parse(text);
  } catch {
    return { kind: "invalid" };
  }
  if (!data || typeof data !== "object" || Array.isArray(data)) return { kind: "invalid" };
  if (data.question) return { kind: "asks", question: String(data.question) };
  if (data.error) return { kind: "failed", error: String(data.error) };
  if (VERDICTS.includes(data.verdict) && typeof data.sha === "string" && SHA_PATTERN.test(data.sha)) {
    return { kind: "waiting", verdict: data.verdict, sha: data.sha, review_url: data.review_url || "" };
  }
  return { kind: "invalid" };
}

/** The card patch for a result and the agent state, or null when nothing changes. */
export function reviewStep(result, agentStatus, agentExists) {
  switch (result.kind) {
    case "waiting":
      return {
        step: "waiting", verdict: result.verdict, reviewed_sha: result.sha,
        review_url: result.review_url, question: "", error: "",
      };
    case "asks":
      return { step: "asks", question: result.question };
    case "failed":
      return { step: "failed", error: result.error };
    case "invalid":
      return agentStatus !== "working" ? { step: "failed", error: "the result is not valid" } : null;
    default:
      if (!agentExists) return { step: "failed", error: AGENT_GONE };
      if (agentStatus === "working") return { step: "reviewing" };
      if (["blocked", "idle", "done"].includes(agentStatus)) return { step: "asks" };
      return null;
  }
}

/** True when the patch ends the review, so the runner cleans up. "asks" does not end it. */
export function isFinished(patch) {
  return Boolean(patch) && (patch.step === "waiting" || patch.step === "failed");
}

/** The arguments of `space.close`. A space that the mod did not open keeps its dialog. */
export function closeArgs(owner, id) {
  return owner === "fetch" || owner === "review" ? { id, confirmed: true } : { id };
}

/** True when closing a space of this owner skips the confirmation dialog. */
export function closeConfirmed(owner) {
  return closeArgs(owner, "x").confirmed === true;
}

/** True when the close shows a dialog. */
export function dialogShown(confirmed) {
  return confirmed !== true;
}

/** True when closing a space of this owner shows a dialog. */
export function closeDialog(owner) {
  return dialogShown(closeConfirmed(owner));
}

/** True when the poll must look at a review in this step. */
export function isPolled(step, hasSpace) {
  if (step === "cloning") return Boolean(hasSpace);
  return step === "reviewing" || step === "asks";
}

/** The Claude Code session folder of a review folder. */
export function sessionDir(home, dir) {
  return `${home}/.claude/projects/${dir.replace(/[^A-Za-z0-9]/g, "-")}`;
}

/** The `rm` command for the session folder of a review folder. Never names `.claude.json`. */
export function sessionRemoveArgs(home, dir) {
  if (typeof home !== "string" || typeof dir !== "string" || dir.split("/").includes("..")) {
    throw new Error(`refusing to remove the session folder of: ${dir}`);
  }
  const target = sessionDir(home, dir);
  if (!target.startsWith(`${home}/.claude/projects/-`)) {
    throw new Error(`refusing to remove a path outside ${home}/.claude/projects: ${target}`);
  }
  return ["rm", ["-rf", target]];
}

const trimSlash = (path) => String(path).replace(/\/+$/, "");

/** The worktrees of the review clone for a PR, from the stdout of `herdr worktree list`. */
export function reviewWorktrees(text, cloneDir, pr) {
  let data;
  try {
    data = JSON.parse(text);
  } catch {
    return [];
  }
  const result = data && data.result ? data.result : data;
  const list = Array.isArray(result)
    ? result
    : result && (result.worktrees || result.workspaces);
  if (!Array.isArray(list)) return [];
  const source = (result && !Array.isArray(result) && result.source) || {};
  const defaultMain = source.source_checkout_path || source.repo_root;
  const wanted = [`review/pr-${pr.number}-head`, `review/pr-${pr.number}-base`];
  const out = [];
  for (const item of list) {
    if (!item || typeof item !== "object" || !wanted.includes(item.branch)) continue;
    const main = item.main_checkout || item.repo || defaultMain;
    if (typeof main !== "string" || trimSlash(main) !== trimSlash(cloneDir)) continue;
    const id = item.open_workspace_id || item.workspace_id || item.id || "";
    out.push({ id: String(id), path: String(item.path || "") });
  }
  return out;
}

/** The command that lists the worktrees of a clone. */
export function worktreeListArgs(cloneDir) {
  return ["herdr", ["worktree", "list", "--cwd", cloneDir]];
}

/** The command that removes a worktree workspace. */
export function worktreeRemoveArgs(id) {
  return ["herdr", ["worktree", "remove", "--workspace", id]];
}

/** The patch for a card whose review starts. */
export function startPatch() {
  return { step: "cloning", question: "", error: "", verdict: "" };
}

/** The patch for a card whose review fails to start. */
export function failPatch(error) {
  return { step: "failed", error };
}
