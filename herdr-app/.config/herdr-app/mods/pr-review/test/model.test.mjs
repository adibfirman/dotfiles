import test from "node:test";
import assert from "node:assert/strict";
import {
  STEPS,
  parsePrUrl,
  needsYou,
  cardColumn,
  afterSeen,
  unseenNews,
  parseReviewResult,
  parseFetchResult,
  mergeSourceItems,
  applyRemoteStatus,
  diffRows,
  migrateMandorBoard,
  recoverInterruptedCards,
  cancelReviewCard,
  applyReviewStarted,
  applyPolledCard,
  pickAutoReviewCards,
  slugOf,
} from "../model.js";

test("parsePrUrl parses canonical GitHub PR URLs and rejects invalid ones", () => {
  const pr = parsePrUrl("https://github.com/acme/api/pull/42/files?w=1");
  assert.deepEqual(pr, {
    host: "github",
    owner: "acme",
    repo: "api",
    repoFull: "acme/api",
    number: 42,
    id: "github:acme/api#42",
    url: "https://github.com/acme/api/pull/42",
  });
  assert.equal(parsePrUrl("https://github.com/acme/api/issues/42"), null);
  assert.equal(parsePrUrl("not-a-url"), null);
});

test("afterSeen handles normal commits, force-push, and newer comments", () => {
  const news = [
    { commit: true, sha: "aaa1111", at: "2026-01-01T10:00:00Z", text: "c1" },
    { commit: true, sha: "bbb2222", at: "2026-01-01T12:00:00Z", text: "c2" },
    { commit: false, author: "bob", at: "2026-01-01T11:00:00Z", text: "old comment" },
    { commit: false, author: "bob", at: "2026-01-01T13:00:00Z", text: "new comment" },
  ];
  const normal = afterSeen(news, "0000000", "aaa1111", "2026-01-01T11:30:00Z");
  assert.deepEqual(normal.map((x) => x.text), ["c2", "new comment"]);

  const forcePushed = afterSeen(news, "0000000", "gone999", "2026-01-01T11:30:00Z");
  assert.deepEqual(forcePushed.map((x) => x.text), ["c2", "new comment"]);
});

test("parseReviewResult validates verdict, sha, question, and error contracts", () => {
  const ok = parseReviewResult(JSON.stringify({
    verdict: "approve",
    sha: "abc1234",
    review_url: "https://github.com/a/b/pull/1#r1",
    slack_url: "https://t.slack.com/archives/C1/p1?a=1&amp;b=2",
  }));
  assert.equal(ok.ok, true);
  assert.equal(ok.replyUrl, "https://t.slack.com/archives/C1/p1?a=1&b=2");

  const ask = parseReviewResult(JSON.stringify({ question: "Approve despite skipped test?" }));
  assert.equal(ask.ok, true);
  assert.equal(ask.question, "Approve despite skipped test?");

  const badVerdict = parseReviewResult(JSON.stringify({ verdict: "lgtm", sha: "abc1234" }));
  assert.equal(badVerdict.ok, false);
});

test("parseFetchResult supports agnostic items and legacy Slack mention checks", () => {
  const agnostic = parseFetchResult(JSON.stringify({
    ok: true,
    items: [
      { prUrl: "https://github.com/acme/web/pull/7", threadUrl: "https://discord.com/channels/1/2/3", author: "ana", text: "pls review", at: "2026-01-02T00:00:00Z" },
      { prUrl: "https://invalid.example/foo" },
    ],
  }), { id: "discord", label: "Discord" });
  assert.equal(agnostic.ok, true);
  assert.equal(agnostic.items.length, 1);
  assert.equal(agnostic.skipped, 1);
  assert.equal(agnostic.items[0].threadUrl, "https://discord.com/channels/1/2/3");

  const slack = parseFetchResult(JSON.stringify({
    slack_ok: true,
    me: "U123ABC",
    messages: [
      { ts: "1767225600.000000", channel: "#review-pr", user_name: "bob", permalink: "https://x.slack.com/archives/C1/p1", text: "<@U123ABC|me> check <https://github.com/acme/web/pull/8|PR 8>" },
      { ts: "1767225600.000000", channel: "#review-pr", user_name: "bob", permalink: "https://x.slack.com/archives/C1/p2", text: "<@U999OTH> check https://github.com/acme/web/pull/9" },
    ],
  }), { id: "slack", label: "Slack" });
  assert.equal(slack.ok, true);
  assert.equal(slack.items.length, 1);
  assert.equal(slack.items[0].pr.number, 8);
  assert.equal(slack.skipped, 1);
});

