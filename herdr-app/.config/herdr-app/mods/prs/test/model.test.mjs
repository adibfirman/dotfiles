import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";
import { busyLive, BUSY_STALE_MS, BUSY_BEAT_MS, activity, annotationCounts, annotationGroups, annotationHeading, annotationOf, autoOpen, worstLevel, ago, bodyParts, check, checkLine, ciSummary, cleanBody, detailOf, diffRows, duration, hunkTail, lineRange, normalize, overview, prState, restoreView, reviewWord, metaLine, sortChecks, sortPrs, stateIcon, spaceTarget, ticketOf, timeline, parseWorktrees, placeAnnotations, worktreeList, worktreeSpace, worktreeTarget, goTarget, pathTarget, runPrField, runPrNode, prUrlLines, addPrArgs, localFiles, localBadges, lineCount, newFilePatch, localAutoOpen } from "../model.js";

const node = (over = {}) => ({
  url: "https://github.com/acme/shop/pull/7", number: 7, title: "Retry payments", isDraft: false,
  createdAt: "2026-11-15T10:00:00Z", updatedAt: "2026-11-15T11:00:00Z",
  headRefName: "fix/ABC-123", baseRefName: "main", headRefOid: "abc",
  repository: { nameWithOwner: "acme/shop" }, mergeable: "MERGEABLE", mergeStateStatus: "CLEAN",
  reviewDecision: null, reviews: { nodes: [] }, reviewThreads: { nodes: [] },
  commits: { nodes: [{ commit: { statusCheckRollup: { contexts: { nodes: [{ name: "unit", status: "COMPLETED", conclusion: "SUCCESS" }] } } } }] },
  additions: 16, deletions: 2, files: { nodes: [{ path: "src/a.go", additions: 14, deletions: 2 }] },
  ...over,
});

test("check: failures, cancelled, running, and status contexts", () => {
  assert.equal(check({ name: "a", status: "COMPLETED", conclusion: "FAILURE" }).status, "failed");
  assert.equal(check({ name: "a", status: "COMPLETED", conclusion: "CANCELLED" }).status, "skipped");
  assert.equal(check({ name: "a", status: "IN_PROGRESS", conclusion: null }).status, "running");
  assert.equal(check({ context: "ci/x", state: "ERROR" }).status, "failed");
  assert.equal(check({ context: "ci/x", state: "SUCCESS", targetUrl: "u" }).url, "u");
});

test("ciSummary counts", () => {
  assert.deepEqual(ciSummary([{ status: "passed" }, { status: "failed" }, { status: "running" }]), { status: "failed", failed: 1, running: 1, passed: 1, total: 3 });
  assert.equal(ciSummary([]).status, "none");
});

test("ticketOf reads branch names", () => {
  assert.equal(ticketOf("fix/ABC-123"), "ABC-123");
  assert.equal(ticketOf("feat/ABC-45-retry"), "ABC-45");
  assert.equal(ticketOf("main"), null);
});

test("normalize: approvals count only on the head commit", () => {
  const pr = normalize(node({ reviews: { nodes: [
    { state: "APPROVED", author: { login: "dana" }, commit: { oid: "abc" }, submittedAt: "2026-11-15T10:30:00Z" },
    { state: "APPROVED", author: { login: "old" }, commit: { oid: "zzz" } },
  ] } }));
  assert.deepEqual(pr.approvedBy.map((a) => a.login), ["dana"]);
  assert.equal(pr.ticket, "ABC-123");
  assert.equal(pr.ci.status, "passed");
});

test("prState follows the sync script's order", () => {
  const s = (over) => prState(normalize(node(over))).label;
  assert.equal(s({ isDraft: true, mergeable: "CONFLICTING" }), "Draft");
  assert.equal(s({ mergeable: "CONFLICTING" }), "Merge conflict");
  assert.equal(s({ commits: { nodes: [{ commit: { statusCheckRollup: { contexts: { nodes: [{ name: "u", status: "COMPLETED", conclusion: "FAILURE" }] } } } }] } }), "CI failed");
  assert.equal(s({ reviewThreads: { nodes: [{ isResolved: false }, { isResolved: true }] } }), "1 open threads");
  assert.equal(s({ reviewDecision: "CHANGES_REQUESTED" }), "Changes requested");
  assert.equal(s({ mergeStateStatus: "BLOCKED" }), "Waiting for review");
  assert.equal(s({ reviews: { nodes: [{ state: "APPROVED", author: { login: "d" }, commit: { oid: "abc" } }] } }), "Ready to merge");
  assert.equal(s({}), "Open");
});

test("merged and closed PRs", () => {
  const now = Date.parse("2026-11-15T12:00:00Z");
  const merged = normalize(node({ state: "MERGED", mergedAt: "2026-11-15T11:59:30Z", mergeable: "CONFLICTING" }));
  assert.equal(prState(merged).label, "Merged");
  assert.deepEqual(timeline(merged, now).at(-1), { label: "Merged → main", sub: "just now", status: "done" });
  assert.equal(prState(normalize(node({ state: "CLOSED" }))).label, "Closed");
});

test("sortPrs: urgent first, then newest", () => {
  const a = normalize(node({ url: "a", updatedAt: "2026-11-15T12:00:00Z" }));
  const b = normalize(node({ url: "b", mergeable: "CONFLICTING" }));
  const c = normalize(node({ url: "c", updatedAt: "2026-11-15T13:00:00Z" }));
  assert.deepEqual(sortPrs([a, b, c]).map((p) => p.key), ["b", "c", "a"]);
});

test("ago and timeline", () => {
  const now = Date.parse("2026-11-15T12:00:00Z");
  assert.equal(ago("2026-11-15T11:57:00Z", now), "3m ago");
  assert.equal(ago("2026-11-15T09:00:00Z", now), "3h ago");
  const t = timeline(normalize(node()), now);
  assert.deepEqual(t.map((s) => s.label), ["PR opened", "CI passed", "Waiting for review", "Merge into main"]);
  assert.equal(t[1].sub, "1/1 passed");
});

