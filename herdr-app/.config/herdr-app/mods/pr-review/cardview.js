// Pure card detail and action logic for the board window: no herdr imports, so `node --test` can load it.

export function prUrl(card) {
  const { owner, repo, number } = card.pr ?? {};
  return `https://github.com/${owner}/${repo}/pull/${number}`;
}

function show(value) {
  if (value === undefined || value === null || value === "") return "-";
  return String(value);
}

export function detailRows(card) {
  return [
    ["Title", show(card.title)],
    ["Author", show(card.author)],
    ["PR", prUrl(card)],
    ["Slack thread", show(card.thread_url)],
    ["Step", show(card.step)],
    ["Verdict", show(card.verdict)],
    ["New commits", show(card.new_commits)],
    ["New comments", show(card.new_comments)],
    ["Question", show(card.question)],
    ["Error", show(card.error)],
  ];
}

export function hasNews(card) {
  return (card.new_commits ?? 0) > 0 || (card.new_comments ?? 0) > 0 || Boolean(card.dismissed);
}

export function actionsFor(card) {
  const actions = [];
  if (card.step === "inbox" || card.step === "failed") actions.push("Review");
  if (card.step === "waiting") actions.push("Review again");
  if (card.step === "waiting" && hasNews(card)) actions.push("Mark seen");
  if (card.workspace) actions.push("Go to agent");
  actions.push("Open PR", "Remove");
  return actions;
}
