/**
 * GitHub query, parse and news counts for the pr-review section.
 * GitHub is reached only through an injected `exec(cmd, args)` that returns `{ code, stdout, stderr }`.
 * The cmd is always `gh`.
 */

import { cardKey } from "./board.js";

export function chunk(items, size = 40) {
  const out = [];
  for (let i = 0; i < items.length; i += size) out.push(items.slice(i, i + size));
  return out;
}

const PR_FIELDS =
  "state headRefOid title author { login } " +
  "commits(last: 100) { nodes { commit { oid committedDate } } } " +
  "comments(last: 100) { nodes { author { login __typename } createdAt } } " +
  "reviewThreads(first: 100) { nodes { isResolved comments(last: 20) { nodes { author { login __typename } createdAt } } } } " +
  "reviews(last: 50) { nodes { author { login } state submittedAt commit { oid } } }";

/** One GraphQL query with an alias `p<i>` for each PR. */
export function buildQuery(prs) {
  const aliases = prs.map(
    (pr, i) =>
      `p${i}: repository(owner: ${JSON.stringify(pr.owner)}, name: ${JSON.stringify(pr.repo)}) ` +
      `{ pullRequest(number: ${Number(pr.number)}) { ${PR_FIELDS} } }`,
  );
  return `query { ${aliases.join(" ")} }`;
}

function isBot(author) {
  const login = author?.login ?? "";
  return author?.__typename === "Bot" || login.endsWith("[bot]");
}

function toComment(node) {
  return { author: node.author?.login ?? "", bot: isBot(node.author), at: node.createdAt ?? "" };
}

function parsePr(pr, login) {
  const mine = (pr.reviews?.nodes ?? [])
    .filter((r) => r && r.author?.login === login && r.state !== "PENDING")
    .sort((a, b) => Date.parse(a.submittedAt) - Date.parse(b.submittedAt));
  const last = mine.length > 0 ? mine[mine.length - 1] : null;
  const comments = (pr.comments?.nodes ?? []).filter(Boolean).map(toComment);
  for (const thread of pr.reviewThreads?.nodes ?? []) {
    if (!thread || thread.isResolved !== false) continue;
    for (const node of thread.comments?.nodes ?? []) if (node) comments.push(toComment(node));
  }
  return {
    state: pr.state,
    head_sha: pr.headRefOid,
    title: pr.title,
    author: pr.author?.login ?? "",
    me: login,
    my_review: last
      ? { commit_sha: last.commit?.oid ?? "", submitted_at: last.submittedAt, state: last.state }
      : null,
    dismissed: last ? last.state === "DISMISSED" : false,
    commits: (pr.commits?.nodes ?? [])
      .filter((n) => n?.commit)
      .map((n) => ({ oid: n.commit.oid, date: n.commit.committedDate })),
    comments,
  };
}

/** A Map of card key to PR info. A PR that is missing in the response is absent from the map. */
export function parseChecks(json, prs, login) {
  const map = new Map();
  const data = json?.data ?? json ?? {};
  prs.forEach((pr, i) => {
    const found = data[`p${i}`]?.pullRequest;
    if (found) map.set(cardKey(pr), parsePr(found, login));
  });
  return map;
}

function ms(text) {
  const t = Date.parse(text);
  return Number.isNaN(t) ? -Infinity : t;
}

/** The new commits and new comments of a PR since my review. `seen = { at, sha }` may be empty. */
export function newsCounts(info, seen) {
  const review = info?.my_review;
  if (!review) return { new_commits: 0, new_comments: 0 };
  const s = seen ?? {};
  const cut = Math.max(ms(review.submitted_at), s.at ? ms(s.at) : -Infinity);
  const commits = info.commits ?? [];
  let newCommits;
  const reviewIdx = commits.findIndex((c) => c.oid === review.commit_sha);
  if (review.commit_sha === info.head_sha) {
    newCommits = 0;
  } else if (reviewIdx >= 0) {
    let from = reviewIdx;
    if (s.sha) {
      const seenIdx = commits.findIndex((c) => c.oid === s.sha);
      if (seenIdx > from) from = seenIdx;
    }
    newCommits = commits.length - 1 - from;
  } else {
    newCommits = Math.max(1, commits.filter((c) => ms(c.date) > cut).length);
  }
  const newComments = (info.comments ?? []).filter(
    (c) => !c.bot && c.author !== info.me && ms(c.at) > cut,
  ).length;
  return { new_commits: newCommits, new_comments: newComments };
}

/** Runs `gh` for the login and for each batch of PRs. */
export async function runGh({ exec, prs }) {
  const user = await exec("gh", ["api", "user", "--jq", ".login"]);
  if (user.code !== 0 && !(user.stdout ?? "").trim()) {
    return { ok: false, error: (user.stderr ?? "").trim() || "gh failed" };
  }
  const login = (user.stdout ?? "").trim();
  const infos = new Map();
  for (const batch of chunk(prs, 40)) {
    const res = await exec("gh", ["api", "graphql", "-f", "query=" + buildQuery(batch)]);
    const out = res.stdout ?? "";
    if (res.code !== 0 && !out.trim()) {
      return { ok: false, error: (res.stderr ?? "").trim() || "gh failed" };
    }
    let json;
    try {
      json = JSON.parse(out);
    } catch {
      return { ok: false, error: (res.stderr ?? "").trim() || "gh failed" };
    }
    for (const [key, info] of parseChecks(json, batch, login)) infos.set(key, info);
  }
  return { ok: true, error: "", login, infos };
}