test("timeline before a PR: push, open draft PR, then what comes after; forge does the first two", () => {
  const steps = timeline(null, Date.now(), { ahead: 2, base: "develop" });
  assert.deepEqual(steps.map((s) => [s.label, s.status]), [["Push", "todo"], ["Open draft PR", "todo"], ["CI", "todo"], ["Review", "todo"], ["Merge into develop", "todo"]]);
  assert.equal(steps[0].sub, "2 not pushed: forge does this when the round ends");
  assert.equal(steps[1].sub, "forge does this when the round ends");
  assert.deepEqual(timeline(null, Date.now(), { ahead: 0 })[0], { label: "Pushed", sub: "everything is on GitHub", status: "done" });
});

test("timeline with a PR: commits that are not pushed show right after PR opened", () => {
  const pr = normalize(node());
  const t = timeline(pr, Date.now(), { ahead: 3 });
  assert.deepEqual([t[0].label, t[1].label, t[1].status], ["PR opened", "Push", "todo"]);
  assert.equal(t[1].sub, "3 not pushed: forge does this when the round ends");
  assert.equal(timeline(pr, Date.now()).length, 4);
});

test("check: required and run time come from the detail query", () => {
  const c = check({ name: "sonar", status: "COMPLETED", conclusion: "FAILURE", isRequired: true, startedAt: "2026-11-15T10:00:00Z", completedAt: "2026-11-15T10:00:55Z" });
  assert.deepEqual(c, { name: "sonar", status: "failed", url: null, required: true, seconds: 55 });
  assert.equal(check({ name: "x", status: "IN_PROGRESS" }).required, null);
  assert.equal(checkLine(c), "Failing after 55s");
  assert.equal(checkLine({ status: "passed", seconds: 360 }), "Successful in 6m");
  assert.equal(checkLine({ status: "running", seconds: null }), "Running");
});

test("duration", () => {
  assert.equal(duration(null), "");
  assert.equal(duration(36), "36s");
  assert.equal(duration(3720), "1h 2m");
});

test("normalize: author, labels, comments, changed files", () => {
  const pr = normalize(node({ author: { login: "ridho9" }, labels: { nodes: [{ name: "security", color: "d73a4a" }] }, totalCommentsCount: 3, changedFiles: 28 }));
  assert.equal(pr.author, "ridho9");
  assert.deepEqual(pr.labels, [{ name: "security", color: "d73a4a" }]);
  assert.equal(pr.comments, 3);
  assert.equal(pr.changedFiles, 28);
  assert.equal(normalize(node()).changedFiles, 1);
});

test("detailOf and overview: required failing first, unresolved threads, pending reviewers", () => {
  const d = detailOf({
    head: { nodes: [{ commit: { statusCheckRollup: { contexts: { nodes: [
      { name: "test", status: "COMPLETED", conclusion: "SUCCESS", isRequired: false },
      { name: "gitar", status: "COMPLETED", conclusion: "SUCCESS", isRequired: false },
      { name: "sonar", status: "COMPLETED", conclusion: "FAILURE", isRequired: true },
    ] } } } }] },
    commitList: { totalCount: 7, nodes: [{ commit: { oid: "a1", messageHeadline: "feat: x", committedDate: "2026-11-15T10:00:00Z", author: { name: "Adib", user: { login: "adib" } } } }] },
    files: { nodes: [{ path: "a.go", additions: 1, deletions: 0 }] }, changedFiles: 28,
    reviewRequests: { nodes: [{ requestedReviewer: { login: "dana" } }] },
  });
  assert.equal(d.commitCount, 7);
  assert.deepEqual(d.commits[0], { oid: "a1", title: "feat: x", at: "2026-11-15T10:00:00Z", author: "adib" });
  assert.equal(d.fileCount, 28);
  assert.deepEqual(d.pendingReviewers, ["dana"]);
  const o = overview(normalize(node({ reviewThreads: { nodes: [{ isResolved: false }] } })), d);
  assert.equal(o.checks.sub, "1 required failing");
  assert.deepEqual(o.checks.bar, ["good", "good", "bad"]);
  assert.equal(o.comments.sub, "1 unresolved");
  assert.equal(o.approvals.sub, "1 pending");
  assert.deepEqual(sortChecks(d.checks).map((c) => c.name), ["sonar", "test", "gitar"]);
});

test("stateIcon and reviewWord", () => {
  assert.equal(stateIcon(normalize(node({ state: "MERGED" }))).kind, "merged");
  assert.equal(stateIcon(normalize(node({ isDraft: true }))).label, "Draft");
  assert.equal(reviewWord(normalize(node({ reviewDecision: "CHANGES_REQUESTED" }))), "Changes requested");
  assert.equal(reviewWord(normalize(node())), "");
});

test("metaLine: the repo name only with many rows, the branch as head → base, the review word only when open", () => {
  const now = Date.parse("2026-11-18T10:00:00Z");
  const pr = normalize(node({ author: { login: "kim" }, reviewDecision: "APPROVED" }));
  assert.deepEqual(metaLine(pr, true, now), { lead: "shop #7", branch: "fix/ABC-123 → main", tail: "kim opened 3d ago · Approved" });
  assert.equal(metaLine(pr, false, now).lead, "#7");
  assert.equal(metaLine(normalize(node({ author: { login: "kim" }, reviewDecision: "APPROVED", state: "MERGED" })), false, now).tail, "kim opened 3d ago");
  assert.equal(metaLine(normalize(node()), false, now).tail, "opened 3d ago");
  assert.equal(metaLine(normalize(node({ baseRefName: null })), false, now).branch, "fix/ABC-123");
  assert.equal(metaLine(normalize(node({ headRefName: null })), false, now).branch, "");
});

test("hunkTail: the last lines with their numbers and signs", () => {
  const hunk = "@@ -10,3 +10,4 @@ function x() {\n a\n-b\n+c\n+d\n e";
  assert.deepEqual(hunkTail(hunk, 3), [{ n: 11, sign: "+", text: "c" }, { n: 12, sign: "+", text: "d" }, { n: 13, sign: " ", text: "e" }]);
  assert.deepEqual(hunkTail(hunk, 5)[1], { n: 11, sign: "-", text: "b" });
  assert.deepEqual(hunkTail("not a hunk"), []);
});

