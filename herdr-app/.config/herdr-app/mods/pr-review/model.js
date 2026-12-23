// Pure domain model for pr-review. Zero herdr imports so node --test runs directly.

export const STEPS = Object.freeze({
  INBOX: "inbox",
  CLONING: "cloning",
  REVIEWING: "reviewing",
  DRAFT: "draft",
  ASKS: "asks",
  FAILED: "failed",
  WAITING: "waiting",
});

export const VERDICTS = new Set(["approve", "request_changes", "comment"]);

export const COLUMNS = Object.freeze(["needsYou", "inbox", "reviewing", "waiting"]);

const GITHUB_PR_RE = /^https?:\/\/github\.com\/([A-Za-z0-9_.-]+)\/([A-Za-z0-9_.-]+)\/pull\/(\d+)(?:[/?#].*)?$/i;
const GITHUB_PR_SCAN_RE = /https?:\/\/github\.com\/([A-Za-z0-9_.-]+)\/([A-Za-z0-9_.-]+)\/pull\/(\d+)/gi;
const SHA_RE = /^[0-9a-f]{7,40}$/i;
const SLACK_USER_RE = /^[UW][A-Z0-9]+$/;
const SLACK_MARKUP_RE = /<([^<>|]*)(?:\|([^<>]*))?>/g;
const HTTP_URL_RE = /^https?:\/\/\S+$/i;

export function parsePrUrl(raw) {
  const s = String(raw ?? "").trim();
  const m = s.match(GITHUB_PR_RE);
  if (!m) return null;
  const [, owner, repo, numStr] = m;
  const number = Number(numStr);
  if (!Number.isInteger(number) || number <= 0) return null;
  const url = `https://github.com/${owner}/${repo}/pull/${number}`;
  return { host: "github", owner, repo, repoFull: `${owner}/${repo}`, number, id: `github:${owner}/${repo}#${number}`, url };
}

export function extractPrUrls(text) {
  const out = [];
  const seen = new Set();
  for (const m of String(text ?? "").matchAll(GITHUB_PR_SCAN_RE)) {
    const parsed = parsePrUrl(m[0]);
    if (!parsed || seen.has(parsed.id)) continue;
    seen.add(parsed.id);
    out.push(parsed);
  }
  return out;
}

export function needsYou(card) {
  if (!card) return false;
  if (card.step === STEPS.ASKS || card.step === STEPS.FAILED || card.step === STEPS.DRAFT) return true;
  if (card.step === STEPS.WAITING) {
    return (card.newCommits ?? 0) > 0 || Boolean(card.dismissed);
  }
  return false;
}

export function cardColumn(card) {
  if (needsYou(card)) return "needsYou";
  if (card.step === STEPS.INBOX) return "inbox";
  if (card.step === STEPS.WAITING) return "waiting";
  return "reviewing";
}

export function groupCards(cards) {
  const groups = { needsYou: [], inbox: [], reviewing: [], waiting: [] };
  const sorted = [...(cards ?? [])].sort((a, b) => {
    const ta = Date.parse(a.reviewedAt || a.mentionedAt || a.changedAt || 0) || 0;
    const tb = Date.parse(b.reviewedAt || b.mentionedAt || b.changedAt || 0) || 0;
    return tb - ta;
  });
  for (const c of sorted) groups[cardColumn(c)].push(c);
  return groups;
}

export function countsOf(cards) {
  const g = groupCards(cards);
  return {
    needsYou: g.needsYou.length,
    inbox: g.inbox.length,
    reviewing: g.reviewing.length,
    waiting: g.waiting.length,
    total: (cards ?? []).length,
  };
}

export function afterSeen(news, reviewedSha, seenSha, seenAtIso) {
  const seenMs = Date.parse(seenAtIso ?? "") || 0;
  let from = -1;
  for (let i = 0; i < news.length; i++) {
    if (news[i].commit && news[i].sha === seenSha) from = i;
  }
  const out = [];
  for (let i = 0; i < news.length; i++) {
    const n = news[i];
    const atMs = Date.parse(n.at ?? "") || 0;
    let keep = false;
    if (!n.commit) keep = atMs > seenMs;
    else if (from >= 0) keep = i > from;
    else if (seenSha === reviewedSha) keep = true;
    else keep = atMs > seenMs;
    if (keep) out.push(n);
  }
  return out;
}

export function unseenNews(card, news) {
  if (!Array.isArray(news) || !news.length) return [];
  const seenMs = Date.parse(card.newsSeenAt ?? "") || 0;
  const revMs = Date.parse(card.reviewedAt ?? "") || 0;
  if (!(seenMs > revMs)) return news;
  return afterSeen(news, card.reviewedSha ?? "", card.newsSeenSha ?? "", card.newsSeenAt);
}

export function countNews(news) {
  let commits = 0, comments = 0;
  for (const n of news ?? []) {
    if (n.commit) commits++;
    else comments++;
  }
  return { commits, comments };
}

function unescapeHtml(s) {
  return String(s ?? "")
    .replace(/&amp;/g, "&")
    .replace(/&lt;/g, "<")
    .replace(/&gt;/g, ">")
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'");
}

function plainSlackText(s) {
  return unescapeHtml(s).replace(SLACK_MARKUP_RE, (_m, target, label) => {
    if (target.startsWith("@") || target.startsWith("!")) {
      return `@${(label || target).replace(/^[@!]+/, "")}`;
    }
    return label || target;
  });
}

function capText(s, max = 200) {
  const clean = String(s ?? "").trim();
  return clean.length > max ? `${clean.slice(0, max - 1)}…` : clean;
}

function slackTsToIso(ts) {
  const [secStr, fracStr = "0"] = String(ts ?? "").trim().split(".");
  const sec = Number(secStr);
  if (!Number.isFinite(sec) || sec <= 0) return null;
  const ms = sec * 1000 + Math.floor(Number((fracStr + "000").slice(0, 3)) || 0);
  return new Date(ms).toISOString();
}

export function parseReviewResult(rawText) {
  let obj;
  try {
    obj = typeof rawText === "string" ? JSON.parse(rawText) : rawText;
  } catch (e) {
    return { ok: false, error: `result.json: ${e.message}` };
  }
  if (!obj || typeof obj !== "object") return { ok: false, error: "result.json: expected object" };
  const question = String(obj.question ?? "").trim();
  const error = String(obj.error ?? "").trim();
  if (question) return { ok: true, question };
  if (error) return { ok: true, error };
  const verdict = String(obj.verdict ?? "").trim();
  const sha = String(obj.sha ?? "").trim();
  if (!VERDICTS.has(verdict)) return { ok: false, error: `result.json: unknown verdict "${verdict}"` };
  if (!SHA_RE.test(sha)) return { ok: false, error: `result.json: bad sha "${sha}"` };
  const reviewUrl = unescapeHtml(obj.review_url ?? obj.reviewUrl ?? "").trim();
  const replyUrl = unescapeHtml(obj.reply_url ?? obj.replyUrl ?? obj.slack_url ?? obj.slackUrl ?? "").trim();
  if (obj.draft === true) {
    const stage = obj.stage === "publish" ? "publish" : "submit";
    const commentsCount = Math.max(0, Math.round(Number(obj.comments_count ?? obj.commentsCount) || 0));
    return {
      ok: true,
      draft: {
        stage,
        verdict,
        sha,
        reviewUrl,
        summary: capText(obj.summary ?? "", 400),
        commentsCount,
        replyPreview: capText(obj.reply_preview ?? obj.replyPreview ?? "", 300),
      },
    };
  }
  return { ok: true, verdict, sha, reviewUrl, replyUrl };
}

// Parses agnostic { ok, items: [{ prUrl, threadUrl?, author?, text?, at?, channel? }] }
// AND legacy Slack { slack_ok, me, messages: [...] }.
export function parseFetchResult(rawText, source = {}) {
  let obj;
  try {
    obj = typeof rawText === "string" ? JSON.parse(rawText) : rawText;
  } catch (e) {
    return { ok: false, items: [], skipped: 0, error: `result.json: ${e.message}` };
  }
  if (!obj || typeof obj !== "object") return { ok: false, items: [], skipped: 0, error: "result.json: expected object" };

  const sourceId = source.id ?? "agent-fetch";
  const sourceLabel = source.label ?? "Agent";

  // Agnostic format
  if ("items" in obj || "ok" in obj) {
    if (obj.ok === false) {
      return { ok: false, items: [], skipped: 0, error: String(obj.error ?? "").trim() || `${sourceLabel} fetch failed` };
    }
    const byId = new Map();
    let skipped = 0;
    for (const it of Array.isArray(obj.items) ? obj.items : []) {
      const pr = parsePrUrl(it?.prUrl ?? it?.pr_url ?? it?.url);
      if (!pr) { skipped++; continue; }
      const threadUrl = unescapeHtml(it.threadUrl ?? it.thread_url ?? "").trim();
      const validThread = threadUrl && HTTP_URL_RE.test(threadUrl) ? threadUrl : "";
      const at = it.at && !Number.isNaN(Date.parse(it.at)) ? new Date(it.at).toISOString() : new Date().toISOString();
      const rec = {
        pr,
        threadUrl: validThread,
        sourceId,
        sourceLabel: it.channel ? `${sourceLabel} ${it.channel}` : sourceLabel,
        author: String(it.author ?? "").trim(),
        text: capText(it.text ?? "", 200),
        at,
      };
      const prev = byId.get(pr.id);
      if (!prev || Date.parse(rec.at) > Date.parse(prev.at)) byId.set(pr.id, rec);
    }
    return { ok: true, items: [...byId.values()], skipped };
  }

  // Legacy Slack format
  if (!obj.slack_ok) {
    return { ok: false, items: [], skipped: 0, error: String(obj.error ?? "").trim() || "Could not reach Slack" };
  }
  const me = String(obj.me ?? "").trim();
  if (!SLACK_USER_RE.test(me)) {
    return { ok: false, items: [], skipped: 0, error: `result.json: bad Slack user ID "${me}"` };
  }
  const byId = new Map();
  let skipped = 0;
  for (const msg of Array.isArray(obj.messages) ? obj.messages : []) {
    const raw = unescapeHtml(msg?.text ?? "");
    const thread = unescapeHtml(msg?.permalink ?? "").trim();
    const at = slackTsToIso(msg?.ts);
    const mentions = raw.includes(`<@${me}>`) || raw.includes(`<@${me}|`);
    const prs = extractPrUrls(raw);
    if (!mentions || !prs.length || !HTTP_URL_RE.test(thread) || !at) {
      skipped++;
      continue;
    }
    const author = String(msg.user_name || msg.user || "").trim();
    const text = capText(plainSlackText(raw), 200);
    for (const pr of prs) {
      const rec = {
        pr,
        threadUrl: thread,
        sourceId,
        sourceLabel: msg.channel ? `${sourceLabel} ${msg.channel}` : sourceLabel,
        author,
        text,
        at,
      };
      const prev = byId.get(pr.id);
      if (!prev || Date.parse(rec.at) > Date.parse(prev.at)) byId.set(pr.id, rec);
    }
  }
  return { ok: true, items: [...byId.values()], skipped };
}

export function mergeSourceItems(cards, items, nowIso) {
  const next = cards.map((c) => ({ ...c }));
  const byId = new Map(next.map((c, i) => [c.id, i]));
  const added = [];
  for (const item of items ?? []) {
    const pr = item.pr ?? parsePrUrl(item.prUrl);
    if (!pr) continue;
    const idx = byId.get(pr.id);
    if (idx !== undefined) {
      const c = next[idx];
      const newer = item.at && (!c.mentionedAt || Date.parse(item.at) > Date.parse(c.mentionedAt));
      if (item.threadUrl && (!c.threadUrl || newer)) {
        c.threadUrl = item.threadUrl;
        if (item.sourceLabel) c.sourceLabel = item.sourceLabel;
        if (item.text) c.mentionText = item.text;
        if (item.at) c.mentionedAt = item.at;
      }
      continue;
    }
    const card = {
      id: pr.id,
      host: pr.host,
      owner: pr.owner,
      repo: pr.repo,
      repoFull: pr.repoFull,
      number: pr.number,
      url: pr.url,
      title: item.title || `${pr.repo} #${pr.number}`,
      author: item.prAuthor || item.author || "",
      sourceId: item.sourceId || "manual",
      sourceLabel: item.sourceLabel || "Manual",
      threadUrl: item.threadUrl || "",
      mentionText: item.text || "",
      mentionedAt: item.at || nowIso,
      step: STEPS.INBOX,
      rereview: false,
      verdict: "",
      dismissed: false,
      reviewedSha: "",
      reviewedAt: "",
      reviewUrl: "",
      headSha: "",
      newCommits: 0,
      newComments: 0,
      terminal: "",
      runDir: "",
      question: "",
      promptPending: false,
      trustSent: false,
      error: "",
      newsSeenAt: "",
      newsSeenSha: "",
      changedAt: nowIso,
    };
    byId.set(card.id, next.length);
    next.push(card);
    added.push(card);
  }
  return { cards: next, added };
}

export function applyRemoteStatus(cards, remotesById, nowIso) {
  const kept = [];
  const removed = [];
  const newlyNeedsYou = [];

  for (const orig of cards ?? []) {
    const r = remotesById.get(orig.id);
    if (!r) {
      kept.push(orig);
      continue;
    }
    if (r.state === "MERGED" || r.state === "CLOSED") {
      removed.push(orig);
      continue;
    }
    const wasNeedsYou = needsYou(orig);
    const c = { ...orig };
    if (r.title) c.title = r.title;
    if (r.author) c.author = r.author;
    if (r.headSha) c.headSha = r.headSha;

    const hasMyReview = Boolean(r.myVerdict || r.dismissed);
    if (hasMyReview) {
      c.verdict = r.myVerdict || c.verdict;
      c.dismissed = Boolean(r.dismissed);
      if (r.mySha) c.reviewedSha = r.mySha;
      if (r.myAt) c.reviewedAt = r.myAt;
      if (r.myUrl) c.reviewUrl = r.myUrl;
      if (c.step === STEPS.INBOX) {
        c.step = STEPS.WAITING;
        c.changedAt = nowIso;
      }
      const unseen = unseenNews(c, r.news ?? []);
      const { commits, comments } = countNews(unseen);
      c.newCommits = commits;
      c.newComments = comments;
    } else if (c.step === STEPS.WAITING) {
      c.dismissed = false;
      c.newCommits = 0;
      c.newComments = 0;
    }

    if (!wasNeedsYou && needsYou(c)) newlyNeedsYou.push(c);
    kept.push(c);
  }
  return { cards: kept, removed, newlyNeedsYou };
}

export function diffRows(patch) {
  if (!patch) return [];
  const rows = [];
  let n = 0;
  for (const line of String(patch).split("\n")) {
    const m = line.match(/^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@/);
    if (m) {
      n = Number(m[1]);
      rows.push({ kind: "@", number: null, text: line });
      continue;
    }
    if (line.startsWith("+")) {
      rows.push({ kind: "+", number: n++, text: line.slice(1) });
    } else if (line.startsWith("-")) {
      rows.push({ kind: "-", number: null, text: line.slice(1) });
    } else if (line.startsWith(" ")) {
      rows.push({ kind: "", number: n++, text: line.slice(1) });
    } else if (line.length > 0) {
      rows.push({ kind: "", number: null, text: line });
    }
  }
  return rows;
}

export function ago(iso, nowMs = Date.now()) {
  const t = Date.parse(iso ?? "");
  if (!Number.isFinite(t)) return "";
  const s = Math.max(0, Math.floor((nowMs - t) / 1000));
  if (s < 60) return "now";
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h`;
  return `${Math.floor(h / 24)}d`;
}

export function recoverInterruptedCards(cards, nowIso) {
  let changed = false;
  const next = (cards ?? []).map((c) => {
    if (c.step !== STEPS.CLONING) return c;
    changed = true;
    return {
      ...c,
      step: STEPS.FAILED,
      terminal: "",
      runDir: "",
      promptPending: false,
      trustSent: false,
      error: "Cloning was interrupted before agent started",
      changedAt: nowIso,
    };
  });
  return { cards: next, changed };
}

export function cancelReviewCard(card, nowIso) {
  const hasReview = Boolean(card.verdict || card.reviewedAt || card.reviewedSha || card.dismissed);
  return {
    ...card,
    step: hasReview ? STEPS.WAITING : STEPS.INBOX,
    terminal: "",
    runDir: "",
    promptPending: false,
    trustSent: false,
    question: "",
    error: "",
    draft: null,
    changedAt: nowIso,
  };
}

export function applyReviewStarted(cards, id, started) {
  let applied = false;
  const next = (cards ?? []).map((c) => {
    if (c.id !== id || c.step !== STEPS.CLONING) return c;
    applied = true;
    return {
      ...c,
      headSha: started.headSha || c.headSha,
      step: started.step,
      terminal: started.terminal,
      runDir: started.runDir,
      promptPending: Boolean(started.promptPending),
      trustSent: Boolean(started.trustSent),
      question: started.question ?? "",
      error: started.error ?? "",
      changedAt: started.changedAt,
    };
  });
  return { cards: next, applied };
}

export function applyPolledCard(cards, polledCard, expectedTerminal) {
  let applied = false;
  const next = (cards ?? []).map((c) => {
    if (c.id !== polledCard.id || c.terminal !== expectedTerminal) return c;
    applied = true;
    return polledCard;
  });
  return { cards: next, applied };
}

export function pickAutoReviewCards(cards, maxParallel = 2) {
  const list = cards ?? [];
  const active = list.filter((c) => c.step === STEPS.CLONING || c.step === STEPS.REVIEWING).length;
  const slots = Math.max(0, Math.round(Number(maxParallel) || 0) - active);
  if (slots <= 0) return [];
  const eligible = list.filter((c) => (
    c.step === STEPS.INBOX ||
    (c.step === STEPS.WAITING && ((c.newCommits ?? 0) > 0 || Boolean(c.dismissed)))
  ));
  eligible.sort((a, b) => {
    const ta = Date.parse(a.reviewedAt || a.mentionedAt || a.changedAt || 0) || 0;
    const tb = Date.parse(b.reviewedAt || b.mentionedAt || b.changedAt || 0) || 0;
    return tb - ta;
  });
  return eligible.slice(0, slots);
}

export function slugOf(card) {
  const num = String(card.number ?? "0");
  const base = String(card.repo ?? "pr").toLowerCase().replace(/[^a-z0-9-_]/g, "-").slice(0, Math.max(1, 22 - num.length));
  return `${base}-${num}`;
}

// Migrates a mandor reviews.json file into pr-review's board shape.
export function migrateMandorBoard(rawText, nowIso = new Date().toISOString()) {
  let obj;
  try {
    obj = typeof rawText === "string" ? JSON.parse(rawText) : rawText;
  } catch {
    return null;
  }
  if (!obj || !Array.isArray(obj.cards)) return null;
  const cards = [];
  const seenIds = new Set();
  for (const m of obj.cards) {
    const owner = String(m?.pr?.owner ?? "").trim();
    const repo = String(m?.pr?.repo ?? "").trim();
    const number = Number(m?.pr?.number);
    if (!owner || !repo || !Number.isInteger(number) || number <= 0) continue;
    const id = `github:${owner}/${repo}#${number}`;
    if (seenIds.has(id)) continue;
    seenIds.add(id);

    const rawStep = String(m.step ?? STEPS.INBOX);
    const step = rawStep === STEPS.WAITING || rawStep === STEPS.INBOX || rawStep === STEPS.FAILED
      ? rawStep
      : rawStep === STEPS.ASKS
        ? STEPS.FAILED
        : STEPS.INBOX;
    const channel = String(m.channel ?? "").trim();
    const threadUrl = String(m.thread_url ?? "").trim();
    const sourceLabel = channel ? `Slack ${channel}` : threadUrl ? "Slack" : "Manual";

    cards.push({
      id,
      host: "github",
      owner,
      repo,
      repoFull: `${owner}/${repo}`,
      number,
      url: `https://github.com/${owner}/${repo}/pull/${number}`,
      title: String(m.title ?? `${repo} #${number}`),
      author: String(m.author ?? ""),
      sourceId: channel || threadUrl ? "slack-review" : "manual",
      sourceLabel,
      threadUrl,
      mentionText: String(m.mention_text ?? ""),
      mentionedAt: String(m.mentioned_at ?? nowIso),
      step,
      rereview: Boolean(m.rereview),
      verdict: VERDICTS.has(m.verdict) ? m.verdict : "",
      dismissed: Boolean(m.dismissed),
      reviewedSha: String(m.reviewed_sha ?? ""),
      reviewedAt: String(m.reviewed_at ?? ""),
      reviewUrl: String(m.review_url ?? ""),
      headSha: String(m.head_sha ?? ""),
      newCommits: Number(m.new_commits) || 0,
      newComments: Number(m.new_comments) || 0,
      terminal: "",
      runDir: "",
      question: "",
      promptPending: false,
      trustSent: false,
      error: step === STEPS.FAILED ? String(m.error || m.question || "Migrated from mandor") : "",
      newsSeenAt: String(m.news_seen_at ?? ""),
      newsSeenSha: String(m.news_seen_sha ?? ""),
      changedAt: String(m.changed_at ?? nowIso),
    });
  }
  return {
    cards,
    lastFetchAt: obj.last_fetch || null,
    lastCheckAt: obj.last_check || null,
  };
}
