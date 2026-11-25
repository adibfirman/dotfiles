/**
 * Board file logic for the pr-review section.
 *
 * The board is one JSON file, `reviews.json`. Every function here is pure except `mutateBoard`,
 * which reads and writes through the `read` and `write` functions it gets.
 */

export const BOARD_FILE = "reviews.json";

export function emptyBoard() {
  return { last_fetch: "", last_check: "", fetch_workspace: "", fetch_started: "", cards: [] };
}

/** The board of a file text. No text, or bad JSON, gives an empty board. */
export function parseBoard(text) {
  if (text === null || text === undefined || text === "") return emptyBoard();
  let data;
  try {
    data = JSON.parse(text);
  } catch {
    return emptyBoard();
  }
  if (!data || typeof data !== "object" || Array.isArray(data)) return emptyBoard();
  const board = { ...emptyBoard(), ...data };
  if (!Array.isArray(board.cards)) board.cards = [];
  return board;
}

export function boardText(board) {
  return JSON.stringify(board, null, 2) + "\n";
}

export function cardKey(pr) {
  return `${pr.owner}/${pr.repo}#${pr.number}`;
}

/** A card with every key set. */
export function newCard({ pr, title, author, thread_url, channel, mention_text, mentioned_at, step }, now) {
  return {
    pr,
    title,
    author,
    thread_url,
    channel,
    mention_text,
    mentioned_at,
    step,
    rereview: false,
    verdict: "",
    dismissed: false,
    reviewed_sha: "",
    reviewed_at: "",
    review_url: "",
    head_sha: "",
    new_commits: 0,
    new_comments: 0,
    workspace: "",
    agent: "",
    question: "",
    prompt_pending: false,
    error: "",
    seen: false,
    news_seen_at: "",
    news_seen_sha: "",
    changed_at: iso(now),
  };
}

/** `now` may be a Date, a number, or an ISO string. */
const iso = (now) => new Date(now).toISOString();

const hasCard = (board, key) => board.cards.some((c) => cardKey(c.pr) === key);

const mapCard = (board, key, fn) => ({
  ...board,
  cards: board.cards.map((c) => (cardKey(c.pr) === key ? fn(c) : c)),
});

/** Appends the card. A card with the same key keeps the board as it is. */
export function addCard(board, card) {
  if (hasCard(board, cardKey(card.pr))) return board;
  return { ...board, cards: [...board.cards, card] };
}

export function updateCard(board, key, patch, now) {
  if (!hasCard(board, key)) return board;
  return mapCard(board, key, (c) => ({ ...c, ...patch, changed_at: iso(now) }));
}

export function removeCard(board, key) {
  if (!hasCard(board, key)) return board;
  return { ...board, cards: board.cards.filter((c) => cardKey(c.pr) !== key) };
}

/** Sets `seen` and leaves `changed_at` as it is. */
export function markCardSeen(board, key) {
  if (!hasCard(board, key)) return board;
  return mapCard(board, key, (c) => ({ ...c, seen: true }));
}

export function markNewsSeen(board, key, now) {
  if (!hasCard(board, key)) return board;
  return mapCard(board, key, (c) => ({
    ...c,
    news_seen_at: iso(now),
    news_seen_sha: c.head_sha,
    new_commits: 0,
    new_comments: 0,
  }));
}

/**
 * Reads the board, applies `edit`, and writes it with the text it read as `expected`.
 * `write` throws when the file changed since that read; then the loop reads and edits again.
 * `edit` returns the same board object when it has nothing to change.
 * Nothing is awaited between the read and the write except the write itself.
 */
export async function mutateBoard({ read, write, edit, tries = 5 }) {
  for (let i = 0; i < tries; i++) {
    const text = await read();
    const board = parseBoard(text);
    const next = edit(board);
    if (next === board) return { board, written: false };
    try {
      await write(boardText(next), text);
    } catch {
      continue;
    }
    return { board: next, written: true };
  }
  throw new Error("board changed too often");
}