test("diffRows: numbers each line once, from each hunk header", () => {
  const rows = diffRows("diff --git a/x b/x\n@@ -3,2 +3,3 @@ f()\n a\n-b\n+c\n+d\n\\ No newline at end of file\n@@ -20,1 +21,1 @@\n-x\n+y\n");
  assert.deepEqual(rows, [
    { kind: "@", text: "@@ -3,2 +3,3 @@ f()" },
    { kind: " ", number: 3, text: "a" },
    { kind: "-", number: 4, text: "b" },
    { kind: "+", number: 4, text: "c" },
    { kind: "+", number: 5, text: "d" },
    { kind: "", text: "\\ No newline at end of file" },
    { kind: "@", text: "@@ -20,1 +21,1 @@" },
    { kind: "-", number: 20, text: "x" },
    { kind: "+", number: 21, text: "y" },
  ]);
  assert.equal(diffRows("Binary files differ"), null);
});

test("normalize: keeps the head commit", () => {
  assert.equal(normalize(node()).headOid, "abc");
  assert.equal(normalize(node({ headRefOid: undefined })).headOid, null);
});

test("placeAnnotations: under the new-file row of endLine, else on top", () => {
  // Rows: 0 "@", 1 "-old" (old 10), 2 "+new" (new 10), 3 "+more" (new 11), 4 " same" (new 12).
  const rows = diffRows("@@ -10,2 +10,3 @@\n-old\n+new\n+more\n same");
  const onNew = { endLine: 10 }, onLast = { endLine: 12 }, outside = { endLine: 40 };
  const { under, top } = placeAnnotations(rows, [onNew, onLast, outside]);
  assert.deepEqual([...under.entries()], [[2, [onNew]], [4, [onLast]]]);
  assert.deepEqual(top, [outside]);
});

test("autoOpen: every file of a small PR, only annotated files of a big one", () => {
  const groups = new Map([["a.go", [{}]]]);
  assert.equal(autoOpen({ additions: 2000, deletions: 1000 }, "b.go", groups), true);
  assert.equal(autoOpen({ additions: 2000, deletions: 1001 }, "b.go", groups), false);
  assert.equal(autoOpen({ additions: 2000, deletions: 1001 }, "a.go", groups), true);
});

test("lineRange and cleanBody", () => {
  assert.equal(lineRange({ startLine: 718, line: 728 }), "Lines 718-728");
  assert.equal(lineRange({ line: 728 }), "Line 728");
  assert.equal(lineRange({ originalStartLine: 3, originalLine: 9 }), "Lines 3-9");
  assert.equal(lineRange({}), "");
  assert.equal(cleanBody("  hi <!-- bot data -->there  "), "hi there");
  assert.equal(cleanBody("x".repeat(20000)).length < 12100, true);
});

test("activity: newest first, commits grouped, quiet reviews dropped, opened last", () => {
  const d = detailOf({
    commitList: { nodes: [
      { commit: { oid: "c1", messageHeadline: "one", committedDate: "2026-11-15T10:10:00Z", author: { name: "A" } } },
      { commit: { oid: "c2", messageHeadline: "two", committedDate: "2026-11-15T10:20:00Z", author: { name: "A" } } },
      { commit: { oid: "c3", messageHeadline: "three", committedDate: "2026-11-15T10:50:00Z", author: { name: "A" } } },
    ] },
    comments: { nodes: [{ body: "Quality Gate passed", createdAt: "2026-11-15T10:30:00Z", author: { __typename: "Bot", login: "sonar" } }] },
    reviewList: { nodes: [
      { body: "", state: "COMMENTED", submittedAt: "2026-11-15T10:40:00Z", author: { __typename: "User", login: "dana" } },
      { body: "", state: "APPROVED", submittedAt: "2026-11-15T11:00:00Z", author: { __typename: "User", login: "dana" } },
    ] },
    threads: { nodes: [{ isResolved: true, path: "src/a.ts", line: 9, startLine: 7,
      comments: { nodes: [{ body: "Bug here", createdAt: "2026-11-15T10:40:00Z", diffHunk: "@@ -1,1 +1,2 @@\n a\n+b", author: { __typename: "Bot", login: "gitar" } }] } }] },
  });
  const a = activity(normalize(node({ author: { login: "adib" } })), d);
  assert.deepEqual(a.map((x) => x.kind), ["review", "commits", "thread", "comment", "commits", "opened"]);
  assert.deepEqual(a[1].commits.map((c) => c.oid), ["c3"]);
  assert.deepEqual(a[4].commits.map((c) => c.oid), ["c2", "c1"]);
  assert.deepEqual({ path: a[2].path, lines: a[2].lines, resolved: a[2].resolved, hunk: a[2].hunk.length, bot: a[2].comments[0].bot }, { path: "src/a.ts", lines: "Lines 7-9", resolved: true, hunk: 2, bot: true });
  assert.deepEqual(a[3], { kind: "comment", author: "sonar", bot: true, at: "2026-11-15T10:30:00Z", body: "Quality Gate passed" });
  assert.deepEqual(a.at(-1), { kind: "opened", at: "2026-11-15T10:00:00Z", author: "adib" });
  assert.deepEqual(activity(normalize(node()), null).map((x) => x.kind), ["opened"]);
});

test("bodyParts: details blocks fold, nested ones too, the text around them stays", () => {
  const p = bodyParts("Intro\n\n<details>\n<summary>⚠️ <b>Bug:</b> slot aborts</summary>\n\nInner text\n\n<details open><summary>More</summary>deep</details>\n</details>\n\nOutro");
  assert.deepEqual(p.map((x) => x.kind), ["md", "details", "md"]);
  assert.equal(p[0].text, "Intro");
  assert.equal(p[1].summary, "⚠️ Bug: slot aborts");
  assert.equal(p[1].open, false);
  assert.deepEqual(p[1].parts, [{ kind: "md", text: "Inner text" }, { kind: "details", summary: "More", open: true, parts: [{ kind: "md", text: "deep" }] }]);
  assert.equal(p[2].text, "Outro");
  assert.deepEqual(bodyParts("plain"), [{ kind: "md", text: "plain" }]);
  assert.deepEqual(bodyParts("<details><summary>Cut</summary>half"), [{ kind: "details", summary: "Cut", open: false, parts: [{ kind: "md", text: "half" }] }]);
});

