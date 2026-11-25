/**
 * Slack fetch logic for the pr-review section: the brief, the result parser, and the board edits.
 * Every function here is pure.
 */
import { addCard, cardKey, newCard } from "./board.js";

export const FETCH_STOPPED = "the fetch agent stopped without a result";
export const FETCH_GRACE_MS = 30000;
export const FETCH_SPACE = "🔍 review fetch";

const DAY_MS = 86400000;
const ME_RE = /^[UW][A-Z0-9]+$/;
const PR_RE = /github\.com\/([\w.-]+)\/([\w.-]+)\/pull\/(\d+)/g;

/** The later of the look-back date and the last fetch, as an ISO string. */
export function fetchSince(settings, board, now) {
  const back = new Date(now).getTime() - settings.look_back_days * DAY_MS;
  const last = Date.parse(board.last_fetch);
  return new Date(Number.isNaN(last) ? back : Math.max(back, last)).toISOString();
}

export function renderFetchBrief(template, settings, since) {
  return template
    .split("{{CHANNELS}}").join(settings.channels.join(", "))
    .split("{{SINCE}}").join(since);
}

/** The text of a result file gives `{ ok, mentions }` or `{ ok: false, error }`. */
export function parseFetchResult(text) {
  let result;
  try {
    result = JSON.parse(text);
  } catch {
    return { ok: false, error: "bad fetch result" };
  }
  if (!result || typeof result !== "object" || Array.isArray(result)) {
    return { ok: false, error: "bad fetch result" };
  }
  if (result.slack_ok === false) return { ok: false, error: result.error || "slack failed" };
  const me = result.me;
  if (typeof me !== "string" || !ME_RE.test(me) || !Array.isArray(result.messages)) {
    return { ok: true, mentions: [] };
  }
  const best = new Map();
  for (const m of result.messages) {
    if (!m || typeof m.text !== "string" || typeof m.permalink !== "string") continue;
    if (!m.text.includes(`<@${me}>`) && !m.text.includes(`<@${me}|`)) continue;
    if (!m.permalink.startsWith("https://") || !m.permalink.includes(".slack.com/")) continue;
    const prs = new Map();
    for (const hit of m.text.matchAll(PR_RE)) {
      const pr = { owner: hit[1], repo: hit[2], number: Number(hit[3]) };
      prs.set(cardKey(pr), pr);
    }
    for (const [key, pr] of prs) {
      const mention = {
        pr,
        thread_url: m.permalink,
        mention_text: m.text.slice(0, 200),
        mentioned_at: m.ts,
        channel: m.channel,
        author: m.user_name,
      };
      const old = best.get(key);
      if (!old || Number(mention.mentioned_at) > Number(old.mentioned_at)) best.set(key, mention);
    }
  }
  return { ok: true, mentions: [...best.values()] };
}

/**
 * `lookup` maps a card key to `{ state, reviewed, title, author }`.
 * A card that exists only gets a newer `thread_url`. An open PR without a card gets a new card.
 */
export function addMentions(board, mentions, lookup, now) {
  let next = board;
  let added = 0;
  for (const m of mentions) {
    const key = cardKey(m.pr);
    const card = next.cards.find((c) => cardKey(c.pr) === key);
    if (card) {
      if (Number(m.mentioned_at) > Number(card.mentioned_at)) {
        next = { ...next, cards: next.cards.map((c) => (c === card ? { ...c, thread_url: m.thread_url } : c)) };
      }
      continue;
    }
    const info = lookup.get(key);
    if (info?.state !== "OPEN") continue;
    const made = addCard(next, newCard({
      pr: m.pr,
      title: info.title ?? "",
      author: info.author ?? m.author,
      thread_url: m.thread_url,
      channel: m.channel,
      mention_text: m.mention_text,
      mentioned_at: m.mentioned_at,
      step: info.reviewed ? "waiting" : "inbox",
    }, now));
    if (made !== next) added++;
    next = made;
  }
  return { board: next, added };
}

export function finishFetch(board, now) {
  return { ...board, last_fetch: new Date(now).toISOString(), fetch_workspace: "", fetch_started: "" };
}

export function failFetch(board) {
  return { ...board, fetch_workspace: "", fetch_started: "" };
}
