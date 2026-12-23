// GitHub host adapter via `gh` CLI. Swappable execFn for tests.
import { parsePrUrl } from "../model.js";

const BATCH_SIZE = 40;
const LOGIN_RE = /^[A-Za-z0-9-]+$/;
const VERDICT_MAP = {
  APPROVED: "approve",
  CHANGES_REQUESTED: "request_changes",
  COMMENTED: "comment",
};

function firstLine(text) {
  for (const raw of String(text ?? "").split("\n")) {
    const line = raw.trim();
    if (line) return line.length > 120 ? `${line.slice(0, 119)}…` : line;
  }
  return "";
}

function buildStatusQuery(me, prs, withText) {
  const fields = prs
    .map((pr, i) => `p${i}: repository(owner: ${JSON.stringify(pr.owner)}, name: ${JSON.stringify(pr.repo)}) { pullRequest(number: ${pr.number}) { ...f } }`)
    .join(" ");
  const commitText = withText ? " messageHeadline author { name user { login } }" : "";
  const commentText = withText ? " bodyText" : "";
  return `query { ${fields} }
fragment f on PullRequest {
  state title headRefOid author { login }
  reviews(author: ${JSON.stringify(me)}, last: 20, states: [APPROVED, CHANGES_REQUESTED, COMMENTED, DISMISSED]) {
    nodes { id state submittedAt url commit { oid } }
  }
  timelineItems(last: 50, itemTypes: [REVIEW_DISMISSED_EVENT]) {
    nodes { ... on ReviewDismissedEvent { previousReviewState review { id } } }
  }
  commits(last: 100) { nodes { commit { oid committedDate${commitText} } } }
  comments(last: 50) { nodes { author { __typename login } createdAt${commentText} } }
  reviewThreads(last: 50) { nodes { isResolved comments(last: 20) { nodes { author { __typename login } createdAt${commentText} } } } }
}`;
}

function computeNews(node, me, sha, myAtIso) {
  const myAtMs = Date.parse(myAtIso ?? "") || 0;
  const out = [];
  const commits = node.commits?.nodes ?? [];
  if (sha && sha !== node.headRefOid) {
    const idx = commits.findIndex((c) => c.commit?.oid === sha);
    for (let i = 0; i < commits.length; i++) {
      const c = commits[i].commit;
      const cMs = Date.parse(c?.committedDate ?? "") || 0;
      if ((idx >= 0 && i > idx) || (idx < 0 && cMs > myAtMs)) {
        const author = c.author?.user?.login || c.author?.name || "";
        out.push({ commit: true, sha: c.oid, author, at: c.committedDate, text: firstLine(c.messageHeadline) });
      }
    }
  }
  const comments = [];
  const add = (list) => {
    for (const c of list ?? []) {
      const a = c.author;
      const cMs = Date.parse(c.createdAt ?? "") || 0;
      if (a && a.login !== me && a.__typename !== "Bot" && cMs > myAtMs) {
        comments.push({ commit: false, author: a.login, at: c.createdAt, text: firstLine(c.bodyText) });
      }
    }
  };
  add(node.comments?.nodes);
  for (const th of node.reviewThreads?.nodes ?? []) {
    if (!th.isResolved) add(th.comments?.nodes);
  }
  comments.sort((a, b) => (Date.parse(a.at) || 0) - (Date.parse(b.at) || 0));
  return [...out, ...comments];
}

export function parseGraphQLStatus(raw, me, prs) {
  const resp = JSON.parse(raw);
  if (!resp.data && resp.errors?.length) {
    throw new Error(`gh api graphql: ${resp.errors[0].message}`);
  }
  const out = new Map();
  for (let i = 0; i < prs.length; i++) {
    const node = resp.data?.[`p${i}`]?.pullRequest;
    if (!node) continue;
    const remote = {
      state: node.state,
      title: node.title ?? "",
      author: node.author?.login ?? "",
      headSha: node.headRefOid ?? "",
      myVerdict: "",
      dismissed: false,
      mySha: "",
      myAt: "",
      myUrl: "",
      news: [],
    };
    const reviews = node.reviews?.nodes ?? [];
    if (reviews.length) {
      const decisive = [...reviews].reverse().find((rv) => rv.state !== "COMMENTED");
      const mine = decisive ?? reviews[reviews.length - 1];
      let st = mine.state;
      if (st === "DISMISSED") {
        remote.dismissed = true;
        const ev = (node.timelineItems?.nodes ?? []).find((e) => e.review?.id === mine.id);
        st = ev?.previousReviewState ?? "";
      }
      remote.myVerdict = VERDICT_MAP[st] ?? "";
      if (remote.myVerdict || remote.dismissed) {
        remote.myAt = mine.submittedAt ?? "";
        remote.myUrl = mine.url ?? "";
        remote.mySha = mine.commit?.oid ?? "";
        remote.news = computeNews(node, me, remote.mySha, remote.myAt);
      }
    }
    out.set(prs[i].id, remote);
  }
  return out;
}

export function parseSearchOutput(raw, source = {}) {
  const list = JSON.parse(raw || "[]");
  const out = [];
  for (const row of Array.isArray(list) ? list : []) {
    const pr = parsePrUrl(row.url);
    if (!pr) continue;
    out.push({
      pr,
      title: row.title || `${pr.repo} #${pr.number}`,
      prAuthor: row.author?.login ?? "",
      author: row.author?.login ?? "",
      threadUrl: "",
      sourceId: source.id ?? "gh-assigned",
      sourceLabel: source.label ?? "GitHub",
      text: "",
      at: row.updatedAt || row.createdAt || new Date().toISOString(),
    });
  }
  return out;
}

