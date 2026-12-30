// Agent runner and source executor. All IO passed via `deps` so unit tests swap dependencies cleanly.
import { STEPS, parseReviewResult, parseFetchResult, slugOf } from "./model.js";
import {
  DEFAULT_STAGE_REVIEW,
  DEFAULT_STAGE_SUBMIT,
  DEFAULT_STAGE_PUBLISH,
  DEFAULT_FETCH_SLACK_BRIEF,
  renderBrief,
  composeReviewBrief,
  approvalMessageFor,
  normalizeConfig,
} from "./config.js";

const REVIEW_PROMPT = "Read ./brief.md and follow it.";
const TRUST_PATTERNS = [
  /do you trust the files in this folder/i,
  /yes,\s*i trust this folder/i,
  /trust this directory/i,
  /is this a project you created or one you trust/i,
];

export function hcStatusOf(info) {
  if (!info || typeof info !== "object") return "";
  if (typeof info.status === "string") return info.status;
  return String(info.status?.state ?? "");
}

export function isTrustPrompt(screenText) {
  const s = String(screenText ?? "");
  return TRUST_PATTERNS.some((re) => re.test(s));
}

export function trustKeys(screenText) {
  const s = String(screenText ?? "");
  const noIdx = s.search(/no,\s*exit/i);
  const yesIdx = s.search(/yes,\s*i trust/i);
  if (noIdx >= 0 && yesIdx > noIdx) return ["down", "enter"];
  return ["enter"];
}

function uniqueName(prefix, base) {
  const suffix = Date.now().toString(36).slice(-4);
  const raw = `${prefix}-${base}-${suffix}`.toLowerCase().replace(/[^a-z0-9-_]/g, "-");
  return raw.slice(0, 32);
}

async function runCmd(deps, cmd, args, opts = {}) {
  const r = await deps.exec(cmd, args, opts);
  if (r.code !== 0) throw new Error((r.stderr || r.stdout || `${cmd} exit ${r.code}`).trim().slice(0, 300));
  return r;
}

async function launchAgent(deps, { name, cwd, agent }) {
  const args = [
    "run", "--bg", "--json", "--no-parent", "--outlive-parent",
    "--name", name, "--cwd", cwd,
    "--", agent.command, ...(agent.args ?? []),
  ];
  const r = await deps.hc(args);
  if (r.code !== 0) throw new Error((r.stderr || r.stdout || `hc run exit ${r.code}`).trim().slice(0, 300));
  const data = JSON.parse(r.stdout);
  const addr = data.address || data.id || name;
  return { terminal: addr, promptPending: true };
}

export async function startReview(card, config, host, paths, deps) {
  const nowIso = deps.now();
  const slug = slugOf(card);
  const runDir = `${paths.reposDir}/${slug}`;
  const repoDir = `${runDir}/repo`;

  await deps.rm(runDir);
  await deps.mkdir(runDir);
  for (const [cmd, args] of host.clonePlan(card, repoDir)) {
    await runCmd(deps, cmd, args, { timeout: 180_000 });
  }

  let headSha = card.headSha;
  if (!headSha) {
    const rev = await runCmd(deps, "git", ["-C", repoDir, "rev-parse", "HEAD"], { timeout: 15_000 });
    headSha = rev.stdout.trim();
  }

  const wf = config.workflow ?? {};
  const [reviewPrompt, submitPrompt, publishPrompt] = await Promise.all([
    deps.readFile(`${paths.briefsDir}/${wf.reviewBrief || "stage-review.md"}`),
    deps.readFile(`${paths.briefsDir}/${wf.submitBrief || "stage-submit.md"}`),
    deps.readFile(`${paths.briefsDir}/${wf.publishBrief || "stage-publish.md"}`),
  ]);
  const briefText = composeReviewBrief({
    reviewPrompt: reviewPrompt || DEFAULT_STAGE_REVIEW,
    submitPrompt: submitPrompt || DEFAULT_STAGE_SUBMIT,
    publishPrompt: publishPrompt || DEFAULT_STAGE_PUBLISH,
    workflow: wf,
    vars: {
      pr: `${card.repoFull}#${card.number}`,
      url: card.url,
      headSha,
      threadUrl: card.threadUrl || "",
    },
  });
  await deps.writeFile(`${runDir}/brief.md`, briefText);

  const { terminal, promptPending } = await launchAgent(deps, {
    name: uniqueName("pr", slug),
    cwd: runDir,
    agent: config.agent,
  });

  return {
    ...card,
    headSha,
    step: STEPS.REVIEWING,
    terminal,
    runDir,
    promptPending,
    trustSent: false,
    draft: null,
    question: "",
    error: "",
    changedAt: nowIso,
  };
}

