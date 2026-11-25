import { test } from "node:test";
import assert from "node:assert/strict";
import { POLL_MS, fetchDue, checkDue, autoReviewPicks } from "../timers.js";

const T0 = Date.parse("2026-11-25T10:00:00.000Z");
const MIN = 60000;
const ON = {
  auto_fetch: true, fetch_minutes: 15, auto_check: true, check_minutes: 2, auto_review: true, max_reviews: 2,
};
const OFF = { ...ON, auto_fetch: false, auto_check: false, auto_review: false };
const board = { last_fetch: new Date(T0).toISOString(), last_check: new Date(T0).toISOString() };

test("R100: fetch is due after fetch_minutes and not before", () => {
  const args = { settings: ON, board, lastTry: 0, running: false };
  assert.equal(fetchDue({ ...args, now: T0 + 15 * MIN }), true);
  assert.equal(fetchDue({ ...args, now: T0 + 15 * MIN - 1 }), false);
});

test("R100: the later of last fetch and last try wins", () => {
  const args = { settings: ON, board, running: false };
  assert.equal(fetchDue({ ...args, lastTry: T0 + 10 * MIN, now: T0 + 15 * MIN }), false);
  assert.equal(fetchDue({ ...args, lastTry: T0 + 10 * MIN, now: T0 + 25 * MIN }), true);
  assert.equal(fetchDue({ ...args, lastTry: T0 - 60 * MIN, now: T0 + 15 * MIN }), true);
});

test("R100: an empty last fetch is due", () => {
  assert.equal(fetchDue({ settings: ON, board: { last_fetch: "" }, lastTry: 0, running: false, now: T0 }), true);
});

test("R100: a running fetch is not due", () => {
  assert.equal(fetchDue({ settings: ON, board, lastTry: 0, running: true, now: T0 + 60 * MIN }), false);
});

test("R101: check is due after check_minutes and not before", () => {
  const args = { settings: ON, board, lastTry: 0, running: false };
  assert.equal(checkDue({ ...args, now: T0 + 2 * MIN }), true);
  assert.equal(checkDue({ ...args, now: T0 + 2 * MIN - 1 }), false);
});

test("R101: the later of last check and last try wins", () => {
  const args = { settings: ON, board, running: false };
  assert.equal(checkDue({ ...args, lastTry: T0 + MIN, now: T0 + 2 * MIN }), false);
  assert.equal(checkDue({ ...args, lastTry: T0 + MIN, now: T0 + 3 * MIN }), true);
});

const c = (step, changed, mentioned = "2026-01-01T00:00:00.000Z") => ({
  step, changed_at: changed, mentioned_at: mentioned, id: `${step}-${changed}-${mentioned}`,
});

test("R102: one free slot gives one pick, the oldest", () => {
  const cards = [
    c("reviewing", "2026-11-01T00:00:00.000Z"),
    c("inbox", "2026-11-03T00:00:00.000Z"),
    c("inbox", "2026-11-02T00:00:00.000Z"),
  ];
  const picks = autoReviewPicks({ settings: ON, cards });
  assert.equal(picks.length, 1);
  assert.equal(picks[0].changed_at, "2026-11-02T00:00:00.000Z");
});

test("R102: ties on changed_at go by mentioned_at", () => {
  const cards = [
    c("inbox", "2026-11-02T00:00:00.000Z", "2026-10-02T00:00:00.000Z"),
    c("inbox", "2026-11-02T00:00:00.000Z", "2026-10-01T00:00:00.000Z"),
  ];
  const picks = autoReviewPicks({ settings: { ...ON, max_reviews: 1 }, cards });
  assert.equal(picks[0].mentioned_at, "2026-10-01T00:00:00.000Z");
});

test("R102: full slots give no picks and asks counts as busy", () => {
  const inbox = c("inbox", "2026-11-02T00:00:00.000Z");
  assert.deepEqual(autoReviewPicks({ settings: ON, cards: [c("cloning", "x"), c("reviewing", "y"), inbox] }), []);
  assert.deepEqual(autoReviewPicks({ settings: ON, cards: [c("asks", "x"), c("asks", "y"), inbox] }), []);
  assert.equal(autoReviewPicks({ settings: ON, cards: [c("asks", "x"), inbox] }).length, 1);
});

test("R103: with all automation off nothing starts", () => {
  const args = { settings: OFF, board: { last_fetch: "", last_check: "" }, lastTry: 0, running: false, now: T0 };
  assert.equal(fetchDue(args), false);
  assert.equal(checkDue(args), false);
  assert.deepEqual(autoReviewPicks({ settings: OFF, cards: [c("inbox", "2026-11-02T00:00:00.000Z")] }), []);
});

test("R104: running agents are polled every 15 s", () => {
  assert.equal(POLL_MS, 15000);
});