const spaceList = [{ id: "s1", name: "Alpha" }, { id: "s2", name: "Beta" }];

test("spaceTarget: a run with a known space gives its id, name, and tooltip", () => {
  const runs = [{ dir: "/runs/a", space: "s1" }];
  assert.deepEqual(spaceTarget(runs, spaceList, "/runs/a"), { id: "s1", name: "Alpha", tooltip: "Go to space Alpha" });
});

test("spaceTarget: null or empty runs give null", () => {
  assert.equal(spaceTarget(null, spaceList, "/runs/a"), null);
  assert.equal(spaceTarget([], spaceList, "/runs/a"), null);
});

test("spaceTarget: a run with no space gives null", () => {
  assert.equal(spaceTarget([{ dir: "/runs/a", space: null }], spaceList, "/runs/a"), null);
});

test("spaceTarget: a space id that is not in spaces() gives null", () => {
  assert.equal(spaceTarget([{ dir: "/runs/a", space: "gone" }], spaceList, "/runs/a"), null);
});

test("spaceTarget: each run dir gets its own space, and the same dir gets the same target", () => {
  const runs = [{ dir: "/runs/a", space: "s1" }, { dir: "/runs/b", space: "s2" }];
  assert.equal(spaceTarget(runs, spaceList, "/runs/a").name, "Alpha");
  assert.equal(spaceTarget(runs, spaceList, "/runs/b").name, "Beta");
  assert.deepEqual(spaceTarget(runs, spaceList, "/runs/a"), spaceTarget(runs, spaceList, "/runs/a"));
});

const PORCELAIN = [
  "worktree /w/main\nHEAD aaaaaaaaaaaa\nbranch refs/heads/main",
  "worktree /w/INT-661\nHEAD bbbbbbbbbbbb\nbranch refs/heads/feat/INT-661",
  "worktree /w/detached\nHEAD 1234567890ab\ndetached",
  "worktree /w/old\nHEAD cccccccccccc\nbranch refs/heads/old\nprunable gitdir file points to non-existent location",
].join("\n\n") + "\n";

test("parseWorktrees: linked entries only, detached by short commit, non-string gives []", () => {
  assert.deepEqual(parseWorktrees(PORCELAIN), [{ path: "/w/INT-661", branch: "feat/INT-661" }, { path: "/w/detached", branch: "1234567" }]);
  assert.deepEqual(parseWorktrees(null), []);
  assert.deepEqual(parseWorktrees(undefined), []);
});

const wts = [{ repo: "backoffice-v2-be", path: "/w/INT-661", branch: "feat/INT-661" }];
const spaceList2 = [{ id: "own", machine: null, folder: "/w/root", tabs: [{ id: "t0" }] }, { id: "s9", machine: null, folder: "/w/INT-661", tabs: [{ id: "t1" }, { id: "t2" }] }];
const paneList = [
  { pane: "p0", tab: "t0", cwd: "/w/root", status: null },
  { pane: "p2", tab: "t2", cwd: "/w/INT-661/src", status: null },
  { pane: "p1", tab: "t1", cwd: "/w", status: null },
];
const openTarget = { kind: "worktree", path: "/w/INT-661", branch: "feat/INT-661", space: "s9", tab: "t2", pane: "p2", tooltip: "Go to worktree feat/INT-661", commands: [["space.select", { id: "s9" }], ["tab.select", { id: "t2" }], ["pane.focus", { pane: "p2" }]] };

test("worktreeTarget: repo name and head branch match gives the worktree, its space, tab, pane and commands", () => {
  assert.deepEqual(worktreeTarget(wts, "sambatechno/backoffice-v2-be", "feat/INT-661", spaceList2, paneList), openTarget);
  assert.equal(worktreeTarget(wts, "backoffice-v2-be", "feat/INT-661", spaceList2, paneList).path, "/w/INT-661");
});

test("worktreeTarget: other repo, other head, or missing input gives null", () => {
  assert.equal(worktreeTarget(wts, "sambatechno/other-repo", "feat/INT-661", spaceList2, paneList), null);
  assert.equal(worktreeTarget(wts, "sambatechno/backoffice-v2-be", "feat/OTHER", spaceList2, paneList), null);
  assert.equal(worktreeTarget(wts, "sambatechno/backoffice-v2-be", "", spaceList2, paneList), null);
  assert.equal(worktreeTarget(wts, "", "feat/INT-661", spaceList2, paneList), null);
  assert.equal(worktreeTarget(null, "sambatechno/backoffice-v2-be", "feat/INT-661", spaceList2, paneList), null);
});

test("R10: two repos with the same branch each get their own path and their own space", () => {
  const two = [{ repo: "a", path: "/w/a/X", branch: "feat/X" }, { repo: "b", path: "/w/b/X", branch: "feat/X" }];
  const sp = [{ id: "s1", machine: null, folder: "/w/a/X", tabs: [{ id: "ta" }] }, { id: "s2", machine: null, folder: "/w/b/X", tabs: [{ id: "tb" }] }];
  const ps = [{ pane: "pa", tab: "ta", cwd: "/w/a/X" }, { pane: "pb", tab: "tb", cwd: "/w/b/X" }];
  const a = worktreeTarget(two, "o/a", "feat/X", sp, ps);
  const b = worktreeTarget(two, "o/b", "feat/X", sp, ps);
  assert.deepEqual([a.path, a.space, a.pane], ["/w/a/X", "s1", "pa"]);
  assert.deepEqual([b.path, b.space, b.pane], ["/w/b/X", "s2", "pb"]);
});