export async function cleanupCardAgent(card, deps) {
  if (card.terminal) {
    await deps.hc(["kill", card.terminal]).catch(() => {});
  }
  if (card.runDir) {
    await deps.rm(card.runDir).catch(() => {});
  }
}

export async function approveDraftCard(card, config, deps) {
  if (!card?.terminal || !card?.runDir) {
    return { ok: false, error: "Agent terminal closed before approval — retry review" };
  }
  const res = await deps.hc(["get", "--json", card.terminal]).catch(() => ({ code: 1, stdout: "" }));
  let info = null;
  if (res.code === 0 && res.stdout) {
    try { info = JSON.parse(res.stdout); } catch { info = null; }
  }
  if (!info || info.state !== "live") {
    return { ok: false, error: "Agent terminal closed before approval — retry review" };
  }
  await deps.rm(`${card.runDir}/result.json`);
  const msg = approvalMessageFor(card.draft?.stage, config?.workflow, Boolean(card.threadUrl));
  const sent = await deps.hc(["send", card.terminal, msg]).catch((e) => ({ code: 1, stderr: String(e?.message ?? e) }));
  if (sent.code !== 0) {
    return { ok: false, error: (sent.stderr || sent.stdout || "Failed to send approval to agent").trim().slice(0, 240) };
  }
  return { ok: true };
}

function sameDraft(a, b) {
  if (!a || !b) return false;
  return (
    a.stage === b.stage &&
    a.verdict === b.verdict &&
    a.sha === b.sha &&
    a.summary === b.summary &&
    a.commentsCount === b.commentsCount &&
    a.replyPreview === b.replyPreview &&
    a.reviewUrl === b.reviewUrl
  );
}

async function isTerminalLive(terminal, deps) {
  const res = await deps.hc(["get", "--json", terminal]).catch(() => ({ code: 1, stdout: "" }));
  if (res.code !== 0 || !res.stdout) return false;
  try {
    return JSON.parse(res.stdout)?.state === "live";
  } catch {
    return false;
  }
}

