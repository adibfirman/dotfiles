// Agent runner and source executor. All IO passed via `deps` so unit tests swap dependencies cleanly.
import { STEPS, parseReviewResult, parseFetchResult, slugOf } from "./model.js";
import { DEFAULT_REVIEW_BRIEF, DEFAULT_FETCH_SLACK_BRIEF, renderBrief } from "./config.js";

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

  const customBrief = await deps.readFile(`${paths.briefsDir}/${config.reviewBrief}`);
  const briefText = renderBrief(customBrief || DEFAULT_REVIEW_BRIEF, {
    pr: `${card.repoFull}#${card.number}`,
    url: card.url,
    headSha,
    threadUrl: card.threadUrl || "",
  });
  await deps.writeFile(`${runDir}/brief.md`, briefText);

  const { terminal, promptPending } = await launchAgent(deps, {
    name: uniqueName("pr", slug),
    cwd: runDir,
    agent: config.agent,
    prompt: REVIEW_PROMPT,
  });

  return {
    ...card,
    headSha,
    step: STEPS.REVIEWING,
    terminal,
    runDir,
    promptPending,
    trustSent: false,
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
        card: { ...card, step: STEPS.FAILED, error: parsed.error, question: "", changedAt: nowIso },
        event: { kind: "request", title: `Review failed on ${card.repo} #${card.number}`, body: parsed.error },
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

export async function runSources(config, host, paths, deps) {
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
