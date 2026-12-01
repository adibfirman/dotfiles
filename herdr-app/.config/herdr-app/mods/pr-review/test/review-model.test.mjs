import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  reviewStep, isFinished, isPolled, closeConfirmed, dialogShown, closeDialog,
} from "../review.js";
import { newCard, emptyBoard, addCard, cardKey } from "../board.js";

const table = (name) =>
  JSON.parse(readFileSync(new URL(`./tables/${name}.json`, import.meta.url), "utf8"));

const STEP = {
  Inbox: "inbox", Cloning: "cloning", Reviewing: "reviewing",
  Asks: "asks", Waiting: "waiting", Failed: "failed",
};
const RESULT = {
  ResNone: { kind: "none" },
  ResInvalid: { kind: "invalid" },
  ResAsks: { kind: "asks", question: "q" },
  ResFailed: { kind: "failed", error: "e" },
  ResWaiting: { kind: "waiting", verdict: "approve", sha: "abc1234", review_url: "" },
};
const AGENT = {
  AgGone: [undefined, false],
  AgWorking: ["working", true],
  AgBlocked: ["blocked", true],
  AgIdle: ["idle", true],
  AgDone: ["done", true],
  AgOther: ["unknown", true],
};
const OWNER = { OwnFetch: "fetch", OwnReview: "review", OwnOther: "other" };

const stepAfter = (cur, result, agent) => {
  const [status, exists] = AGENT[agent];
  const patch = reviewStep(result, status, exists);
  return patch ? patch.step : cur;
};

test("review_step table", () => {
  const { rows } = table("review_step");
  assert.ok(rows.length > 0);
  for (const { in: [cur, res, ag], out } of rows) {
    assert.equal(stepAfter(STEP[cur], RESULT[res], ag), STEP[out], JSON.stringify([cur, res, ag]));
  }
});

test("invalid_step table", () => {
  const { rows } = table("invalid_step");
  assert.ok(rows.length > 0);
  for (const { in: [cur, ag], out } of rows) {
    assert.equal(stepAfter(STEP[cur], { kind: "invalid" }, ag), STEP[out], JSON.stringify([cur, ag]));
  }
});

test("none_step table", () => {
  const { rows } = table("none_step");
  assert.ok(rows.length > 0);
  for (const { in: [cur, ag], out } of rows) {
    assert.equal(stepAfter(STEP[cur], { kind: "none" }, ag), STEP[out], JSON.stringify([cur, ag]));
  }
});

test("is_finished table", () => {
  const { rows } = table("is_finished");
  assert.ok(rows.length > 0);
  for (const { in: [step], out } of rows) {
    assert.equal(isFinished({ step: STEP[step] }), out, step);
  }
});

test("polled table", () => {
  const { rows } = table("polled");
  assert.ok(rows.length > 0);
  for (const { in: [step, space], out } of rows) {
    assert.equal(isPolled(STEP[step], space), out, JSON.stringify([step, space]));
  }
});

test("close_confirmed table", () => {
  const { rows } = table("close_confirmed");
  assert.ok(rows.length > 0);
  for (const { in: [owner], out } of rows) assert.equal(closeConfirmed(OWNER[owner]), out, owner);
});

test("dialog_shown table", () => {
  const { rows } = table("dialog_shown");
  assert.ok(rows.length > 0);
  for (const { in: [confirmed], out } of rows) assert.equal(dialogShown(confirmed), out);
});

test("close_dialog table", () => {
  const { rows } = table("close_dialog");
  assert.ok(rows.length > 0);
  for (const { in: [owner], out } of rows) assert.equal(closeDialog(OWNER[owner]), out, owner);
});

test("init table: a new card is in the inbox with no workspace and is on the board", () => {
  const { rows } = table("init");
  assert.ok(rows.length > 0);
  const pr = { owner: "acme", repo: "api", number: 7 };
  for (const { out } of rows) {
    const card = newCard({ pr, step: "inbox" }, 0);
    assert.equal(card.step, STEP[out.step]);
    assert.equal(card.workspace, "");
    const board = addCard(emptyBoard(), card);
    assert.equal(board.cards.some((c) => cardKey(c.pr) === cardKey(pr)), out.onboard);
  }
});

test("every space.close call passes closeArgs(", () => {
  let total = 0;
  for (const file of ["review-run.js", "fetch-run.js", "review-clean.js"]) {
    const text = readFileSync(new URL(`../${file}`, import.meta.url), "utf8");
    const calls = text.split("\n").filter((l) => l.includes("space.close"));
    total += calls.length;
    for (const line of calls) assert.match(line, /closeArgs\(/, `${file}: ${line.trim()}`);
  }
  assert.ok(total > 0, "some file closes a space");
});