export async function pollReviewCard(card, deps) {
  if (!card.runDir || !card.terminal) return { card, event: null };
  const nowIso = deps.now();

  const rawResult = await deps.readFile(`${card.runDir}/result.json`);
  if (rawResult !== null) {
    const parsed = parseReviewResult(rawResult);
    if (!parsed.ok) {
      return {
        card: { ...card, step: STEPS.FAILED, error: parsed.error, changedAt: nowIso },
        event: { kind: "request", title: `${card.repo} #${card.number}`, body: parsed.error },
      };
    }
    if (parsed.question) {
      return {
        card: { ...card, step: STEPS.ASKS, question: parsed.question, error: "", changedAt: nowIso },
        event: { kind: "request", title: `Agent asks on ${card.repo} #${card.number}`, body: parsed.question },
      };
    }
    if (parsed.error) {
      return {
        card: { ...card, step: STEPS.FAILED, draft: null, error: parsed.error, question: "", changedAt: nowIso },
        event: { kind: "request", title: `Review failed on ${card.repo} #${card.number}`, body: parsed.error },
      };
    }
    if (parsed.draft) {
      if (card.step === STEPS.DRAFT) {
        const live = await isTerminalLive(card.terminal, deps);
        if (!live) {
          return {
            card: { ...card, step: STEPS.FAILED, terminal: "", draft: null, error: "Agent terminal closed before approval — retry review", changedAt: nowIso },
            event: { kind: "request", title: `Review failed on ${card.repo} #${card.number}`, body: "Agent terminal closed before approval" },
          };
        }
        if (sameDraft(card.draft, parsed.draft)) return { card, event: null };
        return {
          card: {
            ...card,
            draft: parsed.draft,
            verdict: parsed.draft.verdict,
            reviewUrl: parsed.draft.reviewUrl || card.reviewUrl,
            changedAt: nowIso,
          },
          event: null,
        };
      }
      const stageLabel = parsed.draft.stage === "publish" ? "Channel reply" : parsed.draft.verdict;
      return {
        card: {
          ...card,
          step: STEPS.DRAFT,
          draft: parsed.draft,
          verdict: parsed.draft.verdict,
          reviewUrl: parsed.draft.reviewUrl || card.reviewUrl,
          question: "",
          error: "",
          changedAt: nowIso,
        },
        event: { kind: "request", title: `Draft ready on ${card.repo} #${card.number}`, body: `${stageLabel} — open PR Review to approve.` },
      };
    }
    await cleanupCardAgent(card, deps);
    return {
      card: {
        ...card,
        step: STEPS.WAITING,
        verdict: parsed.verdict,
        reviewUrl: parsed.reviewUrl || card.reviewUrl,
        reviewedSha: parsed.sha,
        reviewedAt: nowIso,
        dismissed: false,
        newCommits: 0,
        newComments: 0,
        terminal: "",
        runDir: "",
        draft: null,
        question: "",
        error: "",
        promptPending: false,
        trustSent: false,
        changedAt: nowIso,
      },
      event: { kind: "done", title: `Reviewed ${card.repo} #${card.number}`, body: `Verdict: ${parsed.verdict}` },
    };
  }

  const res = await deps.hc(["get", "--json", card.terminal]).catch(() => ({ code: 1, stdout: "" }));
  if (res.code !== 0 || !res.stdout) {
    return {
      card: { ...card, step: STEPS.FAILED, terminal: "", error: "Agent terminal disappeared without writing result.json", changedAt: nowIso },
      event: { kind: "request", title: `Review failed on ${card.repo} #${card.number}`, body: "Agent exited without result.json" },
    };
  }
  let info;
  try { info = JSON.parse(res.stdout); } catch { return { card, event: null }; }

  if (info.state !== "live") {
    return {
      card: { ...card, step: STEPS.FAILED, terminal: "", error: `Agent exited (${info.exit_code ?? "stopped"}) without writing result.json`, changedAt: nowIso },
      event: { kind: "request", title: `Review failed on ${card.repo} #${card.number}`, body: "Agent exited without result.json" },
    };
  }

  const status = hcStatusOf(info);
  const needsStartHelp = card.promptPending || info.first_message?.sent === false || status === "blocked";

  if (needsStartHelp) {
    const screen = await deps.hc(["read", "--lines", "40", card.terminal]).catch(() => ({ code: 1, stdout: "" }));
    if (screen.code === 0 && isTrustPrompt(screen.stdout)) {
      if (!card.trustSent) {
        await deps.hc(["keys", card.terminal, ...trustKeys(screen.stdout)]).catch(() => {});
        return { card: { ...card, trustSent: true, promptPending: true }, event: null };
      }
      return { card, event: null };
    }
    if (status === "blocked") {
      return {
        card: { ...card, step: STEPS.ASKS, question: "Agent is waiting for input in terminal", changedAt: nowIso },
        event: { kind: "request", title: `Agent needs input on ${card.repo} #${card.number}`, body: "Open Peek to answer." },
      };
    }
  }

  if (card.promptPending && (status === "idle" || status === "done")) {
    const sent = await deps.hc(["send", card.terminal, REVIEW_PROMPT]).catch(() => ({ code: 1 }));
    if (sent.code === 0) {
      return { card: { ...card, promptPending: false }, event: null };
    }
  }

  return { card, event: null };
}

// Reads config.json and board.json before the daemon may write either of them.
// Throws when a file exists but cannot be read, so the caller never saves over it.
export async function loadSavedState(paths, deps) {
  const rawConfig = await deps.readFileStrict(paths.configFile);
  let config = normalizeConfig(null);
  if (rawConfig !== null) {
    try { config = normalizeConfig(JSON.parse(rawConfig)); } catch {
      // broken config falls back to the defaults
    }
  }
  const state = {
    config,
    configMissing: rawConfig === null,
    boardMissing: false,
    cards: [],
    pendingFetches: [],
    lastFetchAt: null,
    lastCheckAt: null,
    warning: null,
  };

  const rawBoard = await deps.readFileStrict(paths.boardFile);
  if (rawBoard === null) return { ...state, boardMissing: true };

  let board = null;
  try { board = JSON.parse(rawBoard); } catch {
    // handled below, together with a board that has no card list
  }
  if (!Array.isArray(board?.cards)) {
    const kept = `${paths.boardFile}.corrupt-${deps.now().replace(/[:.]/g, "-")}`;
    await runCmd(deps, "mv", [paths.boardFile, kept]);
    return {
      ...state,
      warning: `board.json was broken. It is kept as ${kept.slice(kept.lastIndexOf("/") + 1)}. Press Fetch to rebuild the board.`,
    };
  }
  return {
    ...state,
    cards: board.cards,
    pendingFetches: Array.isArray(board.pendingFetches) ? board.pendingFetches : [],
    lastFetchAt: board.lastFetchAt ?? null,
    lastCheckAt: board.lastCheckAt ?? null,
  };
}