test("R25: a space with no panes whose stored folder is the path matches, with space.select only", () => {
  const sp = [{ id: "e", machine: null, folder: "/w/INT-661", tabs: [] }];
  assert.deepEqual(worktreeSpace(sp, [], "/w/INT-661"), { space: "e", tab: null, pane: null });
  assert.deepEqual(worktreeTarget(wts, "o/backoffice-v2-be", "feat/INT-661", sp, []).commands, [["space.select", { id: "e" }]]);
});

test("R25: a space whose first pane is outside the path does not match, even with the path as its folder", () => {
  const sp = [{ id: "e", machine: null, folder: "/w/INT-661", tabs: [{ id: "t" }] }];
  assert.equal(worktreeSpace(sp, [{ pane: "p", tab: "t", cwd: "/w/other" }], "/w/INT-661"), null);
});

test("R20: the owner space with one pane inside the worktree is not picked", () => {
  const sp = [{ id: "own", machine: null, folder: "/w/root", tabs: [{ id: "t0" }] }, spaceList2[1]];
  const ps = [{ pane: "p3", tab: "t0", cwd: "/w/INT-661" }, { pane: "p0", tab: "t0", cwd: "/w/root" }, { pane: "p4", tab: "t0", cwd: "/w/root" }, ...paneList.slice(1)];
  assert.equal(worktreeSpace(sp, ps, "/w/INT-661").space, "s9");
  const t = goTarget([{ dir: "/runs/a", space: "own" }], sp, "/runs/a", wts, "o/backoffice-v2-be", "feat/INT-661", ps);
  assert.equal(t.space, "s9");
});

test("R28: the first pane of the space inside the path wins, a pane outside it (p1 at /w) is skipped", () => {
  const ps = [...paneList, { pane: "p5", tab: "t2", cwd: "/w/INT-661/other" }];
  assert.deepEqual(worktreeSpace(spaceList2, ps, "/w/INT-661"), { space: "s9", tab: "t2", pane: "p2" });
  const first = [{ pane: "p6", tab: "t1", cwd: "/w/INT-661" }, ...ps];
  assert.deepEqual(worktreeSpace(spaceList2, first, "/w/INT-661"), { space: "s9", tab: "t1", pane: "p6" });
});

test("R19: no space matches gives space null and a space.new command on the worktree folder", () => {
  const t = worktreeTarget(wts, "o/backoffice-v2-be", "feat/INT-661", [], []);
  assert.equal(t.space, null);
  assert.deepEqual(t.commands, [["space.new", { folder: "/w/INT-661", machine: "" }]]);
  assert.equal(worktreeTarget(wts, "o/backoffice-v2-be", "feat/INT-661", null, null).space, null);
});

test("a remote space is skipped", () => {
  const sp = spaceList2.map((s) => (s.id === "s9" ? { ...s, machine: "other" } : s));
  assert.equal(worktreeSpace(sp, paneList, "/w/INT-661"), null);
});

test("R29, R30: worktreeList adds the run's worktree when local has none, without a duplicate", () => {
  const fr = { worktree: "/w/INT-661", branch: "feat/INT-661", repoName: "backoffice-v2-be" };
  const one = [{ repo: "backoffice-v2-be", path: "/w/INT-661", branch: "feat/INT-661" }];
  assert.deepEqual(worktreeList({ ahead: 0 }, fr, "o/backoffice-v2-be"), one);
  assert.deepEqual(worktreeList(null, fr, null), one);
  assert.deepEqual(worktreeList({ worktrees: one }, fr, "o/backoffice-v2-be"), one);
  assert.deepEqual(worktreeList({ ahead: 0 }, { worktree: "/w/x" }, "o/r"), []);
});

test("R15: a run worktree whose branch is not the head gives no target for that head", () => {
  const list = worktreeList({}, { worktree: "/w/INT-661", branch: "feat/INT-661" }, "o/backoffice-v2-be");
  assert.equal(worktreeTarget(list, "o/backoffice-v2-be", "feat/OTHER", spaceList2, paneList), null);
});

test("R32: the live fixture goes to the INT-661 space, tab and pane", () => {
  const wt = "/Users/cataengineer/.herdr/worktrees/backoffice-v2-be/feat-int-661";
  const home = "/Users/cataengineer";
  const sp = [
    { id: "sp0738c890af4404b89c9d9bd292978074", machine: null, folder: home, tabs: [{ id: "ta" }] },
    { id: "spfa84dfc48c732ba3df02de1695e71cc9", machine: null, folder: `${home}/dotfiles`, tabs: [{ id: "t14" }, { id: "tw" }] },
    { id: "sp9a4731de1455289d2dfeb3939d078596", machine: null, folder: wt, tabs: [{ id: "tb8b9f438d6fa5c7f4291445816cb62d9d" }] },
  ];
  const ps = [
    { pane: "pa", tab: "ta", cwd: `${home}/dotfiles` },
    { pane: "p14", tab: "t14", cwd: `${home}/dotfiles` },
    { pane: "pw", tab: "tw", cwd: `${home}/Desktop/__WORK__` },
    { pane: "pf", tab: "tw", cwd: `${home}/.herdr/worktrees/backoffice-v2-be/feat-int-641` },
    { pane: "pee0f1d4d30f323994b6b8bbb31ee1d2a", tab: "tb8b9f438d6fa5c7f4291445816cb62d9d", cwd: wt },
  ];
  const list = worktreeList({ ahead: 0 }, { worktree: wt, branch: "feat/INT-661", repoName: "backoffice-v2-be" }, "sambatechno/backoffice-v2-be");
  assert.deepEqual(goTarget([], sp, "/runs/a", list, "sambatechno/backoffice-v2-be", "feat/INT-661", ps).commands, [
    ["space.select", { id: "sp9a4731de1455289d2dfeb3939d078596" }],
    ["tab.select", { id: "tb8b9f438d6fa5c7f4291445816cb62d9d" }],
    ["pane.focus", { pane: "pee0f1d4d30f323994b6b8bbb31ee1d2a" }],
  ]);
});

