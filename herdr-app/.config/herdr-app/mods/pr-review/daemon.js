// Background daemon for pr-review (0px block in layouts/omarchy.json).
// Single writer for config.json and board.json so background timers and UI actions never race.
import { View, div } from "gpui-kit";
import * as fs from "fs/promises";
import { exec, hc, home, appHome, checking, notify, playSound, shared, setShared, readTextFile, writeTextFile } from "herdr";
import { STEPS, parsePrUrl, countsOf, mergeSourceItems, applyRemoteStatus, migrateMandorBoard } from "./model.js";
import { DEFAULT_REVIEW_BRIEF, DEFAULT_FETCH_SLACK_BRIEF, normalizeConfig, pathsOf } from "./config.js";
import { createGitHubHost } from "./hosts/github.js";
import { startReview, pollReviewCard, runSources, pollFetchJob, cleanupCardAgent } from "./runner.js";

export const SHARED_STATE = "pr-review.state";
export const SHARED_COUNTS = "pr-review.counts";
export const SHARED_CMD = "pr-review.cmd";

let cmdSeq = 0;
export function sendCommand(type, payload = {}) {
  setShared(SHARED_CMD, { id: `${Date.now()}-${++cmdSeq}`, type, payload });
}

async function readText(file) {
  try { return await readTextFile(file); } catch { return null; }
}

async function writeAtomic(file, text) {
  const dir = file.slice(0, file.lastIndexOf("/"));
  await fs.mkdir(dir, { recursive: true }).catch(() => {});
  for (let attempt = 0; attempt < 3; attempt++) {
    const cur = await readText(file);
    try {
      await writeTextFile(file, text, cur);
      return;
    } catch (e) {
      if (attempt === 2) throw e;
    }
  }
}

function makeRmPath(allowedRoot) {
  const prefix = `${allowedRoot}/`;
  return async (target) => {
    const p = String(target ?? "");
    if (!p.startsWith(prefix) || p.includes("..")) return;
    await exec("rm", ["-rf", p]).catch(() => {});
  };
}

function makeDeps(paths) {
  return {
    exec: (cmd, args, opts) => exec(cmd, args, opts).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) })),
    hc: (args) => hc(args).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) })),
    readFile: readText,
    writeFile: writeAtomic,
    mkdir: (dir) => fs.mkdir(dir, { recursive: true }),
    rm: makeRmPath(paths.stateDir),
    now: () => new Date().toISOString(),
  };
}

export default class DaemonView extends View {
  init(_props, cx) {
    if (checking()) return;
    this.paths = pathsOf(appHome());
    this.deps = makeDeps(this.paths);
    this.host = createGitHubHost(this.deps.exec);
    this.config = normalizeConfig(null);
    this.cards = [];
    this.pendingFetches = [];
    this.lastFetchAt = null;
    this.lastCheckAt = null;
    this.busy = null;
    this.error = null;
    this.me = null;
    this.lastCmdId = shared(SHARED_CMD)?.id ?? null;
    this.agentTickAt = 0;
    this.checkTickAt = 0;
    this.fetchTickAt = 0;
    this.inFlight = false;

    cx.spawn(async () => {
      await this.bootstrap();
      this.publish();
    });

    cx.timer.every(1000, (cx) => this.tick(cx));
  }