export async function runSources(config, host, paths, deps, running = []) {
  // Every run of a source uses the same folder, so a new Fetch replaces the ones that still run.
  for (const job of running) await deps.hc(["kill", job.terminal]);
  const items = [];
  const pendingFetches = [];
  const errors = [];

  for (const src of config.sources ?? []) {
    if (!src.enabled) continue;
    if (src.type === "github-search") {
      try {
        const found = await host.searchPrs(src.query, src);
        items.push(...found);
      } catch (e) {
        errors.push(`${src.label}: ${e.message ?? e}`);
      }
      continue;
    }
    if (src.type === "agent-fetch") {
      try {
        const runDir = `${paths.fetchDir}/${src.id}`;
        await deps.rm(runDir);
        await deps.mkdir(runDir);
        const sinceIso = new Date(Date.now() - (src.lookBackDays ?? 3) * 86_400_000).toISOString();
        const custom = await deps.readFile(`${paths.briefsDir}/${src.brief}`);
        const briefText = renderBrief(custom || DEFAULT_FETCH_SLACK_BRIEF, {
          sourceLabel: src.label,
          channels: (src.channels ?? []).join(", "),
          sinceIso,
        });
        await deps.writeFile(`${runDir}/brief.md`, briefText);
        const { terminal, promptPending } = await launchAgent(deps, {
          name: uniqueName("fetch", src.id),
          cwd: runDir,
          agent: config.agent,
          prompt: REVIEW_PROMPT,
        });
        pendingFetches.push({ source: src, terminal, runDir, promptPending, trustSent: false, startedAt: deps.now() });
      } catch (e) {
        errors.push(`${src.label}: ${e.message ?? e}`);
      }
    }
  }
  return { items, pendingFetches, errors };
}

export async function pollFetchJob(job, deps) {
  const raw = await deps.readFile(`${job.runDir}/result.json`);
  if (raw !== null) {
    await deps.hc(["kill", job.terminal]).catch(() => {});
    await deps.rm(job.runDir).catch(() => {});
    const parsed = parseFetchResult(raw, job.source);
    return { done: true, items: parsed.items, skipped: parsed.skipped, error: parsed.ok ? null : parsed.error };
  }

  const res = await deps.hc(["get", "--json", job.terminal]).catch(() => ({ code: 1, stdout: "" }));
  if (res.code !== 0 || !res.stdout) {
    await deps.rm(job.runDir).catch(() => {});
    return { done: true, items: [], skipped: 0, error: `${job.source.label}: fetch agent exited without result.json` };
  }
  let info;
  try { info = JSON.parse(res.stdout); } catch { return { done: false, job }; }
  if (info.state !== "live") {
    await deps.rm(job.runDir).catch(() => {});
    return { done: true, items: [], skipped: 0, error: `${job.source.label}: fetch agent stopped without result.json` };
  }

  const status = hcStatusOf(info);
  if (job.promptPending || status === "blocked") {
    const screen = await deps.hc(["read", "--lines", "40", job.terminal]).catch(() => ({ code: 1, stdout: "" }));
    if (screen.code === 0 && isTrustPrompt(screen.stdout)) {
      if (!job.trustSent) {
        await deps.hc(["keys", job.terminal, ...trustKeys(screen.stdout)]).catch(() => {});
        return { done: false, job: { ...job, trustSent: true, promptPending: true } };
      }
      return { done: false, job };
    }
  }
  if (job.promptPending && (status === "idle" || status === "done")) {
    const sent = await deps.hc(["send", job.terminal, REVIEW_PROMPT]).catch(() => ({ code: 1 }));
    if (sent.code === 0) return { done: false, job: { ...job, promptPending: false } };
  }
  return { done: false, job };
}
