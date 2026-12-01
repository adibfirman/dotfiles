import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  anyNews, needsYou, quietGroup, pickGroup, columnOf, groupOf, sidebarMode,
  boxClick, boxes, headerText, railCount, sidebarView, groupCards, cardLabel,
} from "../groups.js";

const table = (name) =>
  JSON.parse(readFileSync(new URL(`./tables/${name}.json`, import.meta.url), "utf8"));

const STEP = {
  Inbox: "inbox", Cloning: "cloning", Reviewing: "reviewing",
  Asks: "asks", Waiting: "waiting", Failed: "failed",
};
const GROUP = {
  GNeedsYou: "Needs you", GInbox: "Inbox", GReviewing: "Reviewing", GWaiting: "Waiting",
};
const MODE = { ModeRail: "rail", ModeFolded: "folded", ModeOpen: "open" };
const ACT = { OpenBoard: "open-board" };

const mk = (step, commits = 0, comments = 0, dismissed = false) => ({
  pr: { repo: "acme/api", number: 7, title: "Secret title" },
  step: STEP[step],
  seen: true,
  new_commits: commits,
  new_comments: comments,
  dismissed,
  changed_at: "2026-01-01T00:00:00Z",
});

const card = (step, extra = {}) => ({ ...mk(step), ...extra });

test("any_news table", () => {
  for (const { in: [commits, comments, dismissed], out } of table("any_news").rows) {
    assert.equal(anyNews({ new_commits: commits, new_comments: comments, dismissed }), out);
  }
});

test("needs_you table", () => {
  for (const { in: [step, commits, comments, dismissed], out } of table("needs_you").rows) {
    assert.equal(needsYou(mk(step, commits, comments, dismissed)), out);
  }
});

test("quiet_group table", () => {
  for (const { in: [step], out } of table("quiet_group").rows) {
    assert.equal(quietGroup(STEP[step]), GROUP[out]);
  }
});

test("pick_group table", () => {
  for (const { in: [ny, step], out } of table("pick_group").rows) {
    assert.equal(pickGroup(ny, STEP[step]), GROUP[out]);
  }
});

test("column_of table", () => {
  for (const { in: [step, commits, comments, dismissed], out } of table("column_of").rows) {
    assert.equal(columnOf(mk(step, commits, comments, dismissed)), GROUP[out]);
  }
});

test("sidebar_mode table", () => {
  for (const { in: [narrow, pref], out } of table("sidebar_mode").rows) {
    assert.equal(sidebarMode(narrow, pref), MODE[out]);
  }
});

test("click_box table", () => {
  for (const { in: [g], out } of table("click_box").rows) {
    assert.equal(boxClick(GROUP[g]), ACT[out]);
  }
});

test("card_group: groupOf equals columnOf for one card per step", () => {
  for (const step of Object.keys(STEP)) {
    const c = mk(step);
    assert.equal(groupOf(c), columnOf(c));
  }
});

const list = [
  mk("Asks"), mk("Failed"), mk("Inbox"), mk("Reviewing"), mk("Cloning"),
  mk("Waiting"), mk("Waiting", 1),
];

test("count: cards of one group equal the box count", () => {
  for (const b of boxes(list)) {
    assert.equal(list.filter((c) => columnOf(c) === b.name).length, b.count);
  }
  assert.equal(boxes(list).find((b) => b.name === "Needs you").count, 3);
});

test("total: header counts all four groups, including Waiting", () => {
  assert.equal(headerText(list.length), `Reviews ${list.length}`);
  const sum = groupCards(list).reduce((n, g) => n + g.cards.length, 0);
  assert.equal(sum, list.length);
  assert.ok(groupCards(list).some((g) => g.name === "Waiting" && g.cards.length === 1));
});

test("rail_count: counts Needs you cards", () => {
  assert.equal(railCount(list), 3);
  assert.equal(railCount([]), 0);
});

test("boxes: three names in order; 0 cards gives count 0", () => {
  assert.deepEqual(boxes(list).map((b) => b.name), ["Needs you", "Inbox", "Reviewing"]);
  const empty = boxes([]);
  assert.deepEqual(empty.map((b) => b.name), ["Needs you", "Inbox", "Reviewing"]);
  assert.ok(empty.every((b) => b.count === 0));
});

test("sidebar: rail, folded, open shapes", () => {
  const rail = sidebarView(list, true, false);
  assert.deepEqual(rail, { mode: "rail", text: "3" });
  const folded = sidebarView(list, false, true);
  assert.ok(folded.header);
  assert.equal(folded.boxes, undefined);
  const open = sidebarView(list, false, false);
  assert.ok(open.header);
  assert.equal(open.boxes.length, 3);
  for (const v of [rail, folded, open]) {
    const text = JSON.stringify(v);
    assert.ok(!text.includes(cardLabel(list[0])));
    assert.ok(!text.includes("Secret title"));
  }
});
