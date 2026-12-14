// Pure PR logic for the prs mod: no herdr imports, so `node --test` can load it.
// The state rules follow herdr/.config/herdr/scripts/sync-all-pr-worktree-labels.

// The running view writes `at` of `prs.busy` again every BUSY_BEAT_MS. A lock with no `at`, or older than
// BUSY_STALE_MS, counts as released. Both values are below the 15 s of R162 and R163, so the shared value clears in time.
export const BUSY_BEAT_MS = 4000;
export const BUSY_STALE_MS = 10_000;

/** True when the `prs.busy` value is a live lock: it has a number `at` that is not older than BUSY_STALE_MS. */
export function busyLive(busy, now = Date.now()) {
  return Boolean(busy) && typeof busy.at === "number" && now - busy.at <= BUSY_STALE_MS;
}

// CANCELLED is not a failure: a newer run often cancels the old one.
const FAILED_CONCLUSIONS = new Set(["FAILURE", "TIMED_OUT", "STARTUP_FAILURE", "ACTION_REQUIRED"]);
const FAILED_STATES = new Set(["FAILURE", "ERROR"]);
const PENDING_STATES = new Set(["PENDING", "EXPECTED", "QUEUED", "IN_PROGRESS", "WAITING", "REQUESTED"]);

/**
 * One check (a CheckRun or a StatusContext) as { name, status: "passed" | "failed" | "running" | "skipped", url,
 * required, seconds }. required (true or false) and seconds (its run time) come only from the detail query: null
 * otherwise.
 */
export function check(c) {
  const name = c.name ?? c.context ?? "check";
  const url = c.detailsUrl ?? c.targetUrl ?? null;
  const required = typeof c.isRequired === "boolean" ? c.isRequired : null;
  const start = Date.parse(c.startedAt ?? ""), end = Date.parse(c.completedAt ?? "");
  const seconds = Number.isFinite(start) && Number.isFinite(end) ? Math.max(0, Math.round((end - start) / 1000)) : null;
  const as = (status) => ({ name, status, url, required, seconds });
  const conclusion = String(c.conclusion ?? "").toUpperCase();
  const state = String(c.state ?? c.status ?? "").toUpperCase();
  if (FAILED_CONCLUSIONS.has(conclusion) || FAILED_STATES.has(state)) return as("failed");
  if (conclusion === "SUCCESS" || state === "SUCCESS") return as("passed");
  if (["SKIPPED", "NEUTRAL", "CANCELLED", "STALE"].includes(conclusion)) return as("skipped");
  if (PENDING_STATES.has(state) || (!conclusion && state !== "COMPLETED")) return as("running");
  return as("passed");
}

/** All checks of a PR as one word, with counts. */
export function ciSummary(checks) {
  const n = (s) => checks.filter((c) => c.status === s).length;
  const failed = n("failed"), running = n("running"), passed = n("passed");
  const status = !checks.length ? "none" : failed ? "failed" : running ? "running" : "passed";
  return { status, failed, running, passed, total: checks.length };
}

/** A ticket key from a branch name like fix/ABC-123 or feat/ABC-123-retry. */
export function ticketOf(branch) {
  return /([A-Z][A-Z0-9]+-\d+)/.exec(branch ?? "")?.[1] ?? null;
}

/** A GraphQL pullRequest node as a flat PR object. */
export function normalize(node) {
  const contexts = node.commits?.nodes?.[0]?.commit?.statusCheckRollup?.contexts?.nodes ?? [];
  const checks = contexts.map(check);
  const reviews = node.reviews?.nodes ?? [];
  const approvals = reviews.filter((r) => r.state === "APPROVED" && r.commit?.oid === node.headRefOid);
  return {
    key: node.url,
    url: node.url,
    number: node.number,
    title: node.title,
    repo: node.repository?.nameWithOwner ?? "",
    draft: Boolean(node.isDraft),
    state: node.state ?? "OPEN",
    mergedAt: node.mergedAt ?? null,
    createdAt: node.createdAt,
    updatedAt: node.updatedAt,
    head: node.headRefName,
    base: node.baseRefName,
    headOid: node.headRefOid ?? null,
    ticket: ticketOf(node.headRefName) ?? ticketOf(node.title),
    mergeable: node.mergeable ?? "UNKNOWN",
    mergeState: node.mergeStateStatus ?? "UNKNOWN",
    reviewDecision: node.reviewDecision ?? null,
    approvedBy: approvals.map((r) => ({ login: r.author?.login ?? "someone", at: r.submittedAt })),
    unresolved: (node.reviewThreads?.nodes ?? []).filter((t) => !t.isResolved).length,
    checks,
    ci: ciSummary(checks),
    additions: node.additions ?? 0,
    deletions: node.deletions ?? 0,
    author: node.author?.login ?? null,
    labels: (node.labels?.nodes ?? []).map((l) => ({ name: l.name, color: l.color ?? null })),
    comments: node.totalCommentsCount ?? 0,
    changedFiles: node.changedFiles ?? (node.files?.nodes ?? []).length,
  };
}

/**
 * What the PR needs next, in the sync script's order. rank: lower comes first in the list.
 * kind picks the color: bad, wait, good, idle.
 */
