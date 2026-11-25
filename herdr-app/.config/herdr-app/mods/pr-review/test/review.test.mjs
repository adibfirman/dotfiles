import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  FIRST_MESSAGE, AGENT_GONE, reviewDir, insideRoot, safeRemoveArgs, cloneSteps, spaceName,
  renderReviewBrief, parseReviewResult, reviewStep, isFinished, startPatch, failPatch,
} from "../review.js";

const ROOT = "/home/u/data/pr-review";
const PR = { owner: "acme", repo: "shop", number: 42 };
const SHA = "abc1234def5678";
const card = (extra = {}) => ({ pr: PR, title: "Fix cart", head_sha: SHA, thread_url: "", ...extra });
const template = readFileSync(new URL("../review-brief.md", import.meta.url), "utf8");

test("R85: review folder and clone commands", () => {
  const dir = reviewDir(ROOT, PR);
  assert.equal(dir, `${ROOT}/reviews/acme/shop-42`);
  assert.deepEqual(cloneSteps(PR, dir), [
    { cmd: "gh", args: ["repo", "clone", "acme/shop", `${dir}/repo`, "--", "--filter=blob:none"] },
    { cmd: "git", args: ["fetch", "origin", "pull/42/head"], cwd: `${dir}/repo` },
    { cmd: "git", args: ["checkout", "--detach", "FETCH_HEAD"], cwd: `${dir}/repo` },
  ]);
});

test("R86: brief holds the URL and the head SHA and no placeholder", () => {
  const url = "https://github.com/acme/shop/pull/42";
  for (const thread_url of ["", "https://slack.example/t/1"]) {
    const text = renderReviewBrief(template, card({ thread_url }), url);
    assert.ok(text.includes(url));
    assert.ok(text.includes(SHA));
    assert.ok(!text.includes("{{"));
  }
  assert.ok(renderReviewBrief(template, card(), url).includes("Do not post to Slack: this PR has no Slack thread."));
  const withThread = renderReviewBrief(template, card({ thread_url: "https://slack.example/t/1" }), url);
  assert.ok(withThread.includes("Slack thread: https://slack.example/t/1"));
  assert.ok(withThread.includes("Post the recap to the Slack thread"));
  assert.ok(withThread.includes("the board never reads half a file"));
});

test("R87: space name and first message", () => {
  assert.equal(spaceName(card()), "🔍 shop #42 Fix cart");
  assert.equal(FIRST_MESSAGE, "Read ./brief.md and follow it.");
});

test("R89: start patch", () => {
  assert.deepEqual(startPatch(), { step: "cloning", question: "", error: "", verdict: "" });
});

test("R90: no result and a working agent gives reviewing", () => {
  assert.deepEqual(reviewStep(parseReviewResult(null), "working", true), { step: "reviewing" });
});

test("R91: no result and a waiting agent gives asks", () => {
  for (const status of ["blocked", "idle", "done"]) {
    assert.deepEqual(reviewStep({ kind: "none" }, status, true), { step: "asks" });
  }
});

test("R92: a question gives asks with the question", () => {
  const r = parseReviewResult('{"question":"Merge it?"}');
  assert.deepEqual(r, { kind: "asks", question: "Merge it?" });
  assert.deepEqual(reviewStep(r, "working", true), { step: "asks", question: "Merge it?" });
});

test("R93: an error gives failed with the error", () => {
  const r = parseReviewResult('{"error":"gh failed"}');
  assert.deepEqual(r, { kind: "failed", error: "gh failed" });
  assert.deepEqual(reviewStep(r, "idle", true), { step: "failed", error: "gh failed" });
});

test("R94: a verdict with a sha gives waiting", () => {
  const text = JSON.stringify({ verdict: "approve", review_url: "https://r", sha: SHA });
  const r = parseReviewResult(text);
  assert.deepEqual(r, { kind: "waiting", verdict: "approve", sha: SHA, review_url: "https://r" });
  assert.deepEqual(reviewStep(r, "idle", true), {
    step: "waiting", verdict: "approve", reviewed_sha: SHA, review_url: "https://r", question: "", error: "",
  });
  assert.equal(parseReviewResult('{"verdict":"maybe","sha":"abc1234"}').kind, "invalid");
  assert.equal(parseReviewResult('{"verdict":"comment","sha":"xyz"}').kind, "invalid");
});

test("R95: an invalid result fails only when the agent no longer works", () => {
  assert.equal(parseReviewResult("{nope").kind, "invalid");
  assert.deepEqual(reviewStep({ kind: "invalid" }, "idle", true), { step: "failed", error: "the result is not valid" });
  assert.equal(reviewStep({ kind: "invalid" }, "working", true), null);
});

test("R96: no result and no agent gives failed", () => {
  assert.deepEqual(reviewStep({ kind: "none" }, "", false), { step: "failed", error: AGENT_GONE });
  assert.equal(AGENT_GONE, "the agent stopped without a result");
});

test("R97: only a waiting patch finishes the review", () => {
  assert.equal(isFinished({ step: "waiting" }), true);
  assert.equal(isFinished({ step: "asks" }), false);
  assert.equal(isFinished({ step: "failed" }), false);
  assert.equal(isFinished(null), false);
});

test("R98: removal stays inside the root", () => {
  assert.equal(insideRoot(ROOT, `${ROOT}/reviews/a/b-1`), true);
  assert.equal(insideRoot(ROOT, "/etc"), false);
  assert.equal(insideRoot(ROOT, `${ROOT}/../x`), false);
  assert.equal(insideRoot(ROOT, ROOT), false);
  assert.equal(insideRoot(ROOT, `${ROOT}/`), false);
  assert.equal(insideRoot(ROOT, `${ROOT}-other/x`), false);
  assert.throws(() => safeRemoveArgs(ROOT, "/etc"));
  assert.throws(() => safeRemoveArgs(ROOT, `${ROOT}/../x`));
  assert.deepEqual(safeRemoveArgs(ROOT, `${ROOT}/reviews/a/b-1`), ["rm", ["-rf", `${ROOT}/reviews/a/b-1`]]);
});

test("R99: fail patch", () => {
  assert.deepEqual(failPatch("clone failed"), { step: "failed", error: "clone failed" });
});

test("R89, R90, R96: the poll skips a cloning card that has no workspace", () => {
  const source = readFileSync(new URL("../review-run.js", import.meta.url), "utf8");
  const body = source.slice(source.indexOf("export async function pollReviews"), source.indexOf("export async function dropCard"));
  const skip = body.indexOf('if (card.step === "cloning" && !card.workspace) continue;');
  assert.ok(skip > -1);
  assert.ok(skip < body.indexOf("readTextFile"));
  assert.ok(skip < body.indexOf("setCard"));
});
