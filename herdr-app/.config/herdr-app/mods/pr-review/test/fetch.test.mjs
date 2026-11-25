import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  FETCH_STOPPED, FETCH_GRACE_MS, FETCH_SPACE, fetchSince, renderFetchBrief, parseFetchResult,
  addMentions, finishFetch, failFetch,
} from "../fetch.js";
import { emptyBoard, cardKey, newCard } from "../board.js";

const NOW = new Date("2026-11-25T10:00:00.000Z");
const ME = "U09ABC123";
const msg = (o = {}) => ({
  ts: "100.1", channel: "#review-pr", user: "U1", user_name: "sam",
  permalink: "https://x.slack.com/archives/C1/p1001",
  text: `<@${ME}> please https://github.com/o/r/pull/5`, ...o,
});
const result = (messages, me = ME) => JSON.stringify({ slack_ok: true, me, messages });
const mentions = (messages, me) => parseFetchResult(result(messages, me)).mentions;

test("R57 and R71 constants", () => {
  assert.equal(FETCH_SPACE, "🔍 review fetch");
  assert.equal(FETCH_STOPPED, "the fetch agent stopped without a result");
  assert.equal(FETCH_GRACE_MS, 30000);
});

test("R58 fetchSince takes the later date", () => {
  const settings = { look_back_days: 7 };
  const back = "2026-11-18T10:00:00.000Z";
  assert.equal(fetchSince(settings, { last_fetch: "" }, NOW), back);
  assert.equal(fetchSince(settings, { last_fetch: "2026-11-01T00:00:00.000Z" }, NOW), back);
  assert.equal(fetchSince(settings, { last_fetch: "2026-11-24T00:00:00.000Z" }, NOW), "2026-11-24T00:00:00.000Z");
});

test("R58 brief has channels, date and top-level", () => {
  const tpl = readFileSync(new URL("../fetch-brief.md", import.meta.url), "utf8");
  const out = renderFetchBrief(tpl, { channels: ["#a", "#b"] }, "2026-11-18T10:00:00.000Z");
  assert.ok(out.includes("#a, #b"));
  assert.ok(out.includes("2026-11-18T10:00:00.000Z"));
  assert.ok(out.includes("top-level"));
  assert.ok(!out.includes("{{"));
  assert.ok(!/mandor/.test(out));
});

test("R60 filters", () => {
  assert.equal(mentions([msg({ text: "hi https://github.com/o/r/pull/5" })]).length, 0);
  assert.equal(mentions([msg({ text: `<@${ME}|me> https://github.com/o/r/pull/5` })]).length, 1);
  assert.equal(mentions([msg()], "bad").length, 0);
  assert.equal(mentions([msg({ permalink: "https://example.com/p" })]).length, 0);
  assert.equal(mentions([msg({ text: `<@${ME}> no link` })]).length, 0);
});

test("R61 two links give two mentions", () => {
  const text = `<@${ME}> https://github.com/o/r/pull/5 https://github.com/o/r/pull/6 https://github.com/o/r/pull/5`;
  const m = mentions([msg({ text })]);
  assert.deepEqual(m.map((x) => x.pr.number).sort(), [5, 6]);
  assert.deepEqual(m[0], {
    pr: { owner: "o", repo: "r", number: 5 }, thread_url: "https://x.slack.com/archives/C1/p1001",
    mention_text: text, mentioned_at: "100.1", channel: "#review-pr", author: "sam",
  });
});

test("R62 newer message wins", () => {
  const m = mentions([msg({ ts: "200.5", permalink: "https://x.slack.com/new" }), msg({ ts: "90.1" })]);
  assert.equal(m.length, 1);
  assert.equal(m[0].thread_url, "https://x.slack.com/new");
});

test("R63 text cut to 200", () => {
  const m = mentions([msg({ text: `<@${ME}> https://github.com/o/r/pull/5 ${"a".repeat(300)}` })]);
  assert.equal(m[0].mention_text.length, 200);
});

test("R68 slack failure and failFetch", () => {
  assert.deepEqual(parseFetchResult(JSON.stringify({ slack_ok: false, error: "down" })), { ok: false, error: "down" });
  assert.deepEqual(parseFetchResult(JSON.stringify({ slack_ok: false })), { ok: false, error: "slack failed" });
  assert.deepEqual(parseFetchResult("{bad"), { ok: false, error: "bad fetch result" });
  const b = failFetch({ ...emptyBoard(), last_fetch: "L", fetch_workspace: "w", fetch_started: "s" });
  assert.equal(b.last_fetch, "L");
  assert.equal(b.fetch_workspace, "");
  assert.equal(b.fetch_started, "");
});

test("R69 finishFetch", () => {
  const b = finishFetch({ ...emptyBoard(), fetch_workspace: "w", fetch_started: "s" }, NOW);
  assert.equal(b.last_fetch, NOW.toISOString());
  assert.equal(b.fetch_workspace, "");
  assert.equal(b.fetch_started, "");
});

const mention = (n, at = "100.1", url = "u") => ({
  pr: { owner: "o", repo: "r", number: n }, thread_url: url, mention_text: "m", mentioned_at: at, channel: "#c", author: "sam",
});

test("R64 R65 R67 add by PR state", () => {
  const lookup = new Map([
    ["o/r#1", { state: "OPEN", reviewed: false, title: "t1", author: "a" }],
    ["o/r#2", { state: "OPEN", reviewed: true, title: "t2", author: "a" }],
    ["o/r#3", { state: "MERGED", reviewed: false, title: "t3", author: "a" }],
  ]);
  const { board, added } = addMentions(emptyBoard(), [mention(1), mention(2), mention(3), mention(4)], lookup, NOW);
  assert.equal(added, 2);
  assert.deepEqual(board.cards.map((c) => [cardKey(c.pr), c.step]), [["o/r#1", "inbox"], ["o/r#2", "waiting"]]);
});

test("R66 existing card keeps step, newer mention sets thread_url", () => {
  const card = { ...newCard({ pr: mention(1).pr, title: "t", author: "a", thread_url: "old", channel: "#c", mention_text: "m", mentioned_at: "100.1", step: "review" }, NOW) };
  const base = { ...emptyBoard(), cards: [card] };
  const lookup = new Map([["o/r#1", { state: "OPEN", reviewed: false }]]);
  const newer = addMentions(base, [mention(1, "200.1", "new")], lookup, NOW);
  assert.equal(newer.added, 0);
  assert.equal(newer.board.cards[0].thread_url, "new");
  assert.equal(newer.board.cards[0].step, "review");
  const older = addMentions(base, [mention(1, "50.1", "older")], lookup, NOW);
  assert.equal(older.board.cards[0].thread_url, "old");
});

test("law one-card-per-pr", () => {
  const card = newCard({ pr: mention(1).pr, title: "t", author: "a", thread_url: "old", channel: "#c", mention_text: "m", mentioned_at: "100.1", step: "inbox" }, NOW);
  const lookup = new Map([["o/r#1", { state: "OPEN", reviewed: false }]]);
  const { board, added } = addMentions({ ...emptyBoard(), cards: [card] }, [mention(1, "200.1"), mention(1, "300.1")], lookup, NOW);
  assert.equal(board.cards.length, 1);
  assert.equal(added, 0);
  const fresh = addMentions(emptyBoard(), [mention(1), mention(1, "300.1")], lookup, NOW);
  assert.equal(fresh.board.cards.length, 1);
  assert.equal(fresh.added, 1);
});
