import { test } from "node:test";
import assert from "node:assert/strict";
import {
  BOARD_FILE, emptyBoard, parseBoard, boardText, cardKey, newCard, addCard, updateCard,
  removeCard, markCardSeen, markNewsSeen, mutateBoard,
} from "../board.js";

const NOW = new Date("2026-11-25T10:00:00.000Z");
const pr = (n) => ({ owner: "o", repo: "r", number: n });
const card = (n) => newCard({
  pr: pr(n), title: `t${n}`, author: "a", thread_url: "u", channel: "c",
  mention_text: "m", mentioned_at: "x", step: "queued",
}, NOW);

// An in-memory file. `write` throws when `expected` is not the stored text.
function memory(initial = null) {
  const file = { text: initial, writes: 0 };
  return {
    file,
    read: async () => file.text,
    write: async (text, expected) => {
      if (expected !== file.text) throw new Error("stale write");
      file.text = text;
      file.writes++;
    },
  };
}

test("BOARD_FILE is reviews.json", () => {
  assert.equal(BOARD_FILE, "reviews.json");
});

test("parseBoard: no file text gives the empty board (R54)", () => {
  assert.deepEqual(parseBoard(null), emptyBoard());
  assert.deepEqual(parseBoard(""), emptyBoard());
  assert.deepEqual(parseBoard("{not json"), emptyBoard());
  assert.deepEqual(parseBoard('{"cards": 3}').cards, []);
});

test("emptyBoard keys are the R53 keys", () => {
  assert.deepEqual(Object.keys(emptyBoard()).sort(),
    ["cards", "fetch_started", "fetch_workspace", "last_check", "last_fetch"]);
});

test("newCard keys are the F23 keys", () => {
  assert.deepEqual(Object.keys(card(1)).sort(), [
    "agent", "author", "changed_at", "channel", "dismissed", "error", "head_sha", "mention_text",
    "mentioned_at", "new_commits", "new_comments", "news_seen_at", "news_seen_sha", "pr",
    "prompt_pending", "question", "review_url", "reviewed_at", "reviewed_sha", "rereview", "seen",
    "step", "thread_url", "title", "verdict", "workspace",
  ].sort());
  assert.equal(card(1).changed_at, NOW.toISOString());
});

test("boardText and parseBoard round trip", () => {
  const board = addCard(emptyBoard(), card(1));
  assert.ok(boardText(board).endsWith("}\n"));
  assert.deepEqual(parseBoard(boardText(board)), board);
});

test("addCard twice with the same key keeps one card (law one-card-per-pr)", () => {
  const once = addCard(emptyBoard(), card(1));
  const twice = addCard(once, card(1));
  assert.equal(twice, once);
  assert.equal(twice.cards.length, 1);
  assert.equal(cardKey(pr(1)), "o/r#1");
});

test("updateCard patches one card and sets changed_at; no card means unchanged", () => {
  const board = addCard(addCard(emptyBoard(), card(1)), card(2));
  const later = new Date("2026-11-25T11:00:00.000Z");
  const next = updateCard(board, "o/r#2", { step: "done" }, later);
  assert.equal(next.cards[1].step, "done");
  assert.equal(next.cards[1].changed_at, later.toISOString());
  assert.equal(next.cards[0], board.cards[0]);
  assert.equal(updateCard(board, "o/r#9", { step: "x" }, later), board);
});

test("removeCard drops the card (R35)", () => {
  const board = addCard(addCard(emptyBoard(), card(1)), card(2));
  assert.deepEqual(removeCard(board, "o/r#1").cards.map((c) => c.pr.number), [2]);
  assert.equal(removeCard(board, "o/r#9"), board);
});

test("markCardSeen sets seen and keeps changed_at", () => {
  const board = addCard(emptyBoard(), card(1));
  const next = markCardSeen(board, "o/r#1");
  assert.equal(next.cards[0].seen, true);
  assert.equal(next.cards[0].changed_at, board.cards[0].changed_at);
});

test("markNewsSeen sets the news keys and zeroes the counts (R32)", () => {
  const board = updateCard(addCard(emptyBoard(), card(1)), "o/r#1",
    { head_sha: "abc", new_commits: 2, new_comments: 3 }, NOW);
  const at = new Date("2026-11-25T12:00:00.000Z");
  const c = markNewsSeen(board, "o/r#1", at).cards[0];
  assert.equal(c.news_seen_at, at.toISOString());
  assert.equal(c.news_seen_sha, "abc");
  assert.equal(c.new_commits, 0);
  assert.equal(c.new_comments, 0);
});

test("mutateBoard writes the edit with the read text as expected", async () => {
  const m = memory(null);
  const r = await mutateBoard({ read: m.read, write: m.write, edit: (b) => addCard(b, card(1)) });
  assert.equal(r.written, true);
  assert.equal(parseBoard(m.file.text).cards.length, 1);
});

test("mutateBoard writes nothing when edit returns the same board", async () => {
  const m = memory(null);
  const r = await mutateBoard({ read: m.read, write: m.write, edit: (b) => b });
  assert.equal(r.written, false);
  assert.equal(m.file.writes, 0);
});

test("mutateBoard keeps a write made by another writer in between (law no-lost-board-write)", async () => {
  const m = memory(boardText(addCard(addCard(emptyBoard(), card(1)), card(2))));
  let failed = false;
  const write = async (text, expected) => {
    if (!failed) {
      failed = true;
      // The second writer removes card 2 after the first read, before the first write.
      m.file.text = boardText(removeCard(parseBoard(m.file.text), "o/r#2"));
    }
    return m.write(text, expected);
  };
  const r = await mutateBoard({ read: m.read, write, edit: (b) => addCard(b, card(3)) });
  assert.equal(r.written, true);
  assert.deepEqual(parseBoard(m.file.text).cards.map((c) => c.pr.number), [1, 3]);
});

test("mutateBoard throws after too many stale writes", async () => {
  const m = memory(null);
  const write = async () => { throw new Error("stale write"); };
  await assert.rejects(
    mutateBoard({ read: m.read, write, edit: (b) => addCard(b, card(1)), tries: 3 }),
    /board changed too often/,
  );
});