test("mergeSourceItems and applyRemoteStatus enforce board transitions and drop closed PRs", () => {
  const { cards } = mergeSourceItems([], [
    { pr: parsePrUrl("https://github.com/acme/api/pull/1"), sourceId: "gh", sourceLabel: "GitHub", at: "2026-01-01T00:00:00Z" },
    { pr: parsePrUrl("https://github.com/acme/api/pull/2"), sourceId: "gh", sourceLabel: "GitHub", at: "2026-01-01T00:00:00Z" },
  ], "2026-01-01T00:00:00Z");

  const remotes = new Map([
    ["github:acme/api#1", {
      state: "OPEN", title: "Fix auth", author: "alice", headSha: "bbbb222",
      myVerdict: "comment", mySha: "aaaa111", myAt: "2026-01-01T01:00:00Z", myUrl: "https://github.com/acme/api/pull/1#r1",
      dismissed: false,
      news: [{ commit: true, sha: "bbbb222", at: "2026-01-01T02:00:00Z", text: "address feedback" }],
    }],
    ["github:acme/api#2", { state: "MERGED", title: "Done" }],
  ]);

  const res = applyRemoteStatus(cards, remotes, "2026-01-01T03:00:00Z");
  assert.equal(res.cards.length, 1);
  assert.equal(res.removed.length, 1);
  assert.equal(res.cards[0].step, STEPS.WAITING);
  assert.equal(needsYou(res.cards[0]), true);
  assert.equal(cardColumn(res.cards[0]), "needsYou");
  assert.equal(res.newlyNeedsYou.length, 1);

  const seenCard = { ...res.cards[0], newsSeenAt: "2026-01-01T04:00:00Z", newsSeenSha: "bbbb222" };
  assert.equal(unseenNews(seenCard, remotes.get("github:acme/api#1").news).length, 0);

  const commentOnly = { ...res.cards[0], newCommits: 0, newComments: 4, dismissed: false };
  assert.equal(needsYou(commentOnly), false);
  assert.equal(cardColumn(commentOnly), "waiting");
});

test("diffRows tracks line numbers across hunks", () => {
  const rows = diffRows("@@ -10,2 +20,3 @@\n ctx\n-old\n+new1\n+new2");
  assert.deepEqual(rows.map((r) => [r.kind, r.number]), [
    ["@", null],
    ["", 20],
    ["-", null],
    ["+", 21],
    ["+", 22],
  ]);
});

test("migrateMandorBoard converts mandor reviews.json preserving needsYou and waiting states", () => {
  const migrated = migrateMandorBoard(JSON.stringify({
    last_fetch: "2026-12-22T21:01:58Z",
    last_check: "2026-12-23T07:56:04Z",
    cards: [
      {
        pr: { owner: "sambatechno", repo: "samba-mobileapp", number: 1573 },
        title: "feat(GS-133): voucher",
        author: "dchrissandy",
        thread_url: "https://sambatechno.slack.com/archives/C1/p1",
        channel: "#review-pr",
        step: "waiting",
        verdict: "approve",
        dismissed: true,
        new_commits: 3,
        reviewed_sha: "aaa1111",
        reviewed_at: "2026-12-07T11:10:25Z",
      },
      {
        pr: { owner: "sambatechno", repo: "dashboard-app", number: 1248 },
        title: "feat(INT-544): mappings",
        step: "waiting",
        verdict: "comment",
      },
    ],
  }));
  assert.equal(migrated.cards.length, 2);
  assert.equal(migrated.lastFetchAt, "2026-12-22T21:01:58Z");
  assert.equal(migrated.cards[0].id, "github:sambatechno/samba-mobileapp#1573");
  assert.equal(migrated.cards[0].sourceLabel, "Slack #review-pr");
  assert.equal(needsYou(migrated.cards[0]), true);
  assert.equal(cardColumn(migrated.cards[0]), "needsYou");
  assert.equal(cardColumn(migrated.cards[1]), "waiting");
});

test("recoverInterruptedCards marks cloning cards failed and leaves active reviews intact", () => {
  const cards = [
    { id: "a", step: STEPS.CLONING, terminal: "", runDir: "" },
    { id: "b", step: STEPS.REVIEWING, terminal: "t1", runDir: "/tmp/b" },
  ];
  const res = recoverInterruptedCards(cards, "2026-12-23T04:00:00Z");
  assert.equal(res.changed, true);
  assert.equal(res.cards[0].step, STEPS.FAILED);
  assert.match(res.cards[0].error, /interrupted/i);
  assert.equal(res.cards[1].step, STEPS.REVIEWING);
  assert.equal(res.cards[1].terminal, "t1");
});

test("cancelReviewCard restores waiting for reviewed cards and inbox for new cards", () => {
  const reviewed = cancelReviewCard({
    id: "a", step: STEPS.REVIEWING, verdict: "approve", dismissed: true, terminal: "t1", runDir: "/tmp/a", promptPending: true,
  }, "2026-12-23T04:00:00Z");
  assert.equal(reviewed.step, STEPS.WAITING);
  assert.equal(reviewed.terminal, "");
  assert.equal(reviewed.runDir, "");
  assert.equal(reviewed.dismissed, true);

  const fresh = cancelReviewCard({
    id: "b", step: STEPS.CLONING, verdict: "", dismissed: false, terminal: "", runDir: "",
  }, "2026-12-23T04:00:00Z");
  assert.equal(fresh.step, STEPS.INBOX);
});

