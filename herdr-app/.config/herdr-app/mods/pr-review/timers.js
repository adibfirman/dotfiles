export const POLL_MS = 15000;

const BUSY_STEPS = ["cloning", "reviewing", "asks"];

function due({ on, minutes, last, lastTry, running, now }) {
  if (!on || running) return false;
  const since = Math.max(Date.parse(last) || 0, lastTry || 0);
  return now - since >= minutes * 60000;
}

/** True when an automatic Slack fetch should start now. */
export function fetchDue({ settings, board, lastTry, running, now }) {
  return due({
    on: settings.auto_fetch, minutes: settings.fetch_minutes, last: board.last_fetch, lastTry, running, now,
  });
}

/** True when an automatic GitHub check should start now. */
export function checkDue({ settings, board, lastTry, running, now }) {
  return due({
    on: settings.auto_check, minutes: settings.check_minutes, last: board.last_check, lastTry, running, now,
  });
}

const time = (value) => Date.parse(value) || 0;

/** The oldest `inbox` cards to review now, up to the free review slots. */
export function autoReviewPicks({ settings, cards }) {
  if (!settings.auto_review) return [];
  const busy = cards.filter((c) => BUSY_STEPS.includes(c.step)).length;
  const free = Math.max(0, settings.max_reviews - busy);
  return cards
    .filter((c) => c.step === "inbox")
    .sort((a, b) => time(a.changed_at) - time(b.changed_at) || time(a.mentioned_at) - time(b.mentioned_at))
    .slice(0, free);
}