export function prState(pr) {
  if (pr.state === "MERGED") return { label: "Merged", kind: "good", rank: 7 };
  if (pr.state === "CLOSED") return { label: "Closed", kind: "idle", rank: 8 };
  if (pr.draft) return { label: "Draft", kind: "idle", rank: 6 };
  if (pr.mergeable === "CONFLICTING") return { label: "Merge conflict", kind: "bad", rank: 0 };
  if (pr.ci.status === "failed") return { label: "CI failed", kind: "bad", rank: 1 };
  if (pr.unresolved > 0 || pr.reviewDecision === "CHANGES_REQUESTED") return { label: pr.reviewDecision === "CHANGES_REQUESTED" ? "Changes requested" : `${pr.unresolved} open threads`, kind: "bad", rank: 2 };
  if (pr.mergeState === "BLOCKED") return { label: pr.approvedBy.length ? "Blocked" : "Waiting for review", kind: "wait", rank: 3 };
  if (pr.approvedBy.length) return { label: "Ready to merge", kind: "good", rank: 4 };
  return { label: pr.ci.status === "running" ? "CI running" : "Open", kind: "idle", rank: 5 };
}

/** Most urgent first, then the most recently updated. */
export function sortPrs(prs) {
  return [...prs].sort((a, b) => prState(a).rank - prState(b).rank || String(b.updatedAt).localeCompare(String(a.updatedAt)));
}

