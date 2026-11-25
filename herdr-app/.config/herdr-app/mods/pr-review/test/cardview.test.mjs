import { test } from "node:test";
import assert from "node:assert/strict";
import { actionsFor, detailRows, hasNews, prUrl } from "../cardview.js";

const card = (over = {}) => ({
  pr: { owner: "acme", repo: "api", number: 7 },
  title: "Fix it",
  author: "sam",
  thread_url: "https://slack.example/t",
  step: "inbox",
  verdict: "",
  new_commits: 0,
  new_comments: 0,
  dismissed: false,
  workspace: "",
  question: "",
  error: "",
  ...over,
});

test("detailRows: all ten labels are present, empty values show '-' (R28)", () => {
  const rows = detailRows(card());
  assert.deepEqual(rows.map((r) => r[0]), [
    "Title", "Author", "PR", "Slack thread", "Step", "Verdict",
    "New commits", "New comments", "Question", "Error",
  ]);
  const map = Object.fromEntries(rows);
  assert.equal(map.PR, "https://github.com/acme/api/pull/7");
  assert.equal(map.Verdict, "-");
  assert.equal(map.Error, "-");
  assert.equal(map["New commits"], "0");
});

test("actionsFor: inbox and failed give Review (R29)", () => {
  assert.equal(actionsFor(card({ step: "inbox" }))[0], "Review");
  assert.equal(actionsFor(card({ step: "failed" }))[0], "Review");
  assert.ok(!actionsFor(card({ step: "reviewing" })).includes("Review"));
});

test("actionsFor: waiting gives Review again (R30)", () => {
  assert.ok(actionsFor(card({ step: "waiting" })).includes("Review again"));
  assert.ok(!actionsFor(card({ step: "inbox" })).includes("Review again"));
});

test("actionsFor: Mark seen only for waiting with news (R31)", () => {
  assert.ok(!actionsFor(card({ step: "waiting" })).includes("Mark seen"));
  assert.ok(actionsFor(card({ step: "waiting", new_commits: 2 })).includes("Mark seen"));
  assert.ok(actionsFor(card({ step: "waiting", new_comments: 1 })).includes("Mark seen"));
  assert.ok(actionsFor(card({ step: "waiting", dismissed: true })).includes("Mark seen"));
  assert.ok(!actionsFor(card({ step: "inbox", new_commits: 2 })).includes("Mark seen"));
  assert.equal(hasNews(card()), false);
});

test("actionsFor: Go to agent needs a workspace (R33)", () => {
  assert.ok(!actionsFor(card()).includes("Go to agent"));
  assert.ok(actionsFor(card({ workspace: "w1" })).includes("Go to agent"));
});

test("actionsFor: Open PR is always present and prUrl is right (R34)", () => {
  assert.ok(actionsFor(card({ step: "asks" })).includes("Open PR"));
  assert.equal(prUrl(card()), "https://github.com/acme/api/pull/7");
});

test("actionsFor: Remove is always last (R35)", () => {
  const list = actionsFor(card({ step: "waiting", new_commits: 1, workspace: "w" }));
  assert.equal(list.at(-1), "Remove");
  assert.deepEqual(list, ["Review again", "Mark seen", "Go to agent", "Open PR", "Remove"]);
});
