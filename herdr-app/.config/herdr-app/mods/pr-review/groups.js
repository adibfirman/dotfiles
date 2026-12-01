/**
 * Grouping and sidebar text for the pr-review section.
 * A card goes into one of four groups. Text helpers give the exact sidebar strings.
 */

export const GROUPS = ["Needs you", "Inbox", "Reviewing", "Waiting"];

export const EMPTY_TEXT = "no PRs to review";

export const BOX_GROUPS = ["Needs you", "Inbox", "Reviewing"];

export function anyNews(card) {
  return card.new_commits > 0 || card.new_comments > 0 || card.dismissed === true;
}

export function needsYou(card) {
  if (card.step === "asks" || card.step === "failed") return true;
  if (card.step === "waiting") return anyNews(card);
  return false;
}

export function quietGroup(step) {
  if (step === "inbox") return "Inbox";
  if (step === "waiting") return "Waiting";
  return "Reviewing";
}

export function pickGroup(ny, step) {
  return ny ? "Needs you" : quietGroup(step);
}

export function columnOf(card) {
  return pickGroup(needsYou(card), card.step);
}

export function groupOf(card) {
  return columnOf(card);
}

export function boxes(cards) {
  return BOX_GROUPS.map((name) => ({
    name,
    count: cards.filter((c) => columnOf(c) === name).length,
  }));
}

export function sidebarMode(narrow, folded) {
  if (narrow) return "rail";
  if (folded) return "folded";
  return "open";
}

export function boxClick(name) {
  if (BOX_GROUPS.includes(name) || name === "Waiting") return "open-board";
  return undefined;
}

function changedAtMs(card) {
  const ms = Date.parse(card.changed_at);
  return Number.isNaN(ms) ? -Infinity : ms;
}

export function sortCards(cards) {
  return [...cards].sort((a, b) => {
    const unseenA = a.seen ? 1 : 0;
    const unseenB = b.seen ? 1 : 0;
    if (unseenA !== unseenB) return unseenA - unseenB;
    const ta = changedAtMs(a);
    const tb = changedAtMs(b);
    if (ta === tb) return 0;
    return tb > ta ? 1 : -1;
  });
}

export function groupCards(cards) {
  return GROUPS.map((name) => ({
    name,
    cards: sortCards(cards.filter((c) => columnOf(c) === name)),
  }));
}

export function visibleGroups(groups) {
  return groups.filter((g) => g.cards.length > 0);
}

export function headerText(n) {
  return `Reviews ${n}`;
}

export function groupTitle(group) {
  return `${group.name} ${group.cards.length}`;
}

export function cardLabel(card) {
  return `${card.pr.repo} #${card.pr.number}`;
}

export function railCount(cards) {
  return cards.filter((c) => columnOf(c) === "Needs you").length;
}

export function sidebarView(cards, narrow, folded) {
  const mode = sidebarMode(narrow, folded);
  if (mode === "rail") return { mode, text: String(railCount(cards)) };
  if (mode === "folded") return { mode, header: headerText(cards.length) };
  return { mode, header: headerText(cards.length), boxes: boxes(cards) };
}