  async bootstrap() {
    await fs.mkdir(this.paths.briefsDir, { recursive: true });
    if ((await readText(`${this.paths.briefsDir}/review-brief.md`)) === null) {
      await writeAtomic(`${this.paths.briefsDir}/review-brief.md`, DEFAULT_REVIEW_BRIEF);
    }
    if ((await readText(`${this.paths.briefsDir}/fetch-slack.md`)) === null) {
      await writeAtomic(`${this.paths.briefsDir}/fetch-slack.md`, DEFAULT_FETCH_SLACK_BRIEF);
    }
    const rawCfg = await readText(this.paths.configFile);
    if (rawCfg === null) {
      this.config = normalizeConfig(null);
      await writeAtomic(this.paths.configFile, JSON.stringify(this.config, null, 2));
    } else {
      try { this.config = normalizeConfig(JSON.parse(rawCfg)); } catch { this.config = normalizeConfig(null); }
    }
    const rawBoard = await readText(this.paths.boardFile);
    if (rawBoard) {
      try {
        const b = JSON.parse(rawBoard);
        if (Array.isArray(b.cards)) this.cards = b.cards;
        this.lastFetchAt = b.lastFetchAt ?? null;
        this.lastCheckAt = b.lastCheckAt ?? null;
      } catch {
        // corrupt board file starts empty
      }
    } else {
      const mandorRaw = await readText(`${home()}/.local/state/mandor/boards/this-pc/reviews.json`);
      const migrated = mandorRaw ? migrateMandorBoard(mandorRaw, this.deps.now()) : null;
      if (migrated && migrated.cards.length) {
        this.cards = migrated.cards;
        this.lastFetchAt = migrated.lastFetchAt;
        this.lastCheckAt = migrated.lastCheckAt;
        await this.saveBoard();
      }
    }
    this.me = await this.host.me().catch(() => null);
  }

  async saveBoard() {
    await writeAtomic(this.paths.boardFile, JSON.stringify({
      cards: this.cards,
      lastFetchAt: this.lastFetchAt,
      lastCheckAt: this.lastCheckAt,
    }, null, 2));
  }

  publish() {
    setShared(SHARED_COUNTS, countsOf(this.cards));
    setShared(SHARED_STATE, {
      cards: this.cards,
      config: this.config,
      me: this.me,
      busy: this.busy,
      error: this.error,
      lastFetchAt: this.lastFetchAt,
      lastCheckAt: this.lastCheckAt,
      fetchRunning: this.pendingFetches.length > 0,
      paths: this.paths,
      updatedAt: Date.now(),
    });
  }

  alert(kind, title, body) {
    if (!this.config.notifications?.enabled) return;
    notify({ title, body, level: kind === "done" ? "success" : "warning" });
    if (this.config.notifications?.sound) {
      playSound(kind === "done" ? "done" : "blocked");
    }
  }

  tick(cx) {
    const cmd = shared(SHARED_CMD);
    if (cmd && cmd.id !== this.lastCmdId) {
      this.lastCmdId = cmd.id;
      cx.spawn(async () => { await this.handleCommand(cmd.type, cmd.payload ?? {}); });
      return;
    }
    if (this.inFlight) return;
    const now = Date.now();
    const needsBootPoll = this.pendingFetches.some((j) => j.promptPending) || this.cards.some((c) => c.step === STEPS.REVIEWING && c.terminal && c.promptPending);
    const pollMs = needsBootPoll ? 2000 : (this.config.intervals?.agentPollSeconds ?? 15) * 1000;
    const hasActiveAgents = this.pendingFetches.length > 0 || this.cards.some((c) => c.step === STEPS.REVIEWING && c.terminal);
    if (hasActiveAgents && now - this.agentTickAt >= pollMs) {
      this.agentTickAt = now;
      cx.spawn(async () => { await this.pollAgents(); });
      return;
    }
    if (this.config.intervals?.autoCheck && this.cards.length > 0) {
      const checkMs = (this.config.intervals.checkMinutes ?? 3) * 60_000;
      if (now - this.checkTickAt >= checkMs) {
        this.checkTickAt = now;
        cx.spawn(async () => { await this.syncHost(); });
        return;
      }
    }
    if (this.config.intervals?.autoFetch && !this.pendingFetches.length) {
      const fetchMs = (this.config.intervals.fetchMinutes ?? 30) * 60_000;
      if (now - this.fetchTickAt >= fetchMs) {
        this.fetchTickAt = now;
        cx.spawn(async () => { await this.fetchNow(); });
      }
    }
  }