test("applyReviewStarted merges onto cloning card preserving edits and rejects canceled cards", () => {
  const live = [
    { id: "a", step: STEPS.CLONING, title: "Updated title", threadUrl: "https://slack/new", headSha: "" },
  ];
  const started = {
    id: "a", step: STEPS.REVIEWING, title: "Old title", threadUrl: "", headSha: "abc1234",
    terminal: "t9", runDir: "/tmp/a", promptPending: true, trustSent: false, changedAt: "2026-12-23T04:00:00Z",
  };
  const ok = applyReviewStarted(live, "a", started);
  assert.equal(ok.applied, true);
  assert.equal(ok.cards[0].step, STEPS.REVIEWING);
  assert.equal(ok.cards[0].terminal, "t9");
  assert.equal(ok.cards[0].title, "Updated title");
  assert.equal(ok.cards[0].threadUrl, "https://slack/new");

  const canceled = [{ id: "a", step: STEPS.WAITING, terminal: "" }];
  const rejected = applyReviewStarted(canceled, "a", started);
  assert.equal(rejected.applied, false);
  assert.equal(rejected.cards[0].step, STEPS.WAITING);
});

test("applyPolledCard updates only the matching terminal and never clobbers sibling cards", () => {
  const live = [
    { id: "a", step: STEPS.REVIEWING, terminal: "t1", verdict: "" },
    { id: "b", step: STEPS.REVIEWING, terminal: "t2", promptPending: true },
  ];
  const polledA = { id: "a", step: STEPS.WAITING, terminal: "", verdict: "approve" };
  const res = applyPolledCard(live, polledA, "t1");
  assert.equal(res.applied, true);
  assert.equal(res.cards[0].step, STEPS.WAITING);
  assert.equal(res.cards[1].step, STEPS.REVIEWING);
  assert.equal(res.cards[1].terminal, "t2");

  const stale = applyPolledCard(live, polledA, "t-old");
  assert.equal(stale.applied, false);
  assert.equal(stale.cards[0].terminal, "t1");
});

test("parseReviewResult parses draft payloads and places DRAFT cards in needsYou", () => {
  const parsed = parseReviewResult(JSON.stringify({
    draft: true,
    stage: "submit",
    verdict: "approve",
    sha: "abc1234",
    summary: "Looks good",
    comments_count: 2,
    reply_preview: "LGTM",
  }));
  assert.equal(parsed.ok, true);
  assert.equal(parsed.draft.stage, "submit");
  assert.equal(parsed.draft.verdict, "approve");
  assert.equal(parsed.draft.commentsCount, 2);
  assert.equal(parsed.draft.replyPreview, "LGTM");
  assert.equal(needsYou({ step: STEPS.DRAFT }), true);
  assert.equal(cardColumn({ step: STEPS.DRAFT }), "needsYou");
});

test("pickAutoReviewCards respects maxParallel and skips failed, asks, and draft cards", () => {
  const cards = [
    { id: "running", step: STEPS.REVIEWING, mentionedAt: "2026-12-23T05:00:00Z" },
    { id: "failed", step: STEPS.FAILED, mentionedAt: "2026-12-23T04:50:00Z" },
    { id: "draft", step: STEPS.DRAFT, mentionedAt: "2026-12-23T04:40:00Z" },
    { id: "asks", step: STEPS.ASKS, mentionedAt: "2026-12-23T04:30:00Z" },
    { id: "clean-wait", step: STEPS.WAITING, newCommits: 0, dismissed: false, mentionedAt: "2026-12-23T04:20:00Z" },
    { id: "rereview", step: STEPS.WAITING, newCommits: 1, dismissed: false, mentionedAt: "2026-12-23T04:10:00Z" },
    { id: "inbox-new", step: STEPS.INBOX, mentionedAt: "2026-12-23T04:15:00Z" },
  ];
  assert.deepEqual(pickAutoReviewCards(cards, 2).map((c) => c.id), ["inbox-new"]);
  assert.deepEqual(pickAutoReviewCards(cards, 3).map((c) => c.id), ["inbox-new", "rereview"]);
  assert.deepEqual(pickAutoReviewCards(cards, 1).map((c) => c.id), []);
});

test("slugOf preserves PR number even for long repository names", () => {
  const s1 = slugOf({ owner: "sambatechno", repo: "kds-management-service", number: 765 });
  const s2 = slugOf({ owner: "sambatechno", repo: "kds-management-service", number: 772 });
  assert.notEqual(s1, s2);
  assert.equal(s1.endsWith("-765"), true);
  assert.equal(s2.endsWith("-772"), true);
  assert.ok(s1.length <= 24);
});
