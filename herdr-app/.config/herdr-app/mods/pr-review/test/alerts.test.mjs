import { test } from "node:test";
import assert from "node:assert/strict";
import { movedIntoNeedsYou, alertsFor } from "../alerts.js";

const card = (step, number = 1, extra = {}) => ({
  pr: { repo: "acme/api", number, title: "t" },
  step,
  ...extra,
});

const on = { toasts: true, sound: true };

test("R106: new cards give one toast with the count", () => {
  const r = alertsFor({ prevCards: [], nextCards: [card("inbox")], settings: on, newCount: 3 });
  assert.deepEqual(r.toasts.map((t) => t.body), ["3 new PRs to review"]);
  assert.deepEqual(r.sounds, []);
});

test("R107: a moved card gives a toast with its label", () => {
  const r = alertsFor({
    prevCards: [card("review")], nextCards: [card("asks")], settings: on, newCount: 0,
  });
  assert.deepEqual(r.toasts.map((t) => t.body), ["acme/api #1"]);
});

test("R108: a moved card plays blocked", () => {
  const r = alertsFor({
    prevCards: [card("review")], nextCards: [card("failed")], settings: on, newCount: 0,
  });
  assert.deepEqual(r.sounds, ["blocked"]);
});

test("R109: toasts off gives no toast", () => {
  const r = alertsFor({
    prevCards: [card("review")], nextCards: [card("asks")],
    settings: { toasts: false, sound: true }, newCount: 2,
  });
  assert.deepEqual(r.toasts, []);
  assert.deepEqual(r.sounds, ["blocked"]);
});

test("R110: sound off gives no sound", () => {
  const r = alertsFor({
    prevCards: [card("review")], nextCards: [card("asks")],
    settings: { toasts: true, sound: false }, newCount: 0,
  });
  assert.deepEqual(r.sounds, []);
  assert.equal(r.toasts.length, 1);
});

test("a card that stays in Needs you gives nothing", () => {
  const r = alertsFor({
    prevCards: [card("asks")], nextCards: [card("asks")], settings: on, newCount: 0,
  });
  assert.deepEqual(r, { toasts: [], sounds: [] });
});

test("a new card in Needs you does not count as moved", () => {
  assert.deepEqual(movedIntoNeedsYou([], [card("asks")]), []);
});
