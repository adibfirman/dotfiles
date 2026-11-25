/**
 * Applies the result of a GitHub check to the board of the pr-review section.
 * Pure functions: they take a board and give a new board.
 */

import { newsCounts } from "./github.js";
import { cardKey, updateCard, removeCard } from "./board.js";

const VERDICTS = { approved: "approve", changes_requested: "request_changes" };

const verdictOf = (review) => VERDICTS[String(review?.state ?? "").toLowerCase()] ?? "comment";

/** The patch for one card, or null when the card stays as it is. */
function patchFor(card, info) {
  const patch = {};
  if (info.head_sha) patch.head_sha = info.head_sha;
  if (card.step === "inbox" && info.my_review) {
    patch.step = "waiting";
  } else if (card.step === "waiting") {
    patch.verdict = verdictOf(info.my_review);
    patch.review_url = info.my_review?.url ?? card.review_url;
    patch.dismissed = Boolean(info.dismissed);
    Object.assign(patch, newsCounts(info, { at: card.news_seen_at, sha: card.news_seen_sha }));
  }
  return patch;
}

/** `infos` is the Map from `parseChecks`. Returns the new board and the cards that were removed. */
export function applyChecks(board, infos, now) {
  let next = board;
  const dropped = [];
  for (const card of board.cards) {
    const key = cardKey(card.pr);
    const info = infos.get(key);
    if (!info) continue;
    if (info.state !== "OPEN") {
      next = removeCard(next, key);
      dropped.push(card);
      continue;
    }
    next = updateCard(next, key, patchFor(card, info), now);
  }
  return { board: next, dropped };
}

export function finishCheck(board, now) {
  return { ...board, last_check: new Date(now).toISOString() };
}
