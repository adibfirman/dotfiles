/**
 * Alert decisions for the pr-review section.
 * Pure functions: they say which toasts and sounds to fire. They fire nothing.
 */
import { columnOf, cardLabel } from "./groups.js";

const NEEDS_YOU = "Needs you";

function keyOf(card) {
  return `${card.pr.repo}#${card.pr.number}`;
}

export function movedIntoNeedsYou(prevCards, nextCards) {
  const before = new Map(prevCards.map((c) => [keyOf(c), c]));
  return nextCards.filter((card) => {
    const old = before.get(keyOf(card));
    if (!old) return false;
    return columnOf(old) !== NEEDS_YOU && columnOf(card) === NEEDS_YOU;
  });
}

export function alertsFor({ prevCards, nextCards, settings, newCount }) {
  const toasts = [];
  const sounds = [];
  const moved = movedIntoNeedsYou(prevCards, nextCards);
  if (settings.toasts && newCount > 0) {
    toasts.push({ title: "pr-review", body: `${newCount} new PRs to review` });
  }
  if (settings.toasts) {
    for (const card of moved) {
      toasts.push({ title: "pr-review", body: cardLabel(card) });
    }
  }
  if (settings.sound && moved.length > 0) sounds.push("blocked");
  return { toasts, sounds };
}