/** "just now", "3m ago", "2h ago", "4d ago". */
export function ago(iso, now = Date.now()) {
  const s = Math.max(0, Math.round((now - Date.parse(iso)) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

/** The note on a step that forge does by itself when a round ends. */
const FORGE_DOES = "forge does this when the round ends";

/**
 * Before a PR: Push, Open draft PR, then CI, review, and merge to come. The steps only show the state: forge pushes
 * the branch and opens the draft PR at the end of a round. `ahead`: commits not on any remote (null: unknown).
 */
function beforePr(opts) {
  const { ahead = null, base = "main" } = opts;
  const push = ahead === 0 ? { label: "Pushed", sub: "everything is on GitHub", status: "done" }
    : { label: "Push", sub: ahead ? `${ahead} not pushed: ${FORGE_DOES}` : `not pushed yet: ${FORGE_DOES}`, status: "todo" };
  const open = { label: "Open draft PR", sub: FORGE_DOES, status: "todo" };
  return [push, open, { label: "CI", sub: "", status: "todo" }, { label: "Review", sub: "", status: "todo" }, { label: `Merge into ${base}`, sub: "", status: "todo" }];
}

/**
 * The detail timeline: [{ label, sub, status: "done" | "running" | "failed" | "todo", tip? }].
 * pr null: the steps before a PR (opts: ahead, base). With a PR, commits that are not pushed yet show right after
 * "PR opened".
 */
export function timeline(pr, now = Date.now(), opts = {}) {
  if (!pr) return beforePr(opts);
  const steps = [{ label: "PR opened", sub: ago(pr.createdAt, now), status: "done" }];
  const { ahead = null } = opts;
  if (ahead) steps.push({ label: "Push", sub: `${ahead} not pushed: ${FORGE_DOES}`, status: "todo" });
  const ci = pr.ci;
  steps.push({
    label: ci.status === "failed" ? "CI failed" : ci.status === "running" ? "CI running" : ci.status === "passed" ? "CI passed" : "No CI",
    sub: ci.total ? `${ci.passed}/${ci.total} passed${ci.failed ? `, ${ci.failed} failed` : ""}` : "",
    status: ci.status === "failed" ? "failed" : ci.status === "running" ? "running" : ci.status === "passed" ? "done" : "todo",
  });
  if (pr.approvedBy.length) {
    const last = pr.approvedBy[pr.approvedBy.length - 1];
    steps.push({ label: "Approved", sub: `${last.at ? `${ago(last.at, now)} · ` : ""}${last.login}`, status: "done" });
  } else if (pr.reviewDecision === "CHANGES_REQUESTED") {
    steps.push({ label: "Changes requested", sub: pr.unresolved ? `${pr.unresolved} open threads` : "", status: "failed" });
  } else {
    steps.push({ label: "Waiting for review", sub: pr.unresolved ? `${pr.unresolved} open threads` : "", status: "todo" });
  }
  if (pr.state === "MERGED") {
    steps.push({ label: `Merged → ${pr.base}`, sub: pr.mergedAt ? ago(pr.mergedAt, now) : "", status: "done" });
    return steps;
  }
  if (pr.state === "CLOSED") {
    steps.push({ label: "Closed without merge", sub: "", status: "failed" });
    return steps;
  }
  steps.push({
    label: pr.mergeable === "CONFLICTING" ? "Merge conflict" : `Merge into ${pr.base}`,
    sub: pr.mergeable === "CONFLICTING" ? "rebase or merge the base" : pr.mergeState === "CLEAN" ? "ready" : pr.mergeState.toLowerCase(),
    status: pr.mergeable === "CONFLICTING" ? "failed" : "todo",
  });
  return steps;
}

/** A run time in seconds as "36s", "6m", or "1h 2m" ("" when unknown). */
export function duration(s) {
  if (s == null) return "";
  if (s < 60) return `${s}s`;
  if (s < 3600) return `${Math.round(s / 60)}m`;
  return `${Math.floor(s / 3600)}h ${Math.round((s % 3600) / 60)}m`;
}

/** A PR's state as a GitHub-style icon (its name in omarchy-chrome/): kind picks the color (good, bad, idle, merged). */
export function stateIcon(pr) {
  if (pr.state === "MERGED") return { icon: "git-merge", kind: "merged", label: "Merged" };
  if (pr.state === "CLOSED") return { icon: "git-pull-request-closed", kind: "bad", label: "Closed" };
  if (pr.draft) return { icon: "git-pull-request-draft", kind: "idle", label: "Draft" };
  return { icon: "git-pull-request", kind: "good", label: "Open" };
}

/** The review decision as words for the list row ("" when there is none). */
export function reviewWord(pr) {
  if (pr.reviewDecision === "APPROVED") return "Approved";
  if (pr.reviewDecision === "CHANGES_REQUESTED") return "Changes requested";
  if (pr.reviewDecision === "REVIEW_REQUIRED") return "Review required";
  return "";
}

/**
 * The second line of a list row, in 3 parts, so the view can cut the branch part alone and the author still shows:
 * lead `repo #number` (the repo name only when many), branch `head → base`, tail `author opened X ago · review`.
 * The review word shows only on an open pull request.
 */
export function metaLine(pr, many, now = Date.now()) {
  const review = pr.state === "OPEN" ? reviewWord(pr) : "";
  return {
    lead: `${many ? `${String(pr.repo ?? "").split("/")[1] ?? ""} ` : ""}#${pr.number}`,
    branch: pr.head ? (pr.base ? `${pr.head} → ${pr.base}` : pr.head) : "",
    tail: `${pr.author ? `${pr.author} ` : ""}opened ${ago(pr.createdAt, now)}${review ? ` · ${review}` : ""}`,
  };
}

/** Failed first, then running, passed, and skipped; the order inside each group stays. */
export function sortChecks(checks) {
  const rank = { failed: 0, running: 1, passed: 2, skipped: 3 };
  return [...checks].sort((a, b) => (rank[a.status] ?? 4) - (rank[b.status] ?? 4));
}

/** A check's line after its name: "Successful in 6m", "Failing after 55s", "Running", or "Skipped". */
export function checkLine(c) {
  const d = duration(c.seconds);
  if (c.status === "passed") return d ? `Successful in ${d}` : "Successful";
  if (c.status === "failed") return d ? `Failing after ${d}` : "Failing";
  if (c.status === "running") return "Running";
  return "Skipped";
}

const BODY_MAX = 12000;

/** A comment body for the view: no HTML comments (bots hide data in them), trimmed, cut at BODY_MAX characters. */
export function cleanBody(text) {
  const s = String(text ?? "").replace(/<!--[\s\S]*?-->/g, "").trim();
  return s.length > BODY_MAX ? `${s.slice(0, BODY_MAX)}\n\n… (cut: the rest is on GitHub)` : s;
}

/**
 * A comment body as parts for the view: { kind: "md", text } for plain markdown, and
 * { kind: "details", summary, open, parts } for each <details> block (GitHub draws it as a line that opens on a
 * click). parts has the same shape, so a block can hold blocks. A block that never closes runs to the end.
 */
export function bodyParts(text) {
  const s = String(text ?? "");
  const parts = [];
  const md = (t) => { if (t.trim()) parts.push({ kind: "md", text: t.trim() }); };
  const block = (inner, attrs) => {
    const sm = /<summary\b[^>]*>([\s\S]*?)<\/summary>/i.exec(inner);
    const summary = (sm ? sm[1] : "").replace(/<[^>]+>/g, "").replace(/\s+/g, " ").trim() || "Details";
    const rest = sm ? inner.slice(0, sm.index) + inner.slice(sm.index + sm[0].length) : inner;
    parts.push({ kind: "details", summary, open: /\bopen\b/i.test(attrs), parts: bodyParts(rest) });
  };
  const tag = /<(\/?)details\b([^>]*)>/gi;
  let from = 0, depth = 0, start = 0, attrs = "", m;
  while ((m = tag.exec(s))) {
    if (!m[1]) {
      if (depth === 0) { md(s.slice(from, m.index)); start = tag.lastIndex; attrs = m[2]; }
      depth += 1;
    } else if (depth > 0) {
      depth -= 1;
      if (depth === 0) { block(s.slice(start, m.index), attrs); from = tag.lastIndex; }
    }
  }
  if (depth > 0) block(s.slice(start), attrs);
  else md(s.slice(from));
  return parts;
}

/**
 * A unified diff as rows, each line numbered once: [{ kind, number, text }]. kind is "@" (a hunk header), "+",
 * "-", " ", or "" (any other line, like "\ No newline at end of file"). number is the line in the new file (in the
 * old file for "-"); "@" and "" rows have none. The text before the first hunk is dropped. At most 3000 rows; a
 * line longer than 2000 characters is cut. null for a text with no hunk.
 * A copy of diffRows in omarchy-changes/graph/git.js: Herdr loads no file outside the mod folder.
 */
export function diffRows(text) {
  const all = String(text ?? "").replace(/\n$/, "").split("\n"), first = all.findIndex((l) => l.startsWith("@@"));
  if (first < 0) return null;
  let old = 0, next = 0;
  return all.slice(first, first + 3000).map((raw) => {
    const line = raw.length > 2000 ? raw.slice(0, 2000) + "…" : raw;
    const m = /^@@ -(\d+)(?:,\d+)? \+(\d+)/.exec(line);
    if (m) { old = +m[1]; next = +m[2]; return { kind: "@", text: line }; }
    const kind = line[0];
    if (kind === "-") return { kind, number: old++, text: line.slice(1) || " " };
    if (kind === "+") return { kind, number: next++, text: line.slice(1) || " " };
    if (kind === " ") { old++; return { kind, number: next++, text: line.slice(1) || " " }; }
    return { kind: "", text: line };
  });
}

/**
 * The last `keep` lines of a review comment's diff hunk as [{ n, sign, text }]. n is the line number in the new
 * file (in the old file for a removed line). sign is "+", "-", or " ".
 */
export function hunkTail(hunk, keep = 4) {
  return (diffRows(hunk) ?? [])
    .filter((r) => r.kind === "+" || r.kind === "-" || r.kind === " ")
    .map((r) => ({ n: r.number, sign: r.kind, text: r.text.replace(/\t/g, "  ") }))
    .slice(-keep);
}

/** A thread's place in its file: "Lines 718-728", "Line 728", or "" for a thread on the whole file. */
export function lineRange(th) {
  const end = th.line ?? th.originalLine ?? null, start = th.startLine ?? th.originalStartLine ?? null;
  if (end == null) return "";
  return start != null && start !== end ? `Lines ${start}-${end}` : `Line ${end}`;
}

const LEVELS = { FAILURE: "failure", WARNING: "warning" };

/**
 * One check annotation as { path, startLine, endLine, level, title, message, check, url }. level is "failure",
 * "warning", or "notice" (null and unknown values give "notice"). check and url are the check run's name and link.
 */
export function annotationOf(a, checkName, checkUrl) {
  const startLine = a.location?.start?.line ?? 0;
  return {
    path: a.path ?? "",
    startLine,
    endLine: a.location?.end?.line ?? startLine,
    level: LEVELS[a.annotationLevel] ?? "notice",
    title: a.title ?? "",
    message: a.message ?? "",
    check: checkName,
    url: checkUrl,
  };
}

/** An annotation's heading: "Check failure on line 5" or "Check warning on lines 5–9". */
export function annotationHeading(a) {
  const word = a.level === "failure" ? "failure" : a.level === "warning" ? "warning" : "notice";
  return `Check ${word} on ${a.startLine === a.endLine ? `line ${a.startLine}` : `lines ${a.startLine}\u2013${a.endLine}`}`;
}

/**
 * Annotations of the files of the pull request: { groups, shown }. groups is Map<path, annotation[]> for the
 * paths in files ([{ path }]), each list sorted by startLine, ascending. shown is the flat array of all
 * annotations in groups, in group order. Annotations of any other path are dropped.
 */
export function annotationGroups(files, annotations) {
  const known = new Set((files ?? []).map((f) => f.path));
  const groups = new Map();
  for (const a of annotations ?? []) {
    if (!known.has(a.path)) continue;
    if (!groups.has(a.path)) groups.set(a.path, []);
    groups.get(a.path).push(a);
  }
  for (const list of groups.values()) list.sort((a, b) => a.startLine - b.startLine);
  return { groups, shown: [...groups.values()].flat() };
}

/**
 * The counts of the header: { failure, warning, shown }. shown is the number of annotations of the files.
 * failure and warning count the shown annotations of that level. A notice adds to neither.
 */
export function annotationCounts(files, annotations) {
  const { shown } = annotationGroups(files, annotations);
  return {
    failure: shown.filter((a) => a.level === "failure").length,
    warning: shown.filter((a) => a.level === "warning").length,
    shown: shown.length,
  };
}

/** The most severe level of annotations: "failure", else "warning", else "notice". */
export function worstLevel(items) {
  if (items.some((a) => a.level === "failure")) return "failure";
  return items.some((a) => a.level === "warning") ? "warning" : "notice";
}

/** A PR that changes at most this many lines (additions + deletions) opens the diff of every file at once. */
export const AUTO_OPEN_LINES = 3000;
/** An open file shows at most this many rows of its diff; the rest are on GitHub. */
export const DIFF_SHOW_MAX = 500;

/**
 * Does the diff of the file at path start open? Yes for every file of a PR with at most AUTO_OPEN_LINES changed
 * lines. In a bigger PR, only for a file with an annotation. groups: annotationGroups(...).groups.
 */
export function autoOpen(pr, path, groups) {
  return (pr?.additions ?? 0) + (pr?.deletions ?? 0) <= AUTO_OPEN_LINES || Boolean(groups?.has(path));
}

/** Do the files of the Local section start open? Yes when they change at most AUTO_OPEN_LINES lines in all. */
export function localAutoOpen(files) {
  return (files ?? []).reduce((n, f) => n + (f.add ?? 0) + (f.del ?? 0), 0) <= AUTO_OPEN_LINES;
}

/**
 * The files of the Local section (in a worktree, not on GitHub) as [{ path, add, del, binary, committed,
 * uncommitted, fresh }], sorted by path. The three inputs are git outputs with -z:
 * - numstat: `git diff <base> --numstat -z --no-renames`, base to the working tree. base is the last commit that is
 *   already on GitHub. Each of its files is a row, with its add and del counts.
 * - names: `git diff <base> HEAD --name-only -z --no-renames`: committed is true for these (commits not pushed).
 * - status: `git status --porcelain=v1 -z --no-renames --untracked-files=all`: uncommitted is true for its files.
 *   A "??" entry is a new file (fresh): it is a row too, with add 0 (the view counts its lines from its text).
 * A status entry that numstat does not list and that is not new is left out: it has no change against base.
 */
export function localFiles(numstat, names, status) {
  const split = (s) => String(s ?? "").split("\0").filter(Boolean);
  const committed = new Set(split(names)), touched = new Set(), fresh = new Set();
  for (const entry of split(status)) {
    const path = entry.slice(3);
    if (entry.startsWith("??")) fresh.add(path); else touched.add(path);
  }
  const files = new Map();
  for (const entry of split(numstat)) {
    const [a, d, ...parts] = entry.split("\t");
    if (!parts.length) continue;
    const path = parts.join("\t");
    files.set(path, { path, add: Number(a) || 0, del: Number(d) || 0, binary: a === "-", committed: committed.has(path), uncommitted: touched.has(path), fresh: false });
  }
  for (const path of fresh) {
    if (!files.has(path)) files.set(path, { path, add: 0, del: 0, binary: false, committed: false, uncommitted: true, fresh: true });
  }
  return [...files.values()].sort((x, y) => x.path.localeCompare(y.path));
}

/** Why a Local file is not on GitHub, as badges: "not pushed" (in a commit), then "new" or "not committed". */
export function localBadges(f) {
  return [f.committed ? "not pushed" : null, f.fresh ? "new" : f.uncommitted ? "not committed" : null].filter(Boolean);
}

/** The number of lines of a text; a last newline does not start a line. A copy of countLines in omarchy-changes/main.js. */
export function lineCount(text) {
  return text ? text.split("\n").length - Number(text.endsWith("\n")) : 0;
}

/**
 * A new file's text as a diff with every line added ("@@ -0,0 +1,n @@", then "+" lines), as omarchy-changes shows a
 * new file. At most 400 000 characters and 1500 lines. "" for an empty text, null for a binary text (it has "\0").
 */
export function newFilePatch(text) {
  const s = String(text ?? "");
  if (s.includes("\0")) return null;
  if (!s) return "";
  const lines = s.slice(0, 400000).replace(/\n$/, "").split("\n").slice(0, 1500);
  return [`@@ -0,0 +1,${lines.length} @@`, ...lines.map((l) => `+${l}`)].join("\n");
}

/**
 * Where the annotations of one file go in its diff rows (from diffRows): { under, top }. under is
 * Map<row index, annotation[]>: an annotation goes under the first "+" or " " row whose number is its endLine.
 * Annotation lines count in the new file, and a "-" row has an old-file number, so "-" rows never match. top holds
 * the annotations with no such row: their line is outside every hunk, or past the rows given. Each place keeps
 * the order of list.
 */
export function placeAnnotations(rows, list) {
  const at = new Map();
  (rows ?? []).forEach((r, i) => {
    if ((r.kind === "+" || r.kind === " ") && !at.has(r.number)) at.set(r.number, i);
  });
  const under = new Map(), top = [];
  for (const a of list ?? []) {
    const i = at.get(a.endLine);
    if (i === undefined) top.push(a);
    else under.set(i, [...(under.get(i) ?? []), a]);
  }
  return { under, top };
}

// A GraphQL actor as { author, bot }.
const person = (a) => ({ author: a?.login ?? "someone", bot: a?.__typename === "Bot" });

/**
 * The detail query's pullRequest node as { checks, annotations, commits, commitCount, files, fileCount,
 * pendingReviewers, comments, reviews, threads }. checks carry required and seconds. annotations are the
 * annotationOf objects of every check run, in check order. commits are [{ oid, title, at, author }],
 * oldest first. comments are [{ author, bot, at, body }]; reviews add state; threads are
 * [{ path, lines, resolved, hunk, comments }].
 */
export function detailOf(node) {
  const contexts = node.head?.nodes?.[0]?.commit?.statusCheckRollup?.contexts?.nodes ?? [];
  const annotations = contexts.flatMap((c) => (c.annotations?.nodes ?? []).map((a) => annotationOf(a, c.name, c.detailsUrl ?? null)));
  return {
    checks: contexts.map(check),
    annotations,
    commits: (node.commitList?.nodes ?? []).map((n) => ({
      oid: n.commit?.oid ?? "", title: n.commit?.messageHeadline ?? "", at: n.commit?.committedDate ?? null,
      author: n.commit?.author?.user?.login ?? n.commit?.author?.name ?? "someone",
    })),
    commitCount: node.commitList?.totalCount ?? (node.commitList?.nodes ?? []).length,
    files: (node.files?.nodes ?? []).map((f) => ({ path: f.path, additions: f.additions, deletions: f.deletions })),
    fileCount: node.changedFiles ?? (node.files?.nodes ?? []).length,
    pendingReviewers: (node.reviewRequests?.nodes ?? []).map((r) => r.requestedReviewer?.login ?? r.requestedReviewer?.name ?? "someone"),
    comments: (node.comments?.nodes ?? []).map((c) => ({ ...person(c.author), at: c.createdAt ?? null, body: cleanBody(c.body) })),
    reviews: (node.reviewList?.nodes ?? []).map((r) => ({ ...person(r.author), at: r.submittedAt ?? null, state: r.state ?? "COMMENTED", body: cleanBody(r.body) })),
    threads: (node.threads?.nodes ?? []).map((th) => {
      const cs = th.comments?.nodes ?? [];
      return {
        path: th.path ?? "", lines: lineRange(th), resolved: Boolean(th.isResolved), hunk: hunkTail(cs[0]?.diffHunk),
        comments: cs.map((c) => ({ ...person(c.author), at: c.createdAt ?? null, body: cleanBody(c.body) })),
      };
    }),
  };
}

/**
 * The Overview box: { checks, comments, approvals }, each { title, sub, kind, bar }. bar is one kind per segment
 * (good, bad, wait, idle): one segment per check for Checks, one segment for the other two.
 * detail is null until the detail query returns: then the list's checks count, without required flags.
 */
export function overview(pr, detail) {
  const checks = detail?.checks ?? pr.checks;
  const n = (s) => checks.filter((c) => c.status === s).length;
  const failed = n("failed"), running = n("running"), passed = n("passed"), skipped = n("skipped"), total = checks.length;
  const reqFailed = checks.filter((c) => c.status === "failed" && c.required).length;
  const fill = (count, kind) => Array(count).fill(kind);
  const pending = detail?.pendingReviewers?.length ?? 0;
  const approved = pr.approvedBy.length;
  const changes = pr.reviewDecision === "CHANGES_REQUESTED";
  const reviewKind = changes ? "bad" : approved ? "good" : "idle";
  return {
    checks: {
      title: "Checks",
      sub: !total ? "No checks" : reqFailed ? `${reqFailed} required failing` : failed ? `${failed} failing` : running ? `${running} running` : "All passed",
      kind: failed ? "bad" : running ? "wait" : total ? "good" : "idle",
      bar: total ? [...fill(passed, "good"), ...fill(failed, "bad"), ...fill(running, "wait"), ...fill(skipped, "idle")] : ["idle"],
    },
    comments: {
      title: "Comments",
      sub: pr.unresolved ? `${pr.unresolved} unresolved` : "All resolved",
      kind: pr.unresolved ? "bad" : "good",
      bar: [pr.unresolved ? "bad" : "idle"],
    },
    approvals: {
      title: "Approvals",
      sub: changes ? "Changes requested" : approved ? `${approved} approved${pending ? `, ${pending} pending` : ""}` : pending ? `${pending} pending` : "None yet",
      kind: reviewKind,
      bar: [reviewKind],
    },
  };
}

/**
 * The Overview's activity list, newest first: [{ kind, at, ... }].
 * - "comment": author, bot, body.
 * - "review": author, bot, state, body. A review with no body shows only when it approves or asks for changes.
 * - "thread": path, lines, resolved, hunk, comments. Its time is its first comment's.
 * - "commits": commits (newest first) that follow each other with nothing between them.
 * - "opened": author. Always the last entry.
 * detail is null until the detail query returns: then only "opened".
 */
export function activity(pr, detail) {
  const d = detail ?? {};
  const time = (x) => Date.parse(x.at ?? "") || 0;
  const items = [
    ...(d.comments ?? []).map((c) => ({ kind: "comment", ...c })),
    ...(d.reviews ?? []).filter((r) => r.body || r.state === "APPROVED" || r.state === "CHANGES_REQUESTED").map((r) => ({ kind: "review", ...r })),
    ...(d.threads ?? []).filter((th) => th.comments.length).map((th) => ({ kind: "thread", at: th.comments[0].at, ...th })),
    ...(d.commits ?? []).map((c) => ({ kind: "commit", at: c.at, commit: c })),
  ].sort((a, b) => time(b) - time(a));
  const out = [];
  for (const it of items) {
    const last = out[out.length - 1];
    if (it.kind !== "commit") out.push(it);
    else if (last?.kind === "commits") last.commits.push(it.commit);
    else out.push({ kind: "commits", at: it.at, commits: [it.commit] });
  }
  out.push({ kind: "opened", at: pr.createdAt, author: pr.author ?? "someone" });
  return out;
}

/**
 * The owner space of a forge run as { id, name, tooltip }, for the Space link in the PR detail header.
 * runs is the shared forge.runs (array of { dir, space }, may be null). spaceList is spaces() ({ id, name }).
 * dir is the run folder, so every repo row of a workspace run gets the same target.
 * Returns null when the run or its space is missing.
 */
export function spaceTarget(runs, spaceList, dir) {
  if (!Array.isArray(runs)) return null;
  const run = runs.find((r) => r.dir === dir);
  if (!run || !run.space) return null;
  const space = (spaceList ?? []).find((s) => s.id === run.space);
  if (!space) return null;
  return { id: space.id, name: space.name, tooltip: `Go to space ${space.name}` };
}

/**
 * The linked worktrees in the text of `git worktree list --porcelain`, as [{ path, branch }]. The first entry
 * (the main checkout) and the prunable or bare ones are left out. A detached one is named by its short commit.
 * Same parse as linkedWorktrees in omarchy-spaces/main.js. Returns [] for a non-string.
 */
export function parseWorktrees(text) {
  if (typeof text !== "string") return [];
  const all = [];
  for (const block of text.split(/\n\s*\n/)) {
    const w = {};
    for (const line of block.split("\n")) {
      if (line.startsWith("worktree ")) w.path = line.slice(9);
      else if (line.startsWith("HEAD ")) w.head = line.slice(5);
      else if (line.startsWith("branch ")) w.branch = line.slice(7).replace(/^refs\/heads\//, "");
      else if (line.startsWith("prunable")) w.gone = true;
      else if (line === "bare") w.gone = true;
    }
    if (w.path) all.push(w);
  }
  return all.slice(1).filter((w) => !w.gone).map((w) => ({ path: w.path, branch: w.branch ?? ((w.head ?? "").slice(0, 7) || "detached") }));
}

/**
 * The worktrees to look a PR head up in: local.worktrees of prs.cache (may be missing), plus the forge run's own
 * worktree { worktree, branch } when no entry has its path. Each entry is { repo, path, branch }. repo is the PR
 * repo (owner/name or name) and names the added entry. Works when local has no worktrees at all.
 */
export function worktreeList(local, fr, repo) {
  const list = [...(Array.isArray(local?.worktrees) ? local.worktrees : [])];
  if (fr?.worktree && fr?.branch && !list.some((w) => w.path === fr.worktree)) {
    list.push({ repo: String(repo ?? fr.repoName ?? "").split("/").pop(), path: fr.worktree, branch: fr.branch });
  }
  return list;
}

/**
 * The space that works in the worktree at path, as { space, tab, pane }. spaceList is spaces() ({ id, folder,
 * machine, tabs: [{ id }] }); paneList is panes() ({ pane, tab, cwd, status }). Only spaces of this computer
 * (machine null) count. A space matches when its place (the folder of its first pane with a folder, else its stored
 * folder) and its work folder are both inside path. The first matching space wins. Its pane is the first pane of
 * the space with a folder inside path; tab and pane are null when none has one. Returns null when no space
 * matches or an input is not an array.
 */
export function worktreeSpace(spaceList, paneList, path) {
  if (!Array.isArray(spaceList) || !Array.isArray(paneList) || !path) return null;
  const inside = (cwd, dir) => cwd === dir || (cwd ?? "").startsWith(dir + "/");
  const outOfForge = (cwd) => cwd.replace(/\/\.forge(\/.*)?$/, "");
  const mine = (w) => (w.tabs ?? []).map((t) => t.id);
  // Copy of workFolder in omarchy-spaces/main.js:34 (its place() fallback is inlined).
  const workFolder = (w, ps) => {
    const score = new Map();
    for (const p of ps) if (p.cwd) {
      const cwd = outOfForge(p.cwd);
      score.set(cwd, (score.get(cwd) ?? 0) + (p.status ? 2 : 1));
    }
    if (w.folder) score.set(w.folder, (score.get(w.folder) ?? 0) + 0.5);
    let best = null, top = 0;
    for (const [folder, n] of score) if (n > top) [best, top] = [folder, n];
    return best ?? ps.find((p) => p.cwd)?.cwd ?? w.folder;
  };
  for (const w of spaceList) {
    if (w.machine != null) continue;
    const tabs = new Set(mine(w));
    const own = paneList.filter((p) => tabs.has(p.tab));
    const place = own.find((p) => p.cwd)?.cwd || w.folder;
    if (!inside(place, path) || !inside(workFolder(w, own), path)) continue;
    const pane = own.find((p) => inside(p.cwd, path));
    return { space: w.id, tab: pane?.tab ?? null, pane: pane?.pane ?? null };
  }
  return null;
}

/** The commands a click on a worktree runs: select the open space (then tab, pane), else a new space on path. */
function worktreeCommands(open, path) {
  return open
    ? [["space.select", { id: open.space }], ...(open.tab ? [["tab.select", { id: open.tab }]] : []), ...(open.pane ? [["pane.focus", { pane: open.pane }]] : [])]
    : [["space.new", { folder: path, machine: "" }]];
}

/**
 * The worktree target of a folder path, as { kind: "worktree", path, branch, space, tab, pane, tooltip, commands }
 * (see worktreeTarget). branch only names the tooltip (null when missing; the tooltip then shows the last path
 * part). It reads no repo, no head, and no forge.runs. Returns null when path is empty.
 */
export function pathTarget(path, branch, spaceList, paneList) {
  if (!path) return null;
  const open = worktreeSpace(spaceList, paneList, path);
  return { kind: "worktree", path, branch: branch ?? null, space: open?.space ?? null, tab: open?.tab ?? null, pane: open?.pane ?? null, tooltip: "Go to worktree " + (branch || path.split("/").filter(Boolean).pop()), commands: worktreeCommands(open, path) };
}

/**
 * The worktree of a PR's head branch as { kind: "worktree", path, branch, space, tab, pane, tooltip, commands }.
 * worktrees is [{ repo, path, branch }] (repo is the repo name). repo is the PR repo (owner/name or name); head is
 * the PR head branch. spaceList and paneList are spaces() and panes() (see worktreeSpace). space, tab, and pane
 * come from the space that works in the worktree, else null. commands are what the click runs: space.select,
 * tab.select, pane.focus for an open worktree (the tab and pane steps are left out when null), or space.new on the
 * worktree folder when no space works in it. It never reads forge.runs, so it never carries the owner space.
 * Returns null when the list, repo, or head is missing, or nothing matches both repo and branch.
 */
export function worktreeTarget(worktrees, repo, head, spaceList, paneList) {
  if (!Array.isArray(worktrees) || !repo || !head) return null;
  const name = String(repo).split("/").pop();
  const w = worktrees.find((x) => x.repo === name && x.branch === head);
  if (!w) return null;
  const open = worktreeSpace(spaceList, paneList, w.path);
  return { kind: "worktree", path: w.path, branch: w.branch, space: open?.space ?? null, tab: open?.tab ?? null, pane: open?.pane ?? null, tooltip: `Go to worktree ${w.branch}`, commands: worktreeCommands(open, w.path) };
}

/**
 * Where the PR detail header's go link leads: the worktree of the PR's head branch (see worktreeTarget), else the
 * worktree of local ({ path, branch } or null, see pathTarget) when it has a path, else the run's space (kind
 * "space", with its space.select command), else null.
 */
export function goTarget(runs, spaceList, dir, worktrees, repo, head, paneList, local) {
  const wt = worktreeTarget(worktrees, repo, head, spaceList, paneList);
  if (wt) return wt;
  if (local?.path) return pathTarget(local.path, local.branch, spaceList, paneList);
  const sp = spaceTarget(runs, spaceList, dir);
  return sp ? { kind: "space", ...sp, commands: [["space.select", { id: sp.id }]] } : null;
}

/**
 * The view to show again from prs.cache when the PR tab opens, as { items, local, at, open, sub, details },
 * or null when run is missing or the cache belongs to another run. Rows, local, and details always stay, so the list
 * draws at once. reset true (the user opened the tab) clears open and puts sub back on "overview"; reset false
 * (a chat reopen) keeps both.
 */
export function restoreView(cache, run, reset) {
  if (!run || cache?.run !== run) return null;
  return {
    items: cache.items ?? [],
    local: cache.local ?? [],
    at: cache.at ?? null,
    open: reset ? null : cache.open ?? null,
    sub: reset ? "overview" : cache.sub ?? "overview",
    details: cache.details ?? [],
  };
}

/**
 * The GraphQL field that finds the pull request of one row, with the alias r<i>. A row with a number is a repo
 * entry that `forge pr add` gave a pull request: the field asks for that one pull request. A row with no number
 * asks for the newest pull request of its branch (any state). The number goes into the query only when it is a
 * whole number above 0.
 */
export function runPrField(row, i) {
  const [owner, name] = String(row.repo ?? "").split("/");
  const repo = `r${i}: repository(owner: ${JSON.stringify(owner)}, name: ${JSON.stringify(name)})`;
  const n = Number(row.prNumber);
  if (Number.isInteger(n) && n > 0) return `${repo} { pullRequest(number: ${n}) { ...P } }`;
  return `${repo} {
      pullRequests(headRefName: ${JSON.stringify(row.branch)}, first: 1, orderBy: { field: CREATED_AT, direction: DESC }) { nodes { ...P } } }`;
}

/** The pull request node in the answer to a runPrField field, or null when the row has no pull request. */
export function runPrNode(field) {
  return field?.pullRequest ?? field?.pullRequests?.nodes?.[0] ?? null;
}

const PR_URL = /^https:\/\/[^/\s]+\/[^/\s]+\/[^/\s]+\/pull\/\d+(?:[/?#]\S*)?$/;

/**
 * The lines of the add box, split in two: `urls`, the lines that are the URL of a pull request, each one time, and
 * `bad`, the other lines that are not empty. `forge pr add` gets only the urls, and only when bad is empty.
 */
export function prUrlLines(text) {
  const urls = [], bad = [];
  for (const line of String(text ?? "").split("\n").map((l) => l.trim()).filter(Boolean)) {
    if (!PR_URL.test(line)) bad.push(line);
    else if (!urls.includes(line)) urls.push(line);
  }
  return { urls, bad };
}

/** The arguments of `forge pr add` for a run. "--" ends the flags, so no URL is read as a flag. */
export const addPrArgs = (run, urls) => ["pr", "add", "--run", run, "--", ...urls];
