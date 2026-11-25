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

/** True when the patch ends the review, so the runner cleans up. */
export function isFinished(patch) {
  return Boolean(patch) && patch.step === "waiting";
}

/** The patch for a card whose review starts. */
export function startPatch() {
  return { step: "cloning", question: "", error: "", verdict: "" };
}

/** The patch for a card whose review fails to start. */
export function failPatch(error) {
  return { step: "failed", error };
}
