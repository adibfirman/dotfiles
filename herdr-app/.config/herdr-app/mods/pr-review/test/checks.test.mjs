import { test } from "node:test";
import assert from "node:assert/strict";
import { applyChecks, finishCheck } from "../checks.js";
import { newCard, cardKey } from "../board.js";

const NOW = new Date("2026-11-25T10:00:00.000Z");
const LATER = new Date("2026-11-25T12:00:00.000Z");
const pr = (n) => ({ owner: "o", repo: "r", number: n });
const card = (n, step, over = {}) => ({
  ...newCard({
    pr: pr(n), title: `t${n}`, author: "a", thread_url: "u", channel: "c",
    mention_text: "m", mentioned_at: "x", step,
  }, NOW),
  ...over,
});
const board = (...cards) => ({ last_fetch: "", last_check: "", fetch_workspace: "", fetch_started: "", cards });
const key = (n) => cardKey(pr(n));
const review = (state, over = {}) => ({
  state, url: "https://gh/review", commit_sha: "c1", submitted_at: "2026-11-25T09:00:00Z", ...over,
});
const info = (over = {}) => ({
  state: "OPEN", head_sha: "c3", me: "me", my_review: null, dismissed: false, commits: [], comments: [], ...over,
});

test("R74: MERGED and CLOSED cards are dropped and returned", () => {
  const b = board(card(1, "inbox"), card(2, "waiting"), card(3, "inbox"));
  const infos = new Map([
    [key(1), info({ state: "MERGED" })],
    [key(2), info({ state: "CLOSED" })],
    [key(3), info()],
  ]);
  const { board: next, dropped } = applyChecks(b, infos, LATER);
  assert.deepEqual(next.cards.map((c) => c.pr.number), [3]);
  assert.deepEqual(dropped.map((c) => c.pr.number), [1, 2]);
});

test("R77: a card with no info stays unchanged", () => {
  const b = board(card(1, "waiting"));
  const { board: next, dropped } = applyChecks(b, new Map(), LATER);
  assert.deepEqual(next, b);
  assert.deepEqual(dropped, []);
});

test("R78: an inbox card with my review moves to waiting", () => {
  const b = board(card(1, "inbox"), card(2, "inbox"));
  const infos = new Map([
    [key(1), info({ my_review: review("COMMENTED") })],
    [key(2), info()],
  ]);
  const { board: next } = applyChecks(b, infos, LATER);
  assert.equal(next.cards[0].step, "waiting");
  assert.equal(next.cards[1].step, "inbox");
  assert.equal(next.cards[0].head_sha, "c3");
});

test("R79: a waiting card gets verdict, review_url, dismissed, new_commits, new_comments", () => {
  const b = board(card(1, "waiting", { news_seen_at: "", news_seen_sha: "" }));
  const infos = new Map([[key(1), info({
    my_review: review("CHANGES_REQUESTED"),
    dismissed: true,
    commits: [
      { oid: "c1", date: "2026-11-25T08:00:00Z" },
      { oid: "c2", date: "2026-11-25T09:30:00Z" },
      { oid: "c3", date: "2026-11-25T09:40:00Z" },
    ],
    comments: [{ author: "bob", bot: false, at: "2026-11-25T09:50:00Z" }],
  })]]);
  const c = applyChecks(b, infos, LATER).board.cards[0];
  assert.equal(c.verdict, "request_changes");
  assert.equal(c.review_url, "https://gh/review");
  assert.equal(c.dismissed, true);
  assert.equal(c.new_commits, 2);
  assert.equal(c.new_comments, 1);
  assert.equal(c.step, "waiting");
  assert.equal(c.changed_at, LATER.toISOString());
});

test("R79: verdict maps approved to approve and other states to comment", () => {
  const b = board(card(1, "waiting"), card(2, "waiting"));
  const infos = new Map([
    [key(1), info({ my_review: review("APPROVED") })],
    [key(2), info({ my_review: review("COMMENTED") })],
  ]);
  const { board: next } = applyChecks(b, infos, LATER);
  assert.equal(next.cards[0].verdict, "approve");
  assert.equal(next.cards[1].verdict, "comment");
});

test("an info for an unknown PR adds no card", () => {
  const b = board(card(1, "inbox"));
  const infos = new Map([[key(9), info({ my_review: review("APPROVED") })]]);
  const { board: next, dropped } = applyChecks(b, infos, LATER);
  assert.equal(next.cards.length, 1);
  assert.deepEqual(dropped, []);
});

test("R83: finishCheck sets last_check to now as ISO", () => {
  const next = finishCheck(board(), LATER);
  assert.equal(next.last_check, "2026-11-25T12:00:00.000Z");
});