  async handleCommand(type, p) {
    this.error = null;
    try {
      if (type === "fetch") await this.fetchNow();
      else if (type === "check") await this.syncHost();
      else if (type === "add-pr") await this.addManualPr(p.prUrl, p.threadUrl);
      else if (type === "edit-thread") await this.editThread(p.id, p.threadUrl);
      else if (type === "mark-seen") await this.markSeen(p.id);
      else if (type === "drop") await this.dropCard(p.id);
      else if (type === "start-review") await this.beginReview(p.id);
      else if (type === "answered") await this.markAnswered(p.id);
      else if (type === "save-config") await this.saveConfig(p.config);
      else if (type === "toggle-interval") await this.toggleInterval(p.key);
    } catch (e) {
      this.error = String(e?.message ?? e);
      this.busy = null;
      this.publish();
    }
  }

  async saveConfig(nextRaw) {
    this.config = normalizeConfig(nextRaw);
    await writeAtomic(this.paths.configFile, JSON.stringify(this.config, null, 2));
    this.publish();
  }

  async toggleInterval(key) {
    if (key !== "autoFetch" && key !== "autoCheck") return;
    const next = { ...this.config, intervals: { ...this.config.intervals, [key]: !this.config.intervals[key] } };
    await this.saveConfig(next);
  }

  async fetchNow() {
    if (this.inFlight) return;
    this.inFlight = true;
    this.busy = "Fetching sources…";
    this.publish();
    try {
      const { items, pendingFetches, errors } = await runSources(this.config, this.host, this.paths, this.deps);
      if (items.length) {
        const res = mergeSourceItems(this.cards, items, this.deps.now());
        this.cards = res.cards;
        if (res.added.length) this.alert("request", `${res.added.length} new PR${res.added.length > 1 ? "s" : ""}`, res.added.map((c) => `${c.repo} #${c.number}`).join(", "));
      }
      this.pendingFetches.push(...pendingFetches);
      this.lastFetchAt = this.deps.now();
      this.fetchTickAt = Date.now();
      if (errors.length) this.error = errors.join(" · ");
      await this.saveBoard();
    } finally {
      this.busy = null;
      this.inFlight = false;
      this.publish();
    }
    if (this.cards.length) await this.syncHost();
  }

  async syncHost() {
    if (this.inFlight || !this.cards.length) return;
    this.inFlight = true;
    this.busy = "Checking PRs…";
    this.publish();
    try {
      const me = this.me || await this.host.me();
      this.me = me;
      const remotes = await this.host.checkPrs(this.cards, me);
      const res = applyRemoteStatus(this.cards, remotes, this.deps.now());
      this.cards = res.cards;
      for (const rm of res.removed) await cleanupCardAgent(rm, this.deps);
      if (res.newlyNeedsYou.length) {
        this.alert("request", `${res.newlyNeedsYou.length} PR${res.newlyNeedsYou.length > 1 ? "s" : ""} need you`, res.newlyNeedsYou.map((c) => `${c.repo} #${c.number}`).join(", "));
      }
      this.lastCheckAt = this.deps.now();
      this.checkTickAt = Date.now();
      await this.saveBoard();
    } catch (e) {
      this.error = String(e?.message ?? e);
    } finally {
      this.busy = null;
      this.inFlight = false;
      this.publish();
    }
  }

  async addManualPr(prUrl, threadUrl) {
    const pr = parsePrUrl(prUrl);
    if (!pr) throw new Error("Invalid PR URL. Expected https://github.com/<owner>/<repo>/pull/<n>");
    const me = this.me || await this.host.me();
    this.me = me;
    const remotes = await this.host.checkPrs([pr], me);
    const remote = remotes.get(pr.id);
    if (!remote) throw new Error(`PR not found or no access: ${pr.repoFull}#${pr.number}`);
    if (remote.state === "MERGED" || remote.state === "CLOSED") {
      throw new Error(`PR ${pr.repoFull}#${pr.number} is already ${remote.state.toLowerCase()}.`);
    }
    const merged = mergeSourceItems(this.cards, [{
      pr,
      title: remote.title,
      prAuthor: remote.author,
      threadUrl: String(threadUrl ?? "").trim(),
      sourceId: "manual",
      sourceLabel: "Manual",
      at: this.deps.now(),
    }], this.deps.now());
    const synced = applyRemoteStatus(merged.cards, remotes, this.deps.now());
    this.cards = synced.cards;
    await this.saveBoard();
    this.publish();
  }

