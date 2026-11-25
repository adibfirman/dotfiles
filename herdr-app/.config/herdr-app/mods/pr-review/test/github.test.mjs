import { test } from "node:test";
import assert from "node:assert/strict";
import { chunk, buildQuery, parseChecks, newsCounts, runGh } from "../github.js";

const prsOf = (n) => Array.from({ length: n }, (_, i) => ({ owner: "o", repo: "r", number: i + 1 }));

function fakeExec(handler) {
  const calls = [];
  const exec = async (cmd, args) => {
    calls.push({ cmd, args });
    return handler(cmd, args);
  };
  return { exec, calls };
}

const node = (n) => ({
  state: "OPEN",
  headRefOid: "h",
  title: `T${n}`,
  author: { login: "bob" },
  commits: { nodes: [] },
  comments: { nodes: [] },
  reviewThreads: { nodes: [] },
  reviews: { nodes: [] },
});

function graphqlReply(args) {
  const q = args[args.length - 1];
  const data = {};
  for (const m of q.matchAll(/p(\d+): repository/g)) data[`p${m[1]}`] = { pullRequest: node(m[1]) };
  return { code: 0, stdout: JSON.stringify({ data }), stderr: "" };
}

test("R73: chunk splits into batches of 40", () => {
  assert.deepEqual(chunk(prsOf(85)).map((b) => b.length), [40, 40, 5]);
});

test("buildQuery escapes names and has one alias per PR", () => {
  const q = buildQuery([{ owner: 'o"x', repo: "r", number: 3 }, ...prsOf(1)]);
  assert.match(q, /p0: repository\(owner: "o\\"x"/);
  assert.match(q, /p1: repository/);
});

test("R72 R73: 85 PRs give 3 graphql calls, all with cmd gh", async () => {
  const { exec, calls } = fakeExec((cmd, args) =>
    args[1] === "user" ? { code: 0, stdout: "me\n", stderr: "" } : graphqlReply(args),
  );
  const res = await runGh({ exec, prs: prsOf(85) });
  assert.equal(res.ok, true);
  assert.equal(res.login, "me");
  assert.equal(res.infos.size, 85);
  const gql = calls.filter((c) => c.args[1] === "graphql");
  assert.equal(gql.length, 3);
  for (const c of gql) assert.ok((c.args[3].match(/: repository\(/g) ?? []).length <= 40);
  assert.ok(calls.every((c) => c.cmd === "gh"));
});

test("R84: non-zero exit with stdout is parsed, without stdout gives ok false", async () => {
  const withOut = fakeExec((cmd, args) =>
    args[1] === "user" ? { code: 0, stdout: "me", stderr: "" } : { ...graphqlReply(args), code: 1 },
  );
  assert.equal((await runGh({ exec: withOut.exec, prs: prsOf(2) })).ok, true);
  const noOut = fakeExec((cmd, args) =>
    args[1] === "user" ? { code: 0, stdout: "me", stderr: "" } : { code: 1, stdout: "", stderr: " boom \n" },
  );
  const res = await runGh({ exec: noOut.exec, prs: prsOf(2) });
  assert.equal(res.ok, false);
  assert.equal(res.error, "boom");
});

test("a PR missing in the response is absent from the map", () => {
  const map = parseChecks({ data: { p0: { pullRequest: node(0) }, p1: { pullRequest: null } } }, prsOf(2), "me");
  assert.deepEqual([...map.keys()], ["o/r#1"]);
});

test("parseChecks: newest non-pending review, dismissed flag, bots, unresolved threads", () => {
  const pr = node(0);
  pr.reviews.nodes = [
    { author: { login: "me" }, state: "APPROVED", submittedAt: "2026-01-01T00:00:00Z", commit: { oid: "a" } },
    { author: { login: "me" }, state: "DISMISSED", submittedAt: "2026-01-02T00:00:00Z", commit: { oid: "b" } },
    { author: { login: "me" }, state: "PENDING", submittedAt: "2026-01-03T00:00:00Z", commit: { oid: "c" } },
    { author: { login: "x" }, state: "APPROVED", submittedAt: "2026-01-04T00:00:00Z", commit: { oid: "d" } },
  ];
  pr.comments.nodes = [{ author: { login: "ci[bot]", __typename: "User" }, createdAt: "t1" }];
  pr.reviewThreads.nodes = [
    { isResolved: false, comments: { nodes: [{ author: { login: "z", __typename: "Bot" }, createdAt: "t2" }] } },
    { isResolved: true, comments: { nodes: [{ author: { login: "y", __typename: "User" }, createdAt: "t3" }] } },
  ];
  const info = parseChecks({ data: { p0: { pullRequest: pr } } }, prsOf(1), "me").get("o/r#1");
  assert.deepEqual(info.my_review, { commit_sha: "b", submitted_at: "2026-01-02T00:00:00Z", state: "DISMISSED" });
  assert.equal(info.dismissed, true);
  assert.deepEqual(info.comments.map((c) => [c.author, c.bot]), [["ci[bot]", true], ["z", true]]);
});

const c = (oid, date) => ({ oid, date });
const base = {
  me: "me",
  head_sha: "c4",
  my_review: { commit_sha: "c1", submitted_at: "2026-01-02T00:00:00Z", state: "APPROVED" },
  commits: [c("c1", "2026-01-01T00:00:00Z"), c("c2", "2026-01-03T00:00:00Z"), c("c3", "2026-01-04T00:00:00Z"), c("c4", "2026-01-05T00:00:00Z")],
  comments: [],
};

test("R80: 3 commits after the review commit give 3", () => {
  assert.equal(newsCounts(base, {}).new_commits, 3);
});

test("R80: head equal to the review commit gives 0", () => {
  const info = { ...base, head_sha: "c1" };
  assert.equal(newsCounts(info, {}).new_commits, 0);
});

test("no review gives zero counts", () => {
  assert.deepEqual(newsCounts({ ...base, my_review: null }, {}), { new_commits: 0, new_comments: 0 });
});

test("R81: review commit missing counts commits dated after the review, minimum 1", () => {
  const gone = { ...base, my_review: { ...base.my_review, commit_sha: "old" } };
  assert.equal(newsCounts({ ...gone, commits: [c("c3", "2026-01-04T00:00:00Z"), c("c4", "2026-01-05T00:00:00Z")] }, {}).new_commits, 2);
  assert.equal(newsCounts({ ...gone, commits: [c("c3", "2026-01-01T00:00:00Z"), c("c4", "2026-01-01T01:00:00Z")] }, {}).new_commits, 1);
});

test("R82: bot, own and old comments are not counted", () => {
  const info = {
    ...base,
    comments: [
      { author: "ann", bot: false, at: "2026-01-03T00:00:00Z" },
      { author: "ci", bot: true, at: "2026-01-03T00:00:00Z" },
      { author: "me", bot: false, at: "2026-01-03T00:00:00Z" },
      { author: "bo", bot: false, at: "2026-01-01T00:00:00Z" },
    ],
  };
  assert.equal(newsCounts(info, {}).new_comments, 1);
});

test("R32: seen later than the review counts only later items", () => {
  const info = {
    ...base,
    comments: [
      { author: "ann", bot: false, at: "2026-01-03T00:00:00Z" },
      { author: "ann", bot: false, at: "2026-01-06T00:00:00Z" },
    ],
  };
  const res = newsCounts(info, { at: "2026-01-05T12:00:00Z", sha: "c3" });
  assert.equal(res.new_commits, 1);
  assert.equal(res.new_comments, 1);
});