const alpha = { kind: "space", id: "s1", name: "Alpha", tooltip: "Go to space Alpha", commands: [["space.select", { id: "s1" }]] };
const both = [...spaceList, ...spaceList2];

test("goTarget: a worktree wins, else the run's space with kind and command, else null", () => {
  const runs = [{ dir: "/runs/a", space: "s1" }];
  const repo = "sambatechno/backoffice-v2-be";
  assert.deepEqual(goTarget(runs, both, "/runs/a", wts, repo, "feat/INT-661", paneList), openTarget);
  assert.deepEqual(goTarget(runs, both, "/runs/a", wts, repo, "feat/OTHER", paneList), alpha);
  assert.deepEqual(goTarget(runs, both, "/runs/a", wts, repo, null, paneList), alpha);
  assert.equal(goTarget(null, both, "/runs/a", wts, repo, "feat/OTHER", paneList), null);
});

test("goTarget: a worktree target never carries the run's owner space", () => {
  const runs = [{ dir: "/runs/a", space: "s1" }];
  const t = goTarget(runs, both, "/runs/a", wts, "sambatechno/backoffice-v2-be", "feat/INT-661", paneList);
  assert.equal(t.space, "s9");
});

const localRuns = [{ dir: "/runs/a", space: "s1" }];
const localWt = { path: "/w/INT-661", branch: "feat/x" };

test("R118 R119 R130 goTarget: no PR and an open worktree space selects space, tab, and pane", () => {
  const t = goTarget(localRuns, both, "/runs/a", [], null, null, paneList, localWt);
  assert.equal(t.kind, "worktree");
  assert.equal(t.space, "s9");
  assert.notEqual(t.space, "s1");
  assert.deepEqual(t.commands, [["space.select", { id: "s9" }], ["tab.select", { id: "t2" }], ["pane.focus", { pane: "p2" }]]);
});

test("R120 pathTarget: no space works in the path gives space.new", () => {
  const t = pathTarget("/w/none", "feat/y", both, paneList);
  assert.deepEqual(t.commands, [["space.new", { folder: "/w/none", machine: "" }]]);
  assert.equal(t.space, null);
});

test("R125 pathTarget tooltip: the branch, else the last part of the path", () => {
  assert.equal(pathTarget("/w/runs/a/repo", "feat/x", [], []).tooltip, "Go to worktree feat/x");
  assert.equal(pathTarget("/w/runs/a/repo", null, [], []).tooltip, "Go to worktree repo");
});

test("R122 R123 goTarget: no local path still gives the owner space, and null with no run", () => {
  assert.deepEqual(goTarget(localRuns, both, "/runs/a", [], null, null, paneList, null), alpha);
  assert.deepEqual(goTarget(localRuns, both, "/runs/a", [], null, null, paneList, { path: "" }), alpha);
  assert.equal(goTarget(null, both, "/runs/a", [], null, null, paneList, null), null);
});

test("R126 goTarget: the PR worktree wins over local", () => {
  const t = goTarget(localRuns, both, "/runs/a", wts, "sambatechno/backoffice-v2-be", "feat/INT-661", paneList, { path: "/w/other", branch: "feat/z" });
  assert.deepEqual(t, openTarget);
});

test("R124 goTarget: two local paths give two different targets", () => {
  const a = goTarget(localRuns, both, "/runs/a", [], null, null, paneList, localWt);
  const b = goTarget(localRuns, both, "/runs/a", [], null, null, paneList, { path: "/w/other", branch: "feat/z" });
  assert.equal(a.path, "/w/INT-661");
  assert.equal(b.path, "/w/other");
  assert.notDeepEqual(a, b);
});

test("pathTarget: an empty path gives null", () => {
  assert.equal(pathTarget("", "feat/x", both, paneList), null);
  assert.equal(pathTarget(null, "feat/x", both, paneList), null);
});

const cached = { run: "/runs/a", items: [{ id: 1 }, { id: 2 }], local: [{ id: "l" }], at: 123, open: "u1", sub: "files", details: [{ id: "d" }] };

test("restoreView: another run or no run gives null", () => {
  assert.equal(restoreView(cached, "/runs/b", false), null);
  assert.equal(restoreView(cached, null, false), null);
  assert.equal(restoreView(null, "/runs/a", false), null);
});

test("restoreView: no reset keeps open and sub (chat reopen)", () => {
  const v = restoreView(cached, "/runs/a", false);
  assert.equal(v.open, "u1");
  assert.equal(v.sub, "files");
});

test("restoreView: reset clears open and keeps the rows, local, and details", () => {
  const v = restoreView(cached, "/runs/a", true);
  assert.equal(v.open, null);
  assert.equal(v.sub, "overview");
  assert.ok(v.items.length > 0);
  assert.deepEqual(v.items, cached.items);
  assert.deepEqual(v.local, cached.local);
  assert.deepEqual(v.details, cached.details);
});

test("restoreView: after a reset a cache on files starts on overview", () => {
  assert.equal(restoreView({ ...cached, sub: "files" }, "/runs/a", true).sub, "overview");
  assert.equal(restoreView({ run: "/runs/a" }, "/runs/a", false).sub, "overview");
});

const rawAnn = (path, level, start, end, extra = {}) => ({
  path, annotationLevel: level, title: `t${start}`, message: `m${start}`,
  location: { start: { line: start }, end: { line: end } }, ...extra,
});
const annNode = (runs) => ({ head: { nodes: [{ commit: { statusCheckRollup: { contexts: { nodes: runs } } } }] } });
const annRun = {
  name: "sonar", status: "COMPLETED", conclusion: "FAILURE", detailsUrl: "https://sonar.example/run/1",
  annotations: { nodes: [rawAnn("src/a.go", "FAILURE", 20, 20), rawAnn("src/a.go", null, 5, 8), rawAnn("src/gone.go", "WARNING", 9, 9)] },
};
const ctxRun = { context: "ci/status", state: "SUCCESS", targetUrl: "https://ci.example/1" };