  async editThread(id, threadUrl) {
    const clean = String(threadUrl ?? "").trim();
    this.cards = this.cards.map((c) => (c.id === id ? { ...c, threadUrl: clean, changedAt: this.deps.now() } : c));
    await this.saveBoard();
    this.publish();
  }

  async markSeen(id) {
    const now = this.deps.now();
    this.cards = this.cards.map((c) => {
      if (c.id !== id || c.dismissed) return c;
      return { ...c, newsSeenAt: now, newsSeenSha: c.headSha || c.reviewedSha, newCommits: 0, newComments: 0, changedAt: now };
    });
    await this.saveBoard();
    this.publish();
  }

  async dropCard(id) {
    const card = this.cards.find((c) => c.id === id);
    if (card) await cleanupCardAgent(card, this.deps);
    this.cards = this.cards.filter((c) => c.id !== id);
    await this.saveBoard();
    this.publish();
  }

  async beginReview(id) {
    const idx = this.cards.findIndex((c) => c.id === id);
    if (idx < 0) return;
    const card = this.cards[idx];
    this.cards[idx] = { ...card, step: STEPS.CLONING, error: "", question: "", changedAt: this.deps.now() };
    this.publish();
    try {
      const started = await startReview(card, this.config, this.host, this.paths, this.deps);
      this.cards = this.cards.map((c) => (c.id === id ? started : c));
    } catch (e) {
      this.cards = this.cards.map((c) => (c.id === id ? { ...c, step: STEPS.FAILED, error: String(e?.message ?? e), changedAt: this.deps.now() } : c));
    }
    await this.saveBoard();
    this.publish();
  }

  async markAnswered(id) {
    const card = this.cards.find((c) => c.id === id);
    if (!card || card.step !== STEPS.ASKS) return;
    if (card.runDir) await this.deps.rm(`${card.runDir}/result.json`);
    this.cards = this.cards.map((c) => (c.id === id ? { ...c, step: STEPS.REVIEWING, question: "", changedAt: this.deps.now() } : c));
    await this.saveBoard();
    this.publish();
  }

  async pollAgents() {
    if (this.inFlight) return;
    this.inFlight = true;
    let changed = false;
    try {
      const stillPending = [];
      let addedCount = 0;
      for (const job of this.pendingFetches) {
        const res = await pollFetchJob(job, this.deps);
        if (!res.done) {
          stillPending.push(res.job);
          continue;
        }
        changed = true;
        if (res.error) this.error = res.error;
        if (res.items.length) {
          const merged = mergeSourceItems(this.cards, res.items, this.deps.now());
          this.cards = merged.cards;
          addedCount += merged.added.length;
        }
      }
      this.pendingFetches = stillPending;
      if (addedCount > 0) this.alert("request", `${addedCount} new PR${addedCount > 1 ? "s" : ""} fetched`, "Open PR Review to inspect.");

      const nextCards = [];
      for (const c of this.cards) {
        if (c.step !== STEPS.REVIEWING || !c.terminal) {
          nextCards.push(c);
          continue;
        }
        const { card, event } = await pollReviewCard(c, this.deps);
        if (card !== c) changed = true;
        if (event) this.alert(event.kind, event.title, event.body);
        nextCards.push(card);
      }
      this.cards = nextCards;
      if (changed) {
        await this.saveBoard();
        this.publish();
      }
    } finally {
      this.inFlight = false;
    }
  }

  render() {
    return div().id("pr-review-daemon").size_full();
  }
}
