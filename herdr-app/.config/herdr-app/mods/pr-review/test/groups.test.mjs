import { test } from "node:test";
import assert from "node:assert/strict";
import {
  GROUPS, EMPTY_TEXT, columnOf, sortCards, groupCards, visibleGroups,
  headerText, groupTitle, cardLabel, railCount,
} from "../groups.js";

const card = (step, extra = {}) => ({
  pr: { repo: "acme/api", number: 1, title: "t" },
  step,
  seen: true,
  new_commits: 0,
  new_comments: 0,
  dismissed: false,
  changed_at: "2026-01-01T00:00:00Z",
  ...extra,
});

test("R14: step asks is in Needs you", () => {
  assert.equal(columnOf(card("asks")), "Needs you");
});

test("R14: step failed is in Needs you", () => {
  assert.equal(columnOf(card("failed")), "Needs you");
});

test("R15: waiting with new commits is in Needs you", () => {
  assert.equal(columnOf(card("waiting", { new_commits: 2 })), "Needs you");
});

test("R16: waiting with new comments is in Needs you", () => {
  assert.equal(columnOf(card("waiting", { new_comments: 1 })), "Needs you");
});

test("R17: waiting with a dismissed review is in Needs you", () => {
  assert.equal(columnOf(card("waiting", { dismissed: true })), "Needs you");
});

test("R18: step inbox is in Inbox", () => {
  assert.equal(columnOf(card("inbox")), "Inbox");
});

test("R19: waiting with no news is in Waiting", () => {
  assert.equal(columnOf(card("waiting")), "Waiting");
});

test("R20: cloning and reviewing are in Reviewing", () => {
  assert.equal(columnOf(card("cloning")), "Reviewing");
  assert.equal(columnOf(card("reviewing")), "Reviewing");
});

test("R21: unseen cards come first, then newest changed_at", () => {
  const a = card("inbox", { pr: { repo: "r", number: 1 }, seen: true, changed_at: "2026-03-01T00:00:00Z" });
  const b = card("inbox", { pr: { repo: "r", number: 2 }, seen: false, changed_at: "2026-01-01T00:00:00Z" });
  const c = card("inbox", { pr: { repo: "r", number: 3 }, seen: true, changed_at: "2026-02-01T00:00:00Z" });
  const d = card("inbox", { pr: { repo: "r", number: 4 }, seen: false, changed_at: "2026-02-01T00:00:00Z" });
  const input = [a, b, c, d];
  const out = sortCards(input);
  assert.deepEqual(out.map((x) => x.pr.number), [4, 2, 1, 3]);
  assert.notEqual(out, input);
  assert.deepEqual(input.map((x) => x.pr.number), [1, 2, 3, 4]);
});

test("R21: a missing changed_at is the oldest", () => {
  const a = card("inbox", { pr: { repo: "r", number: 1 }, changed_at: undefined });
  const b = card("inbox", { pr: { repo: "r", number: 2 }, changed_at: "2020-01-01T00:00:00Z" });
  assert.deepEqual(sortCards([a, b]).map((x) => x.pr.number), [2, 1]);
});

test("R8: groupCards returns the four groups in order, empty ones too", () => {
  const groups = groupCards([card("inbox")]);
  assert.deepEqual(groups.map((g) => g.name), ["Needs you", "Inbox", "Reviewing", "Waiting"]);
  assert.deepEqual(GROUPS, ["Needs you", "Inbox", "Reviewing", "Waiting"]);
  assert.deepEqual(groups.map((g) => g.cards.length), [0, 1, 0, 0]);
});

test("R9: visibleGroups drops groups with no cards", () => {
  const groups = groupCards([card("inbox"), card("asks")]);
  assert.deepEqual(visibleGroups(groups).map((g) => g.name), ["Needs you", "Inbox"]);
});

test("R10: groupTitle shows the name and the card count", () => {
  assert.equal(groupTitle({ name: "Inbox", cards: [card("inbox"), card("inbox")] }), "Inbox 2");
});

test("R11: cardLabel shows repo and number", () => {
  assert.equal(cardLabel(card("inbox", { pr: { repo: "acme/web", number: 42 } })), "acme/web #42");
});

test("R12: the empty text is `no PRs to review`", () => {
  assert.equal(EMPTY_TEXT, "no PRs to review");
});

test("R13: railCount counts only Needs you cards", () => {
  const cards = [card("asks"), card("failed"), card("inbox"), card("waiting", { new_commits: 1 }), card("waiting")];
  assert.equal(railCount(cards), 3);
  assert.equal(railCount([]), 0);
});

test("R4 R82 R85: headerText shows \`Reviews N\`", () => {
  assert.equal(headerText(5), "Reviews 5");
  assert.equal(headerText(0), "Reviews 0");
});