test("detailOf: maps the annotations of a check run with the fields of R2", () => {
  const d = detailOf(annNode([annRun, ctxRun]));
  assert.equal(d.annotations.length, 3);
  assert.deepEqual(d.annotations[0], {
    path: "src/a.go", startLine: 20, endLine: 20, level: "failure", title: "t20", message: "m20",
    check: "sonar", url: "https://sonar.example/run/1",
  });
  assert.equal(d.annotations[2].level, "warning");
  assert.equal(d.annotations[1].endLine, 8);
  assert.equal(d.checks.length, 2);
});

test("annotationOf: a null or unknown level is a notice, a missing field gets a default", () => {
  assert.equal(detailOf(annNode([annRun])).annotations[1].level, "notice");
  assert.equal(annotationOf({ annotationLevel: "SOMETHING" }, "c", null).level, "notice");
  assert.deepEqual(annotationOf({}, "c", null), {
    path: "", startLine: 0, endLine: 0, level: "notice", title: "", message: "", check: "c", url: null,
  });
});

test("detailOf: 100 annotations of one check run all come through", () => {
  const nodes = Array.from({ length: 100 }, (_, i) => rawAnn("src/a.go", "NOTICE", i + 1, i + 1));
  assert.equal(detailOf(annNode([{ name: "big", annotations: { nodes } }])).annotations.length, 100);
});

test("detailOf: a node with no annotations gives an empty list", () => {
  assert.deepEqual(detailOf(annNode([ctxRun, { name: "unit", conclusion: "SUCCESS" }])).annotations, []);
  assert.deepEqual(detailOf({}).annotations, []);
});

test("detailOf: the output is the same after a JSON round trip", () => {
  const d = detailOf(annNode([annRun, ctxRun]));
  assert.deepEqual(JSON.parse(JSON.stringify(d)), d);
});

test("annotationGroups: sorts by start line and drops paths that are not in files", () => {
  const { annotations } = detailOf(annNode([annRun]));
  const { groups, shown } = annotationGroups([{ path: "src/a.go" }], annotations);
  assert.deepEqual(groups.get("src/a.go").map((a) => a.startLine), [5, 20]);
  assert.equal(shown.length, 2);
});

test("annotationGroups: with no files the result is empty and has no other key", () => {
  const mk = (path, startLine) => ({ path, startLine, endLine: startLine, level: "notice" });
  const result = annotationGroups([], [mk("z", 9), mk("b", 3), mk("z", 2)]);
  assert.equal(result.groups.size, 0);
  assert.deepEqual(result.shown, []);
  assert.equal("other" in result, false);
});

const lv = (path, level, startLine = 1) => ({ path, startLine, endLine: startLine, level });

test("annotationCounts: counts failures and warnings, notices add to neither", () => {
  const annotations = [
    lv("a", "failure"), lv("a", "failure", 2), lv("a", "warning", 3), lv("a", "notice", 4), lv("a", null, 5),
    lv(".github/x", "failure"), lv(".github/x", "warning"),
  ];
  assert.deepEqual(annotationCounts([{ path: "a" }], annotations), { failure: 2, warning: 1, shown: 5 });
});

test("annotationCounts: annotations only outside the files give shown 0", () => {
  const counts = annotationCounts([{ path: "a" }], [lv("b", "failure"), lv("c", "warning")]);
  assert.deepEqual(counts, { failure: 0, warning: 0, shown: 0 });
});

test("annotationCounts: an empty list and undefined annotations give all 0", () => {
  const zero = { failure: 0, warning: 0, shown: 0 };
  assert.deepEqual(annotationCounts([{ path: "a" }], []), zero);
  assert.deepEqual(annotationCounts([{ path: "a" }], undefined), zero);
});

test("annotationCounts: header counts come from a detail that went through JSON", () => {
  const d = JSON.parse(JSON.stringify(detailOf(annNode([annRun, ctxRun]))));
  assert.deepEqual(annotationCounts([{ path: "src/a.go" }], d.annotations), { failure: 1, warning: 0, shown: 2 });
});

test("annotationCounts: a detail with no annotations key gives all 0", () => {
  const d = { files: [{ path: "a" }] };
  assert.deepEqual(annotationCounts(d.files, d.annotations), { failure: 0, warning: 0, shown: 0 });
});

test("annotationHeading: three levels, one line and a line range", () => {
  const h = (level, startLine, endLine) => annotationHeading({ level, startLine, endLine });
  assert.equal(h("failure", 5, 5), "Check failure on line 5");
  assert.equal(h("warning", 5, 9), "Check warning on lines 5\u20139");
  assert.equal(h("notice", 1, 1), "Check notice on line 1");
});

test("worstLevel: failure beats warning beats notice", () => {
  const l = (...levels) => levels.map((level) => ({ level }));
  assert.equal(worstLevel(l("notice", "warning", "failure")), "failure");
  assert.equal(worstLevel(l("notice", "warning")), "warning");
  assert.equal(worstLevel(l("notice")), "notice");
});

test("github.js: annotations only in the detail query, and no new GraphQL call", () => {
  const src = readFileSync(new URL("../github.js", import.meta.url), "utf8");
  const fragment = src.slice(src.indexOf("const FRAGMENT"), src.indexOf("async function gh"));
  assert.ok(fragment.length > 0);
  assert.ok(!fragment.includes("annotations"));
  const detail = src.slice(src.indexOf("const DETAIL"));
  assert.equal(detail.split("annotations(first: 100)").length - 1, 1);
  assert.equal(src.split('"api", "graphql"').length - 1, 2);
});

test("R159 R169 busyLive: no time field is not a lock", () => {
  assert.equal(busyLive({ run: "/r", label: "push" }, 5000), false);
  assert.equal(busyLive(null), false);
});

test("R160 R169 busyLive: a fresh lock is live", () => {
  assert.equal(busyLive({ run: "/r", label: "push", at: 1000 }, 1000 + BUSY_STALE_MS), true);
});