const DETAIL_QUERY = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) {
      title body url state isDraft additions deletions changedFiles headRefName baseRefName headRefOid createdAt updatedAt
      author { login }
      comments(last: 30) { nodes { body createdAt author { __typename login } } }
      reviews(last: 30) { nodes { body state submittedAt author { __typename login } } }
      files(first: 100) { nodes { path additions deletions } }
      head: commits(last: 1) { nodes { commit { statusCheckRollup { contexts(first: 50) { nodes {
        ... on CheckRun { name status conclusion detailsUrl }
        ... on StatusContext { context state targetUrl }
      } } } } } }
    }
  }
}`;

function normalizeCheck(node) {
  if ("context" in node) {
    const st = String(node.state ?? "").toUpperCase();
    const status = st === "SUCCESS" ? "passed" : st === "PENDING" ? "running" : "failed";
    return { name: node.context, status, url: node.targetUrl ?? "" };
  }
  const st = String(node.status ?? "").toUpperCase();
  const c = String(node.conclusion ?? "").toUpperCase();
  let status = "running";
  if (st === "COMPLETED") {
    status = ["SUCCESS", "NEUTRAL", "SKIPPED"].includes(c) ? "passed" : "failed";
  }
  return { name: node.name, status, url: node.detailsUrl ?? "" };
}

export function createGitHubHost(execFn) {
  let cachedMe = null;

  async function gh(args, timeout = 30_000) {
    const r = await execFn("gh", args, { timeout });
    if (r.code !== 0 && !r.stdout) {
      throw new Error((r.stderr || `gh exit ${r.code}`).trim().slice(0, 300));
    }
    return r;
  }

  async function twice(fn) {
    try { return await fn(); } catch { return await fn(); }
  }

  return {
    kind: "github",

    async me() {
      if (cachedMe) return cachedMe;
      const r = await gh(["api", "user", "--jq", ".login"], 15_000);
      const login = r.stdout.trim();
      if (!LOGIN_RE.test(login)) throw new Error(`gh api user: bad login "${login}"`);
      cachedMe = login;
      return login;
    },

    async checkPrs(prs, me) {
      if (!prs.length) return new Map();
      const login = me || await this.me();
      const out = new Map();
      for (let i = 0; i < prs.length; i += BATCH_SIZE) {
        const part = prs.slice(i, i + BATCH_SIZE);
        const r = await twice(() => gh(["api", "graphql", "-f", `query=${buildStatusQuery(login, part, false)}`], 25_000));
        for (const [k, v] of parseGraphQLStatus(r.stdout, login, part)) out.set(k, v);
      }
      return out;
    },

    async fetchNews(pr, me) {
      const login = me || await this.me();
      const r = await twice(() => gh(["api", "graphql", "-f", `query=${buildStatusQuery(login, [pr], true)}`], 25_000));
      return parseGraphQLStatus(r.stdout, login, [pr]).get(pr.id)?.news ?? [];
    },

    async fetchDetail(pr) {
      const r = await twice(() => gh([
        "api", "graphql",
        "-f", `query=${DETAIL_QUERY}`,
        "-f", `owner=${pr.owner}`,
        "-f", `name=${pr.repo}`,
        "-F", `number=${pr.number}`,
      ], 30_000));
      const n = JSON.parse(r.stdout).data?.repository?.pullRequest;
      if (!n) throw new Error(`No PR data for ${pr.repoFull}#${pr.number}`);
      const ctx = n.head?.nodes?.[0]?.commit?.statusCheckRollup?.contexts?.nodes ?? [];
      return {
        title: n.title ?? "",
        body: n.body ?? "",
        url: n.url ?? pr.url,
        state: n.state,
        isDraft: Boolean(n.isDraft),
        additions: n.additions ?? 0,
        deletions: n.deletions ?? 0,
        changedFiles: n.changedFiles ?? 0,
        headRef: n.headRefName ?? "",
        baseRef: n.baseRefName ?? "",
        headSha: n.headRefOid ?? "",
        author: n.author?.login ?? "",
        checks: ctx.map(normalizeCheck),
        files: n.files?.nodes ?? [],
        comments: (n.comments?.nodes ?? []).map((c) => ({
          author: c.author?.login ?? "ghost",
          bot: c.author?.__typename === "Bot",
          at: c.createdAt,
          body: c.body ?? "",
        })),
        reviews: (n.reviews?.nodes ?? []).map((rv) => ({
          author: rv.author?.login ?? "ghost",
          bot: rv.author?.__typename === "Bot",
          state: rv.state,
          at: rv.submittedAt,
          body: rv.body ?? "",
        })),
      };
    },

    async fetchPatches(pr) {
      const r = await twice(() => gh(["api", `repos/${pr.owner}/${pr.repo}/pulls/${pr.number}/files?per_page=100`], 30_000));
      return JSON.parse(r.stdout).map((f) => ({
        path: f.filename,
        additions: f.additions ?? 0,
        deletions: f.deletions ?? 0,
        status: f.status ?? "modified",
        patch: f.patch ?? null,
      }));
    },

    async searchPrs(query, source) {
      const parts = String(query || "review-requested:@me is:open").trim().split(/\s+/).filter(Boolean);
      const args = ["search", "prs", ...parts, "--limit", "50", "--json", "url,title,author,createdAt,updatedAt"];
      const r = await gh(args, 25_000);
      return parseSearchOutput(r.stdout, source);
    },

    clonePlan(pr, destDir) {
      const repoUrl = `https://github.com/${pr.owner}/${pr.repo}.git`;
      return [
        ["git", ["clone", "--filter=blob:none", "--no-checkout", repoUrl, destDir]],
        ["git", ["-C", destDir, "fetch", "origin", `pull/${pr.number}/head`]],
        ["git", ["-C", destDir, "checkout", "FETCH_HEAD"]],
      ];
    },
  };
}