test("R162 R169 busyLive: an older lock is released", () => {
  assert.equal(busyLive({ run: "/r", label: "push", at: 1000 }, 1000 + BUSY_STALE_MS + 1), false);
});

test("R165 R169 busyLive: the check ignores the run, so the caller compares run", () => {
  assert.equal(busyLive({ run: "/other", label: "push", at: 1000 }, 2000), true);
});

test("R162 beat is shorter than stale", () => {
  assert.ok(BUSY_BEAT_MS * 2 < BUSY_STALE_MS);
});

test("runPrField: a row with a number asks for that pull request, any other row for the newest one of its branch", () => {
  const byNumber = runPrField({ repo: "acme/shop", branch: "feat/x", prNumber: 7 }, 2);
  assert.equal(byNumber, 'r2: repository(owner: "acme", name: "shop") { pullRequest(number: 7) { ...P } }');
  const byBranch = runPrField({ repo: "acme/shop", branch: "feat/x", prNumber: null }, 0);
  assert.match(byBranch, /^r0: repository\(owner: "acme", name: "shop"\) \{\s+pullRequests\(headRefName: "feat\/x", first: 1, /);
  assert.ok(!byBranch.includes("pullRequest(number"));
});

test("runPrField: a number that is no whole number above 0 never goes into the query", () => {
  for (const prNumber of [0, -1, 1.5, "7) { id } x: pullRequest(number: 1", undefined, NaN]) {
    const field = runPrField({ repo: "acme/shop", branch: "feat/x", prNumber }, 0);
    assert.ok(field.includes('pullRequests(headRefName: "feat/x"'), `prNumber ${String(prNumber)} must fall back to the branch`);
    assert.ok(!field.includes("pullRequest(number"), `prNumber ${String(prNumber)} went into the query`);
  }
  assert.ok(runPrField({ repo: "acme/shop", branch: "feat/x", prNumber: "12" }, 0).includes("pullRequest(number: 12)"));
});

test("runPrNode reads the pull request of both field shapes", () => {
  assert.deepEqual(runPrNode({ pullRequest: { number: 7 } }), { number: 7 });
  assert.deepEqual(runPrNode({ pullRequests: { nodes: [{ number: 9 }, { number: 8 }] } }), { number: 9 });
  assert.equal(runPrNode({ pullRequests: { nodes: [] } }), null);
  assert.equal(runPrNode({ pullRequest: null }), null);
  assert.equal(runPrNode(undefined), null);
});

test("prUrlLines splits the add box into pull request URLs and other lines", () => {
  const text = "  https://github.com/acme/shop/pull/7  \n\nhttps://github.com/acme/shop/pull/7\nhttps://github.com/acme/shop/pull/8/files\nACME-12\nhttp://github.com/acme/shop/pull/9\n--yes\n";
  assert.deepEqual(prUrlLines(text), {
    urls: ["https://github.com/acme/shop/pull/7", "https://github.com/acme/shop/pull/8/files"],
    bad: ["ACME-12", "http://github.com/acme/shop/pull/9", "--yes"],
  });
  assert.deepEqual(prUrlLines(""), { urls: [], bad: [] });
  assert.deepEqual(prUrlLines(null), { urls: [], bad: [] });
});

test("addPrArgs ends the flags before the URLs", () => {
  assert.deepEqual(addPrArgs("/ws/.forge/runs/r1", ["https://github.com/acme/shop/pull/7"]),
    ["pr", "add", "--run", "/ws/.forge/runs/r1", "--", "https://github.com/acme/shop/pull/7"]);
});

test("localFiles joins the diff counts, the commits not pushed, and the status", () => {
  const numstat = "3\t1\tsrc/a.ts\0" + "2\t0\tsrc/b.ts\0" + "-\t-\timg.png\0";
  const names = "src/a.ts\0img.png\0";
  const status = "M  src/a.ts\0" + " M src/b.ts\0" + " M src/c.ts\0" + "?? notes/new.md\0";
  assert.deepEqual(localFiles(numstat, names, status), [
    { path: "img.png", add: 0, del: 0, binary: true, committed: true, uncommitted: false, fresh: false },
    { path: "notes/new.md", add: 0, del: 0, binary: false, committed: false, uncommitted: true, fresh: true },
    { path: "src/a.ts", add: 3, del: 1, binary: false, committed: true, uncommitted: true, fresh: false },
    { path: "src/b.ts", add: 2, del: 0, binary: false, committed: false, uncommitted: true, fresh: false },
  ]);
  assert.deepEqual(localFiles("", "", ""), []);
  assert.deepEqual(localFiles(null, undefined, null), []);
});

test("localBadges names why a file is local", () => {
  assert.deepEqual(localBadges({ committed: true, uncommitted: true, fresh: false }), ["not pushed", "not committed"]);
  assert.deepEqual(localBadges({ committed: true, uncommitted: false, fresh: false }), ["not pushed"]);
  assert.deepEqual(localBadges({ committed: false, uncommitted: true, fresh: true }), ["new"]);
});

test("lineCount counts lines with or without the last newline", () => {
  assert.equal(lineCount(""), 0);
  assert.equal(lineCount("a"), 1);
  assert.equal(lineCount("a\nb\n"), 2);
});

test("newFilePatch shows a new file as added lines", () => {
  assert.equal(newFilePatch("a\nb\n"), "@@ -0,0 +1,2 @@\n+a\n+b");
  assert.equal(newFilePatch(""), "");
  assert.equal(newFilePatch("a\0b"), null);
  assert.deepEqual(diffRows(newFilePatch("x\n")), [{ kind: "@", text: "@@ -0,0 +1,1 @@" }, { kind: "+", number: 1, text: "x" }]);
  assert.equal(newFilePatch(Array(2000).fill("l").join("\n")).split("\n").length, 1501);
});

test("localAutoOpen opens the local files up to AUTO_OPEN_LINES changed lines", () => {
  assert.equal(localAutoOpen([{ add: 2000, del: 1000 }]), true);
  assert.equal(localAutoOpen([{ add: 2000, del: 1001 }]), false);
  assert.equal(localAutoOpen([]), true);
});
