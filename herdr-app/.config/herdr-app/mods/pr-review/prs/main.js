// prs: the Pull request tab of a forge run window (props.run). The list shows this run's pull requests: one row per
// repo (a workspace run has several), any state, and a row for a repo with no PR yet. A workspace run has an Add
// button: it gives the run a pull request that exists already, with `forge pr add`. A row opens its detail:
// Overview (the Checks, Comments, and Approvals box, every check on a click, then the activity list), Commits, and
// Files changed.
// The window makes this view when the Pull request tab is clicked and releases it when another tab is clicked, so the
// list loads when the tab opens. The detail
// data (commits, files, check times, required checks, reviewers asked) loads when a row opens. The last list, the
// details, and where you were live in shared "prs.cache" for this run: a reopened window draws them at once.
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex, TextView, TextareaState, Textarea } from "gpui-base";
import * as fs from "fs/promises";
import { theme, settings, exec, readTextFile, notify, appHome, home, shared, setShared, props as given, window as host, spaces, panes, run, closeOverlay, openOverlay } from "herdr";
import { BUSY_BEAT_MS, DIFF_SHOW_MAX, activity, addPrArgs, ago, annotationCounts, annotationGroups, annotationHeading, autoOpen, bodyParts, checkLine, diffRows, goTarget, lineCount, localAutoOpen, localBadges, localFiles, metaLine, newFilePatch, overview, parseWorktrees, placeAnnotations, prState, prUrlLines, restoreView, sortChecks, sortPrs, stateIcon, timeline, worktreeList, worstLevel } from "./model.js";
import { fetchPrDetail, fetchPrPatches, fetchRunPr } from "./github.js";

// A Lucide icon from omarchy-chrome/; it takes the text color of its parent.
const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();

const REFRESH_MS = 120_000;
const STANDALONE_TTL_MS = 300_000;
const STANDALONE_CACHE_MAX = 50;
const STANDALONE_PATCHES = new Map();
// Git reads write nothing under .git (no index lock, no fsmonitor cookie). A copy of READ in omarchy-changes/main.js.
const GIT_READ = ["--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "diff.autoRefreshIndex=false"];
// The Local section shows at most this many files: the same limit as the GitHub files.
const LOCAL_MAX = 100;
const forgeBin = () => `${home()}/.local/bin/forge`;
const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);

// One retry: GitHub sometimes answers these queries with a 502.
const twice = async (f) => {
  try {
    return await f();
  } catch {
    return await f();
  }
};

// A loading placeholder: a grey bar with a lighter band that slides across it and back (a shimmer). w: px, or
// null for the full width.
const shimmer = (t, w, h = 12) => div().h(h).flex_none().relative().overflow_hidden().rounded(4).bg(alpha(t.foreground, 0.06))
  .when(w == null, (e) => e.w_full()).when(w != null, (e) => e.w(w))
  .child(div().absolute().top(0).h(h).w(80).bg(alpha(t.foreground, 0.14)).loop("left", { from: -80, to: 520, period: 1600, easing: "linear" }));

export default class Prs extends View {
  init(props0, cx) {
    const given0 = props0 ?? given() ?? {};
    this.run = given0.run ?? null;
    this.standalone = given0.pr ?? null;
    Object.assign(this, { items: [], local: new Map(), error: null, loading: false, pending: 0, at: null, open: this.standalone ? `${this.standalone.repo}#${this.standalone.number}` : null, sub: "overview",
      details: new Map(), detailLoading: null, detailError: null, busy: null, config: {},
      // The checks list (closed at first), and the opened folds of the activity list (resolved threads, older commits).
      checksOpen: false, unfolded: new Set(),
      // The add row of the list: open or not, and the error of the last add.
      addOpen: false, addError: null,
      // The diffs of the Files changed tab: the row key that loads them now, and the error of the last load.
      patchLoading: null, patchError: null,
      // The Local section of the Files changed tab: its data { key, files, patches } (on this view only), the row key
      // that loads it now, and the error of the last load.
      localDiff: null, localLoading: null, localError: null });
    this.form = TextareaState.new({ placeholder: "The URL of a pull request that exists already (one per line)", rows: 1 });
    this.form.set_auto_grow(1, 6);
    const v = this.run ? restoreView(shared("prs.cache"), this.run, given0.reset === true) : null;
    if (v) {
      Object.assign(this, { items: v.items, local: new Map(v.local), at: v.at, open: v.open,
        sub: v.sub, details: new Map(v.details) });
      // A reset opens the list: the cache holds open: null at once.
      if (given0.reset === true) this.saveCache();
    }
    let standaloneFresh = false;
    if (this.standalone) {
      const key = `${this.standalone.repo}#${this.standalone.number}`;
      const cached = shared("prs.standaloneCache")?.[key];
      if (cached?.items?.length) {
        this.items = cached.items;
        this.at = cached.at ?? null;
        if (cached.detail) this.details.set(key, cached.detail);
        standaloneFresh = Boolean(cached.detail) && typeof cached.fetchedAt === "number" && Date.now() - cached.fetchedAt < STANDALONE_TTL_MS;
      }
    }
    // A new copy runs no action yet: a lock left by a closed copy goes.
    if (this.run && shared("prs.busy")?.run === this.run) setShared("prs.busy", null);
    if (!this.run && !this.standalone) return;
    if (this.run) {
      cx.timer.every(REFRESH_MS, (cx) => this.refresh(cx));
      cx.timer.every(BUSY_BEAT_MS, () => this.beat());
      // A clean up in the remove-run dialog writes shared "prs.cleaned" ({ run, at }): the list loads again.
      this.cleanedAt = shared("prs.cleaned")?.at ?? null;
      cx.timer.every(1000, (cx) => this.afterClean(cx));
    }
    if (!standaloneFresh) this.refresh(cx);
  }

  // The window goes (a tab switch reopens it). No save here: every change already saved the cache, and a late
  // close of the old panel must not write the old open PR over a reset.
  close() {
    if (this.busy) setShared("prs.busy", null);
  }

  // shared "prs.cache": this run's list, details, open row, and sub-tab (one run only). Written only when it changed.
  saveCache() {
    if (this.standalone) {
      const key = `${this.standalone.repo}#${this.standalone.number}`;
      if (!this.items.length) return;
      const entry = { items: this.items, detail: this.details.get(key) ?? null, at: this.at, fetchedAt: Date.now() };
      const sig = JSON.stringify({ items: entry.items, detail: entry.detail, at: entry.at });
      if (sig === this.cacheKey) return;
      this.cacheKey = sig;
      const prev = shared("prs.standaloneCache") ?? {};
      const next = { ...prev, [key]: entry };
      const keys = Object.keys(next);
      if (keys.length > STANDALONE_CACHE_MAX) {
        keys.sort((a, b) => (next[a]?.fetchedAt ?? 0) - (next[b]?.fetchedAt ?? 0));
        for (const oldKey of keys.slice(0, keys.length - STANDALONE_CACHE_MAX)) delete next[oldKey];
      }
      setShared("prs.standaloneCache", next);
      return;
    }
    if (!this.run) return;
    const c = { run: this.run, at: this.at, items: this.items, local: [...this.local], open: this.open, sub: this.sub, details: [...this.details] };
    const key = JSON.stringify(c);
    if (key === this.cacheKey) return;
    this.cacheKey = key;
    setShared("prs.cache", c);
  }

  // ---------------------------------------------------------------- data

  refresh(cx) {
    if (this.loading || (!this.run && !this.standalone)) return;
    this.loading = true;
    // A refresh tries the diffs and the local files again after a failed load.
    this.patchError = null;
    this.localError = null;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        // Ticket links come from an untracked local file, so no company URL lives in dotfiles.
        const [config, rows] = await Promise.all([readTextFile(`${appHome()}/data/prs/config.json`), this.runRows()]);
        this.config = JSON.parse(config ?? "{}");
        // A row keeps its last pull request until its own call answers.
        const old = new Map(this.items.map((i) => [i.key, i.pr]));
        const empty = !this.items.length;
        const got = new Map(), errors = [];
        const item = (x) => ({ key: x.dir, fr: x, pr: got.has(x.dir) ? got.get(x.dir) : old.get(x.dir) ?? null });
        if (this.open && !rows.some((x) => x.dir === this.open)) this.open = null;
        // With no list yet, each row that has no answer yet is a placeholder row.
        this.pending = empty ? rows.length : 0;
        cx.notify();
        // The list, the git state of each row, and the open pull request load at the same time.
        if (this.open) this.loadDetail(cx, this.open);
        const local = this.localInfo(rows.map(item), (key, info) => {
          this.local.set(key, info);
          cx.notify();
        });
        await Promise.all(rows.map(async (x) => {
          try {
            got.set(x.dir, await twice(() => fetchRunPr(x)));
          } catch (e) {
            errors.push(String(e?.message ?? e));
          }
          // With no list yet: the rows that answered, in list order. With a list: the row changes in its place, and
          // the order changes one time, at the end.
          if (empty) {
            this.items = this.ordered(rows.filter((r) => got.has(r.dir)).map(item));
            this.pending = rows.length - got.size - errors.length;
          } else {
            this.items = this.items.map((i) => (i.key === x.dir ? item(x) : i));
          }
          cx.notify();
        }));
        // A row whose call failed keeps its last pull request.
        this.items = this.ordered(rows.map(item));
        this.pending = 0;
        this.error = errors.length ? `${errors.length} of ${rows.length} rows did not load: ${errors[0]}` : null;
        if (got.size || !rows.length) this.at = new Date().toISOString();
        cx.notify();
        // The open row got another pull request (or its first one): its detail loads for that one.
        const now = this.open ? got.get(this.open) : null;
        if (now && now.url !== old.get(this.open)?.url) this.loadDetail(cx, this.open);
        // The open Files changed tab loads the diffs again when the head commit changed, and the local files always.
        if (this.open && this.sub === "files") {
          this.loadPatches(cx, this.open);
          this.loadLocal(cx, this.open);
        }
        this.local = await local;
      } catch (e) {
        this.error = String(e?.message ?? e);
      } finally {
        await this.writeState();
        this.loading = false;
        this.pending = 0;
        this.saveCache();
        cx.notify();
      }
    });
  }

  // This run's rows. A workspace run gives one row per repo in it; a repo run (or a workspace run with no repo yet)
  // one row.
  async runRows() {
    if (this.standalone) {
      return [{ dir: `${this.standalone.repo}#${this.standalone.number}`, repo: this.standalone.repo, prNumber: this.standalone.number, title: this.standalone.title || `${this.standalone.repo}#${this.standalone.number}` }];
    }
    const r = await exec(forgeBin(), ["runs", "--json"], { timeout: 30_000 });
    if (r.code !== 0) throw new Error((r.stderr || r.stdout).trim() || "forge runs failed");
    const fr = JSON.parse(r.stdout).find((x) => x.dir === this.run);
    if (!fr) throw new Error("This run is not in `forge runs`.");
    return fr.mode === "workspace" && fr.repos?.length
      ? fr.repos.map((rp) => ({ ...fr, dir: `${fr.dir}#${rp.name}`, runDir: fr.dir, repo: rp.remote, branch: rp.branch, worktree: rp.worktree, repoName: rp.name, prNumber: rp.pr ?? null, title: `${fr.title || fr.ticket} · ${rp.name}` }))
      : [{ ...fr, runDir: fr.dir }];
  }

  // The rows in list order: each row with its newest PR (open, merged, or closed) first, most urgent first, then the
  // rows with no PR.
  ordered(items) {
    const withPr = sortPrs(items.filter((i) => i.pr).map((i) => i.pr)).map((pr) => items.find((i) => i.pr === pr));
    return [...withPr, ...items.filter((i) => !i.pr)];
  }

  // For each row: its worktree, how far it is ahead, its branch and the repo's default branch, and its forge state.
  // The rows are read at the same time, and so are the 4 git calls of one row. onRow(key, info) gets each row as
  // soon as it is read. The map that comes back has the rows in the order of items.
  async localInfo(items, onRow) {
    const rows = await Promise.all(items.map(async (item) => {
      const cwd = item.fr?.worktree ?? null;
      if (!cwd) return null;
      const git = async (args) => {
        const r = await exec("git", args, { cwd }).catch(() => null);
        return r?.code === 0 ? r.stdout.trim() : null;
      };
      const [ahead, branch, def, wt] = await Promise.all([
        // Commits on no remote branch: right before the first push (no upstream yet) and after it.
        git(["rev-list", "--count", "HEAD", "--not", "--remotes"]),
        // A run on the default branch commits straight to it, so it has no PR.
        git(["rev-parse", "--abbrev-ref", "HEAD"]),
        git(["symbolic-ref", "--short", "refs/remotes/origin/HEAD"]),
        // Any worktree of the repo lists all its worktrees, so this is the list of the row's repo.
        git(["worktree", "list", "--porcelain"]),
      ]);
      const repoName = (item.pr?.repo ?? item.fr?.repo ?? "").split("/").pop();
      const info = {
        worktrees: wt ? parseWorktrees(wt).map((w) => ({ ...w, repo: repoName })) : [],
        cwd, ahead: ahead === null ? null : Number(ahead), branch, base: def ? def.replace(/^origin\//, "") : "main",
        forge: { dir: item.fr.runDir ?? item.fr.dir, main: item.fr.main, ticket: item.fr.ticket, status: item.fr.status ?? null },
      };
      onRow?.(item.key, info);
      return [item.key, info];
    }));
    return new Map(rows.filter(Boolean));
  }

  // The detail data for one row with a PR: on open, and on each refresh while it is open.
  loadDetail(cx, key) {
    const item = this.items.find((i) => i.key === key);
    if (!item?.pr || this.detailLoading === key) return;
    this.detailLoading = key;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        this.details.set(key, await twice(() => fetchPrDetail(item.pr)));
        if (this.detailError?.key === key) this.detailError = null;
      } catch (e) {
        this.detailError = { key, text: String(e?.message ?? e) };
      } finally {
        if (this.detailLoading === key) this.detailLoading = null;
        this.saveCache();
        cx.notify();
      }
    });
  }

  // The diff of each file for the Files changed tab: when the tab opens, and on each refresh while it is open. A
  // load runs only when the head commit changed. shared "prs.patches" keeps the diffs of one pull request, apart
  // from "prs.cache": diffs are large, and saveCache writes the whole cache on each change.
  loadPatches(cx, key) {
    const pr = this.items.find((i) => i.key === key)?.pr;
    if (!pr || this.patchLoading === key) return;
    const patchCacheKey = `${key}@${pr.headOid ?? ""}`;
    if (this.standalone && STANDALONE_PATCHES.has(patchCacheKey)) {
      setShared("prs.patches", { key, headOid: pr.headOid ?? null, files: STANDALONE_PATCHES.get(patchCacheKey) });
      return;
    }
    const have = shared("prs.patches");
    if (have?.key === key && have.headOid === (pr.headOid ?? null)) return;
    this.patchLoading = key;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        const files = await twice(() => fetchPrPatches(pr));
        if (this.standalone) {
          STANDALONE_PATCHES.set(patchCacheKey, files);
          if (STANDALONE_PATCHES.size > 20) STANDALONE_PATCHES.delete(STANDALONE_PATCHES.keys().next().value);
        }
        // A load that ends after another row opened writes nothing: it would replace that row's diffs.
        if (this.open === key) setShared("prs.patches", { key, headOid: pr.headOid ?? null, files });
        if (this.patchError?.key === key) this.patchError = null;
      } catch (e) {
        this.patchError = { key, text: String(e?.message ?? e) };
      } finally {
        if (this.patchLoading === key) this.patchLoading = null;
        cx.notify();
      }
    });
  }

  // The Local section's data for the open pull request: the files of the row's worktree that are committed but not
  // pushed, or not committed. The base is the merge base of HEAD and origin/<head>, so commits on GitHub that are not
  // pulled yet do not show. Loads when the Files changed tab opens and on each refresh while it is open. It lives on
  // this view only (this.localDiff), not in a shared value. A row with no worktree has no Local section.
  loadLocal(cx, key) {
    const item = this.items.find((i) => i.key === key);
    const pr = item?.pr, cwd = item?.fr?.worktree ?? null;
    if (!pr || !cwd || this.localLoading === key) return;
    this.localLoading = key;
    cx.notify();
    cx.spawn(async (cx) => {
      const git = async (args) => {
        const r = await exec("git", [...GIT_READ, ...args], { cwd, timeout: 30_000 }).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) }));
        if (r.code !== 0) throw new Error((r.stderr || r.stdout || `git exit ${r.code}`).trim().slice(0, 300));
        return r.stdout;
      };
      try {
        const base = (await git(["merge-base", "HEAD", `origin/${pr.head}`])).trim();
        const [numstat, names, status] = await Promise.all([
          git(["diff", base, "--numstat", "-z", "--no-renames"]),
          git(["diff", base, "HEAD", "--name-only", "-z", "--no-renames"]),
          git(["status", "--porcelain=v1", "-z", "--no-renames", "--untracked-files=all"]),
        ]);
        const files = localFiles(numstat, names, status);
        // A new file has no diff in git: its text is the diff, every line added.
        const patches = new Map(await Promise.all(files.slice(0, LOCAL_MAX).map(async (f) => {
          if (f.fresh) {
            const text = await readTextFile(`${cwd}/${f.path}`).catch(() => null);
            if (text !== null && !text.includes("\0")) f.add = lineCount(text);
            return [f.path, { path: f.path, patch: text === null ? null : newFilePatch(text) }];
          }
          if (f.binary) return [f.path, { path: f.path, patch: null }];
          const patch = await git(["diff", base, "--no-ext-diff", "--no-textconv", "--no-color", "--", f.path]).catch(() => null);
          return [f.path, { path: f.path, patch }];
        })));
        // A load that ends after another row opened writes nothing.
        if (this.open === key) this.localDiff = { key, files, patches };
        if (this.localError?.key === key) this.localError = null;
      } catch (e) {
        this.localError = { key, text: String(e?.message ?? e) };
      } finally {
        if (this.localLoading === key) this.localLoading = null;
        cx.notify();
      }
    });
  }

  openRow(cx, key) {
    this.open = key;
    this.sub = "overview";
    this.checksOpen = false;
    this.unfolded = new Set();
    this.saveCache();
    this.loadDetail(cx, key);
    cx.notify();
  }

  // What this copy sees, for debugging without a screenshot.
  async writeState() {
    if (!this.run) return;
    await fs.mkdir(`${appHome()}/data/prs`, { recursive: true }).catch(() => {});
    await fs.writeFile(`${appHome()}/data/prs/last-state.json`, JSON.stringify({
      at: new Date().toISOString(), run: this.run, error: this.error,
      items: this.items.map((i) => ({ run: i.fr?.ticket ?? null, pr: i.pr ? `${i.pr.repo}#${i.pr.number} ${prState(i.pr).label}` : null, forge: this.local.get(i.key)?.forge?.status ?? null })),
    }, null, 2)).catch(() => {});
  }

  // ---------------------------------------------------------------- actions

  // Runs the target's commands (the worktree's space, its tab, its pane; else a new space; else the run's space),
  // then closes the run window like its ×, so cmd-escape reopens it on this tab.
  goTo(target) {
    for (const [name, args] of target.commands) run(name, args);
    const win = shared("forge.window");
    if (win?.id) {
      try {
        closeOverlay(win.id);
      } catch {
        // already closed
      }
    }
    if (win?.run) setShared("forge.lastWindow", { run: win.run, tab: win.tab ?? "pr" });
    setShared("forge.window", null);
    setShared("forge.closed", (shared("forge.closed") ?? 0) + 1);
  }

  // Open a link from PR data in the browser: https only (a check's link comes from the CI workflow).
  openUrl(url) {
    if (!/^https:\/\//i.test(String(url ?? ""))) return;
    exec(host().platform === "linux" ? "xdg-open" : "open", [url]);
  }

  // A running task writes `at` again, so the forge window can tell a live lock from one left by a cancelled task.
  beat() {
    if (!this.busy) return;
    setShared("prs.busy", { run: this.run, label: this.busy, at: Date.now() });
  }

  // One action at a time. shared "prs.busy" = { run, label, at } while it runs: the window's tabs lock, because a tab
  // switch closes this copy, and herdr cancels a closed copy's unfinished task.
  task(cx, label, work) {
    if (this.busy) return;
    this.busy = label;
    setShared("prs.busy", { run: this.run, label, at: Date.now() });
    cx.notify();
    cx.spawn(async (cx) => {
      let res;
      try {
        res = await work();
      } catch (e) {
        res = { ok: false, body: String(e?.message ?? e) };
      }
      this.busy = null;
      setShared("prs.busy", null);
      this.saveCache();
      notify({ title: label.replace(/^./, (c) => c.toUpperCase()), body: String(res.body ?? "").slice(0, 300) || "Done.", level: res.ok ? "success" : "error" });
      this.refresh(cx);
    });
  }

  // The Add button: the add row opens at the end of the list, empty, with the cursor in it.
  openAdd(cx) {
    if (this.addOpen) return;
    this.addOpen = true;
    this.addError = null;
    this.form.set_value("");
    cx.notify();
    this.form.focus();
  }

  // The Clean up link: the remove-run dialog in its clean mode. It shows what `forge pr clean` deletes and keeps,
  // and asks first.
  openClean() {
    if (!this.run) return;
    openOverlay({ mod: "remove-run", kind: "dialog", width: 560, height: 480, props: { dir: this.run, mode: "clean" } });
  }

  // After a clean up of this run in the remove-run dialog: the list loads again.
  afterClean(cx) {
    const c = shared("prs.cleaned");
    if (!c || c.run !== this.run || c.at === this.cleanedAt) return;
    this.cleanedAt = c.at;
    this.refresh(cx);
  }

  // The Cancel button: the row closes and the typed text goes. No command runs. Not while an action runs.
  cancelAdd(cx) {
    if (this.busy) return;
    this.addOpen = false;
    this.addError = null;
    this.form.set_value("");
    cx.notify();
  }

  // Send the typed URLs to `forge pr add`: the run gets the pull request, with the worktree of its branch. On
  // success the row closes and the list loads again. On a refusal the row and the typed text stay, with the reason.
  saveAdd(cx) {
    if (this.busy) return;
    const { urls, bad } = prUrlLines(this.form.value());
    if (bad.length || !urls.length) {
      this.addError = bad.length ? `Not the URL of a pull request: ${bad[0]}` : "Type the URL of a pull request.";
      cx.notify();
      return;
    }
    const sent = this.form.value();
    this.addError = null;
    this.task(cx, "add pull request", async () => {
      const r = await exec(forgeBin(), addPrArgs(this.run, urls), { timeout: 180_000 }).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) }));
      if (r.code !== 0) {
        this.addError = (r.stderr || r.stdout || "").trim() || "forge pr add failed";
        return { ok: false, body: this.addError };
      }
      // Close the row only when the user has not typed since the add began.
      if (this.form.value() === sent) {
        this.addOpen = false;
        this.form.set_value("");
      }
      return { ok: true, body: (r.stdout || "").trim().split("\n").pop() };
    });
  }

  // ---------------------------------------------------------------- view

  render(cx) {
    const t = theme();
    const item = this.open && this.items.find((i) => i.key === this.open);
    const body = item
      ? this.detail(t, item)
      : this.standalone
        ? v_flex().size_full().min_h(0).p(16).gap(10)
            .child(div().text_size(15).font_semibold().child(this.standalone.title || `${this.standalone.repo} #${this.standalone.number}`))
            .when(Boolean(this.error), (e) => e.child(div().text_size(12).text_color(t.blocked).child(this.error)))
            .when(!this.error, (e) => e.child(shimmer(t, 280, 12)).child(shimmer(t, null, 48)).child(shimmer(t, 220, 12)))
        : this.list(t);
    return v_flex().id("prs").size_full().min_h(0).bg(t.background).text_color(t.foreground).text_size(13).overflow_hidden()
      // In a run window, a press that reaches the window drags it: stop presses here, so the window stays where it is.
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(body);
  }

  color(t, kind) {
    return kind === "bad" ? t.blocked : kind === "good" ? t.done : kind === "wait" ? t.working : kind === "merged" ? t.ansi5 ?? t.accent : t.muted;
  }

  stepIcon(t, status) {
    const c = status === "done" || status === "passed" ? t.done : status === "failed" ? t.blocked : status === "running" ? t.working : t.dim;
    const ch = status === "done" || status === "passed" ? "circle-check" : status === "failed" ? "circle-x" : status === "running" ? "spinner" : status === "skipped" ? "circle-slash" : "circle";
    return div().w(18).h(18).flex_none().flex().items_center().justify_center().text_color(c).child(ico(ch, 14).when(status === "running", (e) => e.spin(900)));
  }

  // A dim button is off: half faded, and it takes no click.
  button(t, id, label, f, primary = false, dim = false) {
    return div().id(id).h(26).px(10).flex().items_center().rounded(6).text_size(12).cursor_pointer()
      .bg(primary ? t.solid : t.raised).text_color(primary ? t.solid_foreground : t.foreground).hover((s) => s.bg(primary ? t.solid : t.hover))
      .on_click((_e, cx) => f(cx)).child(label)
      .when(dim, (e) => e.opacity(0.5).disabled(true));
  }

  // A header link, the look of the detail header: muted text, then an icon; the text color on hover.
  link(t, id, label, icon, tip, f) {
    return h_flex().id(id).gap(4).items_center().text_size(12).text_color(t.muted).cursor_pointer().hover((s) => s.text_color(t.foreground))
      .tooltip(tip).on_click((_e, cx) => f(cx)).child(label).child(ico(icon, 12));
  }

  list(t) {
    const first = this.loading && !this.items.length && !this.error;
    const many = this.items.length + this.pending > 1;
    // Only a workspace run takes a pull request that exists already (`forge pr add` refuses a repo run).
    const canAdd = this.items.some((i) => i.fr?.mode === "workspace");
    // A workspace run with a merged pull request can delete the worktrees of its merged pull requests.
    const canClean = canAdd && this.items.some((i) => i.pr?.state === "MERGED");
    return v_flex().size_full().min_h(0)
      .child(h_flex().h(44).flex_none().px(12).gap(6).items_center().border_b(1).border_color(t.border)
        .child(div().font_semibold().child("Pull requests"))
        .child(div().px(6).rounded(5).bg(t.raised).text_size(11).text_color(t.muted).child(String(this.items.filter((i) => i.pr).length)))
        .child(div().flex_1())
        // The links look like the links of the detail header: text, then an icon.
        .child(h_flex().gap(12).items_center()
          .when(canClean, (e) => e.child(this.link(t, "prs-clean", "Clean up", "git-merge", "Delete the worktrees of the merged pull requests (asks first)", () => this.openClean())))
          .when(canAdd, (e) => e.child(this.link(t, "prs-add", "Add", "plus", "Add a pull request that exists already", (cx) => this.openAdd(cx))))
          .child(h_flex().id("prs-refresh").gap(4).items_center().text_size(12).text_color(t.muted)
            .tooltip(this.loading ? "Loading…" : this.at ? `Updated ${ago(this.at)}` : "Refresh")
            .when(!this.loading, (x) => x.cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click((_e, cx) => this.refresh(cx)))
            .child("Refresh").child(ico(this.loading ? "spinner" : "refresh-cw", 12).when(this.loading, (e) => e.spin(900))))))
      .when(Boolean(this.error), (e) => e.child(div().px(14).py(6).text_size(11).text_color(t.blocked).child(this.error)))
      .child(v_flex().id("prs-list").flex_1().min_h(0).overflow_y_scrollbar()
        .children(this.items.map((i) => this.row(t, i, many)))
        // Before the rows are known: 3 placeholder rows. After that: one for each row that has no answer yet.
        .children(Array.from({ length: first ? 3 : this.pending }, (_, i) => v_flex().id(`prs-skel-${i}`).gap(6).px(14).py(10).border_b(1).border_color(t.border)
          .child(shimmer(t, 260, 13)).child(shimmer(t, 180, 10))))
        .when(!this.items.length && !this.loading && !this.error, (e) => e.child(div().p(12).text_color(t.dim).child("This run has no branch for a PR yet.")))
        .when(this.addOpen && canAdd, (e) => e.child(this.addRow(t))));
  }

  // The add row: the last row of the list. The text box, Save and Cancel, and the reason of a refusal under them.
  addRow(t) {
    const off = Boolean(this.busy);
    return v_flex().id("prs-add-row").gap(6).px(14).py(8).border_b(1).border_color(t.border)
      .child(h_flex().gap(8).items_start()
        .child(div().flex_1().min_w(0).px(10).py(8).rounded(6).border_1().border_color(t.input).bg(t.background).child(Textarea.new(this.form).text_size(12)))
        .child(this.button(t, "prs-add-save", "Save", (cx) => this.saveAdd(cx), true, off))
        .child(this.button(t, "prs-add-cancel", "Cancel", (cx) => this.cancelAdd(cx), false, off)))
      .when(Boolean(this.addError), (e) => e.child(div().text_size(11).text_color(t.blocked).child(this.addError)));
  }

  // One list row, GitHub style: the state icon, the title and labels, then `#number · head → base · author opened
  // X ago · review · checks n/m`, and the comment count on the right. many: show the repo name (a workspace run).
  // A long branch is cut alone, so the author still shows; its tooltip has the full text.
  row(t, item, many) {
    const { pr, fr } = item, l = this.local.get(item.key);
    const line = h_flex().id(`row-${item.key}`).gap(10).px(14).py(9).items_start().border_b(1).border_color(t.border).cursor_pointer()
      .hover((st) => st.bg(t.hover)).on_click((_e, cx) => this.openRow(cx, item.key));
    if (!pr) {
      return line
        .child(div().w(16).h(18).flex_none().flex().items_center().text_color(t.dim).child(ico("circle", 14)))
        .child(v_flex().flex_1().min_w(0).gap(3)
          .child(div().font_semibold().truncate().child(fr.title || fr.ticket))
          .child(div().text_size(11.5).text_color(t.dim).truncate()
            .child(`No PR yet · ${fr.repo?.split("/")[1] ?? "local repo"} · ${fr.branch ?? "?"}${l?.ahead ? ` · ${l.ahead} not pushed` : ""}`)));
    }
    const icon = stateIcon(pr);
    const meta = metaLine(pr, many);
    const ci = pr.ci.total ? `${pr.ci.passed}/${pr.ci.total}` : "";
    const ciIcon = pr.ci.status === "failed" ? "circle-x" : pr.ci.status === "running" ? "spinner" : "circle-check";
    const ciColor = pr.ci.status === "failed" ? t.blocked : pr.ci.status === "running" ? t.working : t.done;
    return line
      .child(div().w(16).h(18).flex_none().flex().items_center().text_color(this.color(t, icon.kind)).tooltip(icon.label).child(ico(icon.icon, 14)))
      .child(v_flex().flex_1().min_w(0).gap(3)
        .child(h_flex().gap(6).items_center().min_w(0)
          .child(div().font_semibold().truncate().child(pr.title))
          .children(pr.labels.map((lb, i) => this.label(t, `lb-${item.key}-${i}`, lb))))
        .child(h_flex().gap(4).items_center().min_w(0).text_size(11.5).text_color(t.dim)
          .child(div().flex_none().child(meta.lead))
          .when(Boolean(meta.branch), (e) => e.child(div().flex_none().child("·")).child(div().max_w(260).min_w(0).truncate().tooltip(meta.branch).child(meta.branch)))
          .child(div().flex_none().child("·"))
          .child(div().min_w(0).truncate().child(meta.tail))
          .when(Boolean(ci), (e) => e.child(h_flex().flex_none().gap(3).items_center().text_color(ciColor).child("·").child(ico(ciIcon, 12).when(pr.ci.status === "running", (e) => e.spin(900))).child(ci)))))
      .when(pr.comments > 0, (e) => e.child(h_flex().flex_none().gap(4).items_center().text_size(11.5).text_color(t.muted).child(ico("message-square", 12)).child(String(pr.comments))));
  }

  label(t, id, lb) {
    const c = /^[0-9a-f]{6}$/i.test(lb.color ?? "") ? `#${lb.color}` : t.muted;
    return div().id(id).flex_none().px(7).h(18).flex().items_center().rounded(9).text_size(10.5)
      .border_1().border_color(alpha(c, 0.6)).bg(alpha(c, 0.18)).text_color(t.foreground).child(lb.name);
  }

  subTab(t, key, label, count) {
    const on = this.sub === key;
    return h_flex().id(`prs-sub-${key}`).h(34).px(10).gap(6).items_center().text_size(12.5).border_b(2)
      .border_color(on ? t.accent : t.background).text_color(on ? t.foreground : t.muted)
      .when(!on, (e) => e.cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click((_e, cx) => { this.sub = key; this.saveCache(); if (key === "files") { this.loadPatches(cx, this.open); this.loadLocal(cx, this.open); } cx.notify(); }))
      .child(label)
      .when(count != null, (e) => e.child(div().px(6).rounded(9).bg(t.raised).text_size(11).text_color(t.muted).child(String(count))));
  }

  detail(t, item) {
    const { pr, fr } = item, l = this.local.get(item.key);
    const d = this.details.get(item.key) ?? null;
    const ticket = pr?.ticket ?? (fr?.ticket && !fr.ticket.startsWith("local-") ? fr.ticket : null);
    const ticketUrl = ticket && this.config.ticketUrl ? this.config.ticketUrl.replace("{key}", ticket) : null;
    const onBase = Boolean(l?.branch) && l.branch === l.base;
    const icon = pr ? stateIcon(pr) : null;
    const counts = d ? annotationCounts(d.files, d.annotations ?? []) : { failure: 0, warning: 0 };
    const head = v_flex().flex_none().gap(4).px(14).pt(12).pb(8)
      .child(div().text_size(15).font_semibold().child(pr?.title ?? (fr.title || fr.ticket)))
      .child(h_flex().gap(8).items_center().min_w(0).text_size(11.5).text_color(t.dim)
        .when(Boolean(icon), (e) => e.child(h_flex().flex_none().gap(4).items_center().text_color(this.color(t, icon.kind)).child(ico(icon.icon, 12)).child(icon.label)))
        .when(counts.failure > 0, (e) => e.child(h_flex().flex_none().gap(4).items_center().text_color(this.levelColor(t, "failure")).child(ico("circle-x", 12)).child(String(counts.failure))))
        .when(counts.warning > 0, (e) => e.child(h_flex().flex_none().gap(4).items_center().text_color(this.levelColor(t, "warning")).child(ico("circle-alert", 12)).child(String(counts.warning))))
        .child(div().truncate().child(pr ? `${pr.repo} #${pr.number}${pr.author ? ` · ${pr.author}` : ""} · ${pr.head} → ${pr.base}` : `${fr.repo ?? "no GitHub remote"} · ${fr.branch ?? "?"}`))
        .when(Boolean(ticket), (e) => e.child(div().flex_none().child("·")).child(div().id("prs-ticket").flex_none()
          .text_color(ticketUrl ? t.accent : t.muted).when(Boolean(ticketUrl), (x) => x.cursor_pointer().on_click(() => this.openUrl(ticketUrl))).child(ticket)))
        .when(pr?.state === "OPEN" && pr.mergeable === "CONFLICTING", (e) => e.child(div().flex_none().text_color(t.blocked).child("· Merge conflict"))));
    const body = v_flex().id("prs-detail").flex_1().min_h(0).overflow_y_scrollbar().p(14).gap(8);
    if (!pr) {
      body.when(onBase, (e) => e.child(div().text_size(12).text_color(t.muted).child(l.ahead
        ? `On ${l.base}: commits go straight to ${l.base}, so there is no PR. ${l.ahead} not pushed yet.`
        : `On ${l.base}: commits go straight to ${l.base}, so there is no PR. Everything is pushed.`)));
      // Progress shows only before a PR: the push and the draft PR to come. Forge does both when a round ends.
      // With a PR, the Overview tells its story.
      this.steps(t, body, fr?.repo && !onBase ? timeline(null, Date.now(), { ahead: l?.ahead ?? null, base: l?.base ?? "main" }) : []);
    } else if (this.sub === "commits") this.commits(t, body, pr, d, item.key);
    else if (this.sub === "files") this.files(t, body, pr, d, item.key);
    else this.overviewTab(t, body, pr, d, item.key);
    let spaceList = [];
    try {
      spaceList = spaces();
    } catch {
      // a failing call hides the Space link
    }
    let paneList = [];
    try {
      paneList = panes();
    } catch {
      // a failing call hides the worktree target
    }
    const target = goTarget(shared("forge.runs"), spaceList, this.run, worktreeList(l, fr, pr?.repo ?? fr?.repo ?? null), pr?.repo ?? null, pr?.head ?? null, paneList, pr ? null : (fr?.worktree ? { path: fr.worktree, branch: fr.branch ?? null } : null));
    const refreshBtn = h_flex().id("prs-detail-refresh").gap(4).items_center().text_size(12).text_color(t.muted)
      .tooltip(this.loading ? "Loading…" : this.at ? `Updated ${ago(this.at)}` : "Refresh")
      .when(!this.loading, (x) => x.cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click((_e, cx) => this.refresh(cx)))
      .child("Refresh").child(ico(this.loading ? "spinner" : "refresh-cw", 12).when(this.loading, (e) => e.spin(900)));
    return v_flex().size_full().min_h(0)
      .when(!this.standalone, (el) => el.child(h_flex().h(40).flex_none().px(12).items_center().justify_between().border_b(1).border_color(t.border)
        .child(h_flex().id("prs-back").gap(2).items_center().text_size(12).text_color(t.muted).cursor_pointer().hover((s) => s.text_color(t.foreground))
          .on_click((_e, cx) => { this.open = null; this.saveCache(); cx.notify(); }).child(ico("chevron-left", 13)).child("List"))
        .child(h_flex().gap(12).items_center()
          .when(Boolean(target), (e) => e.child(h_flex().id("prs-space").gap(4).items_center().text_size(12).text_color(t.muted).cursor_pointer().tooltip(target.tooltip).on_click(() => this.goTo(target)).child("Space").child(ico("layers", 12))))
          .when(Boolean(pr), (e) => e.child(h_flex().id("prs-gh").gap(4).items_center().text_size(12).text_color(t.muted).cursor_pointer().on_click(() => this.openUrl(pr.url)).child("GitHub").child(ico("external-link", 12))))
          .child(refreshBtn))))
      .child(head)
      .when(Boolean(pr), (e) => e.child(h_flex().flex_none().px(10).gap(2).items_center().border_b(1).border_color(t.border)
        .child(this.subTab(t, "overview", "Overview", null))
        .child(this.subTab(t, "commits", "Commits", d ? d.commitCount : null))
        .child(this.subTab(t, "files", "Files changed", d ? d.fileCount : pr.changedFiles))
        .when(Boolean(this.standalone), (r) => r.child(div().flex_1()).child(refreshBtn))))
      .child(body)
      // The foot shows only while an action of this tab runs, for example an Add that began in the list.
      .when(Boolean(this.busy), (e) => e.child(h_flex().h(32).flex_none().px(12).items_center().border_t(1).border_color(t.border)
        .child(div().flex_1().text_size(11.5).text_color(t.working).child(`${this.busy}…`))));
  }

  // The box (Checks, Comments, Approvals, each with a bar, like GitHub's merge box). A click on its Checks part
  // shows every check: failed first, with its run time and a "Required" badge; a click opens the check. Then the
  // activity list.
  overviewTab(t, body, pr, d, key) {
    if (!d && this.detailLoading === key) {
      body.child(h_flex().rounded(8).border_1().border_color(t.border)
          .children([0, 1, 2].map((i) => v_flex().id(`ov-skel-${i}`).flex_1().gap(8).p(10).child(shimmer(t, 110, 12)).child(shimmer(t, null, 4)))))
        .children([0, 1, 2].map((i) => h_flex().id(`chk-skel-${i}`).gap(8).items_center().child(shimmer(t, 18, 18)).child(shimmer(t, 220, 12))));
      return;
    }
    const o = overview(pr, d);
    body.child(h_flex().rounded(8).border_1().border_color(t.border).overflow_hidden()
      .child(this.part(t, "ov-checks", o.checks, false, this.checksOpen))
      .child(this.part(t, "ov-comments", o.comments, true))
      .child(this.part(t, "ov-approvals", o.approvals, true)));
    if (!d && this.detailError?.key === key) body.child(div().text_size(11).text_color(t.blocked).child(`Could not load the details: ${this.detailError.text}`));
    const checks = sortChecks(d?.checks ?? pr.checks);
    body.when(this.checksOpen, (e) => e.child(div().text_size(11.5).text_color(t.dim).child(`${checks.length} check${checks.length === 1 ? "" : "s"}`))
      .children(checks.map((c, i) => h_flex().id(`chk-${i}`).gap(8).items_center().py(2).rounded(4)
        .when(Boolean(c.url), (r) => r.cursor_pointer().hover((s) => s.bg(t.hover)).on_click(() => this.openUrl(c.url)))
        .child(this.stepIcon(t, c.status))
        .child(div().flex_none().text_size(12.5).child(c.name))
        .child(div().flex_1().min_w(0).truncate().text_size(11.5).text_color(t.dim).child(checkLine(c)))
        .when(c.required === true, (r) => r.child(div().flex_none().px(7).h(18).flex().items_center().rounded(9).border_1().border_color(t.border)
          .text_size(10.5).text_color(t.muted).child("Required"))))));
    if (d) this.activityList(t, body, pr, d);
  }

  // One part of the Overview box: its title, a line in its color, and a bar of one segment per unit. open (true
  // or false) is only for the Checks part: it gets a chevron, and a click opens or closes the checks list.
  part(t, id, p, divider, open = null) {
    return v_flex().id(id).flex_1().min_w(0).gap(8).p(10).when(divider, (e) => e.border_l(1).border_color(t.border))
      .when(open !== null, (e) => e.cursor_pointer().hover((s) => s.bg(t.hover)).on_click((_e, cx) => { this.checksOpen = !this.checksOpen; cx.notify(); }))
      .child(h_flex().gap(6).items_center().min_w(0)
        .when(open !== null, (e) => e.child(div().flex_none().flex().items_center().text_color(t.dim).child(ico(open ? "chevron-down" : "chevron-right", 12))))
        .child(div().flex_none().text_size(12.5).font_semibold().child(p.title))
        .child(div().truncate().text_size(11.5).text_color(this.color(t, p.kind)).child(p.sub)))
      .child(h_flex().h(4).w_full().gap(1).rounded(2).overflow_hidden()
        .children(p.bar.map((k) => div().h_full().flex_1().bg(k === "idle" ? t.raised : this.color(t, k)))));
  }

  // A click handler that opens or closes one fold of the activity list (a resolved thread, a group's older commits).
  fold(key) {
    return (_e, cx) => {
      if (this.unfolded.has(key)) this.unfolded.delete(key);
      else this.unfolded.add(key);
      cx.notify();
    };
  }

  // The activity list under the box: comments, reviews, code threads, and commits on one rail, newest first.
  // Read only: to answer or resolve, use GitHub.
  activityList(t, body, pr, d) {
    const who = (x) => h_flex().gap(6).items_center().min_w(0).text_size(11.5)
      .child(div().flex_none().font_semibold().child(x.author))
      .when(Boolean(x.bot), (e) => e.child(div().flex_none().px(5).rounded(8).border_1().border_color(t.border).text_size(10).text_color(t.muted).child("bot")))
      .child(div().flex_none().text_color(t.dim).child(x.at ? `· ${ago(x.at)}` : ""));
    const badge = (text, color) => div().flex_none().px(7).rounded(9).text_size(10.5).bg(alpha(color, 0.16)).text_color(color).child(text);
    const card = (id) => v_flex().id(id).min_w(0).rounded(8).border_1().border_color(t.border).bg(t.surface).overflow_hidden();
    // A link in a comment opens through openUrl (https only): anyone who can comment on the PR writes this text.
    const md = (id, text) => div().min_w(0).text_size(12).child(TextView.markdown(id, text).on_link_click((url) => this.openUrl(url)));
    // A comment body: markdown, and each <details> block as a line with an arrow that opens on a click (as on
    // GitHub). A block the author marked open starts open.
    const bodyView = (id, list) => v_flex().gap(6).min_w(0).children(list.map((p, k) => {
      if (p.kind === "md") return md(`${id}-${k}`, p.text);
      const key = `dt:${id}-${k}:${p.summary}`;
      const shown = p.open ? !this.unfolded.has(key) : this.unfolded.has(key);
      return v_flex().gap(4).min_w(0)
        .child(h_flex().id(`${id}-${k}-sum`).gap(6).items_center().min_w(0).text_size(12).cursor_pointer()
          .hover((s) => s.bg(t.hover)).on_click(this.fold(key))
          .child(div().flex_none().flex().items_center().text_color(t.dim).child(ico(shown ? "chevron-down" : "chevron-right", 12)))
          .child(div().min_w(0).truncate().font_semibold().child(p.summary)))
        .when(shown, (e) => e.child(div().pl(18).min_w(0).child(bodyView(`${id}-${k}`, p.parts))));
    }));
    const hunkLine = (h) => h_flex().gap(8).px(10).h(18).text_size(11.5)
      .when(h.sign === "+", (e) => e.bg(alpha(t.done, 0.12))).when(h.sign === "-", (e) => e.bg(alpha(t.blocked, 0.12)))
      .child(div().w(36).flex_none().text_color(t.dim).child(String(h.n)))
      .child(div().w(8).flex_none().text_color(h.sign === "+" ? t.done : h.sign === "-" ? t.blocked : t.dim).child(h.sign))
      .child(div().flex_1().min_w(0).truncate().child(h.text));
    const commitLine = (c) => h_flex().gap(8).items_center().min_w(0).h(18).text_size(12)
      .child(div().min_w(0).truncate().child(c.title))
      .child(div().flex_none().text_size(11).text_color(t.dim).child(c.at ? `· ${ago(c.at)}` : ""))
      .child(div().flex_1())
      .child(div().flex_none().text_size(11).text_color(t.dim).child(c.oid.slice(0, 7)));
    const items = activity(pr, d);
    const rows = items.map((it, i) => {
      const id = `act-${i}`;
      let icon = "message-square", color = t.muted, content;
      if (it.kind === "comment" || it.kind === "review") {
        const word = it.kind === "review" && it.state === "APPROVED" ? "Approved" : it.kind === "review" && it.state === "CHANGES_REQUESTED" ? "Changes requested" : null;
        if (word === "Approved") { icon = "circle-check"; color = t.done; }
        if (word === "Changes requested") { icon = "circle-alert"; color = t.blocked; }
        content = card(`${id}-card`)
          .child(h_flex().px(10).py(6).gap(6).items_center().min_w(0).child(who(it)).child(div().flex_1())
            .when(Boolean(word), (e) => e.child(badge(word, color))))
          .when(Boolean(it.body), (e) => e.child(div().px(10).py(8).border_t(1).border_color(t.border).child(bodyView(`${id}-md`, bodyParts(it.body)))));
      } else if (it.kind === "thread") {
        const key = `th:${it.path}:${it.lines}:${it.at}`;
        const closed = it.resolved && !this.unfolded.has(key);
        icon = "file-text";
        color = it.resolved ? t.muted : t.blocked;
        content = card(`${id}-card`)
          .child(h_flex().id(`${id}-head`).px(10).py(6).gap(6).items_center().min_w(0).text_size(11.5)
            .when(it.resolved, (e) => e.cursor_pointer().hover((s) => s.bg(t.hover)).on_click(this.fold(key))
              .child(div().flex_none().flex().items_center().text_color(t.dim).child(ico(closed ? "chevron-right" : "chevron-down", 12))))
            .child(div().min_w(0).truncate().text_color(t.muted).child(it.path))
            .child(div().flex_none().text_color(t.dim).child(it.lines))
            .child(div().flex_1())
            .child(badge(it.resolved ? "resolved" : "unresolved", it.resolved ? t.muted : t.blocked)))
          .when(!closed && it.hunk.length > 0, (e) => e.child(v_flex().py(4).border_t(1).border_color(t.border).children(it.hunk.map(hunkLine))))
          .when(!closed, (e) => e.children(it.comments.map((c, j) => v_flex().gap(4).px(10).py(8).border_t(1).border_color(t.border)
            .child(who(c)).child(bodyView(`${id}-md-${j}`, bodyParts(c.body))))));
      } else if (it.kind === "commits") {
        const [newest, ...rest] = it.commits;
        const key = `cm:${newest.oid}`;
        const shown = this.unfolded.has(key);
        icon = "circle-dot";
        content = v_flex().gap(2).min_w(0)
          .child(commitLine(newest))
          .when(rest.length > 0, (e) => e.child(div().id(`${id}-more`).text_size(11.5).text_color(t.muted).cursor_pointer()
            .hover((s) => s.text_color(t.foreground)).on_click(this.fold(key))
            .child(shown ? `Hide ${rest.length} older commit${rest.length === 1 ? "" : "s"}` : `${rest.length} more commit${rest.length === 1 ? "" : "s"}`)))
          .when(shown, (e) => e.children(rest.map(commitLine)));
      } else {
        icon = "git-pull-request";
        color = t.done;
        content = h_flex().gap(6).items_center().h(18).text_size(11.5)
          .child(div().flex_none().font_semibold().child(it.author))
          .child(div().flex_none().text_color(t.dim).child(`opened the pull request${it.at ? ` · ${ago(it.at)}` : ""}`));
      }
      // The rail: the entry's icon, then a line down to the next entry.
      return h_flex().id(id).items_stretch().gap(10).min_w(0)
        .child(v_flex().w(18).flex_none().items_center()
          .child(div().w(18).h(18).flex_none().flex().items_center().justify_center().rounded_full().bg(alpha(color, 0.18)).text_color(color).child(ico(icon, 11)))
          .when(i < items.length - 1, (e) => e.child(div().w(1).flex_1().bg(t.border))))
        .child(div().flex_1().min_w(0).pb(12).child(content));
    });
    body.child(v_flex().id("prs-activity").pt(6).children(rows));
  }

  // The Commits and Files tabs before their data: five shimmer rows, or the error.
  pending(t, body, key) {
    if (this.detailLoading !== key && this.detailError?.key === key) {
      body.child(div().text_size(11.5).text_color(t.blocked).child(`Could not load the details: ${this.detailError.text}`));
      return;
    }
    body.children([0, 1, 2, 3, 4].map((i) => v_flex().id(`row-skel-${i}`).gap(6).py(4).child(shimmer(t, 260, 12)).child(shimmer(t, 150, 10))));
  }

  commits(t, body, pr, d, key) {
    if (!d) return this.pending(t, body, key);
    if (!d.commits.length) {
      body.child(div().text_color(t.dim).child("No commits."));
      return;
    }
    body.children(d.commits.map((c, i) => v_flex().id(`cm-${i}`).gap(2).py(6).px(4).rounded(4).border_b(1).border_color(t.border).cursor_pointer()
      .hover((s) => s.bg(t.hover)).on_click(() => this.openUrl(`${pr.url}/commits/${c.oid}`))
      .child(div().text_size(12.5).truncate().child(c.title))
      .child(div().text_size(11).text_color(t.dim).child(`${c.author}${c.at ? ` · ${ago(c.at)}` : ""} · ${c.oid.slice(0, 7)}`))))
      .when(d.commitCount > d.commits.length, (e) => e.child(div().text_size(11).text_color(t.dim).child(`Showing ${d.commits.length} of ${d.commitCount}. The rest are on GitHub.`)));
  }

  // Each file of the pull request: its row (a click opens or closes its diff), then, when open, its diff with each
  // check annotation under its line. A file starts open as autoOpen says; a click flips that (fold key "df:<path>").
  files(t, body, pr, d, key) {
    // The Local section comes first, and shows before the GitHub data loads.
    this.localSection(t, body, pr, key);
    if (!d) return this.pending(t, body, key);
    // A cache from before annotations existed has no `annotations`.
    const anns = d.annotations ?? [];
    const { groups, shown } = annotationGroups(d.files, anns);
    const have = shared("prs.patches");
    const memFiles = this.standalone ? STANDALONE_PATCHES.get(`${key}@${pr.headOid ?? ""}`) : null;
    const rawFiles = have?.key === key ? have.files : memFiles;
    const patches = rawFiles ? new Map(rawFiles.map((f) => [f.path, f])) : null;
    const failed = !patches && this.patchLoading !== key && this.patchError?.key === key ? this.patchError.text : null;
    body.child(h_flex().gap(8).text_size(11.5)
        .child(div().text_color(t.dim).child(`${d.fileCount} file${d.fileCount === 1 ? "" : "s"}`))
        .child(div().text_color(t.done).child(`+${pr.additions}`)).child(div().text_color(t.blocked).child(`−${pr.deletions}`))
        .when(shown.length > 0, (e) => e.child(div().text_color(t.dim).child(`${shown.length} annotation${shown.length === 1 ? "" : "s"}`))))
      .when(Boolean(failed), (e) => e.child(div().text_size(11).text_color(t.blocked).child(`Could not load the diffs: ${failed}`)))
      .children(d.files.map((f, i) => {
        const list = groups.get(f.path) ?? [];
        const fold = `df:${f.path}`;
        const open = autoOpen(pr, f.path, groups) !== this.unfolded.has(fold);
        return v_flex().id(`file-${i}`).min_w(0)
          .child(h_flex().id(`file-${i}-head`).gap(6).py(2).items_center().rounded(4).text_size(11.5).cursor_pointer()
            .hover((s) => s.bg(t.hover)).on_click(this.fold(fold))
            .child(div().flex_none().flex().items_center().text_color(t.dim).child(ico(open ? "chevron-down" : "chevron-right", 12)))
            .child(div().flex_1().min_w(0).truncate().text_color(t.muted).child(f.path))
            .when(list.length > 0, (e) => e.child(div().flex_none().text_color(this.levelColor(t, worstLevel(list))).child(String(list.length))))
            .child(div().text_color(t.done).child(`+${f.additions}`)).child(div().text_color(t.blocked).child(`−${f.deletions}`)))
          .when(open, (e) => e.child(this.fileDiff(t, `file-${i}`, pr, patches, f.path, list, Boolean(failed))));
      }))
      .when(d.fileCount > d.files.length, (e) => e.child(div().text_size(11).text_color(t.dim).child(`Showing ${d.files.length} of ${d.fileCount}. The rest are on GitHub.`)));
  }

  // The Local section, on top of the Files changed tab: the files of the row's worktree that are committed but not
  // pushed, or not committed. Hidden with no worktree, before the first load, and with no local files. Each row
  // opens or closes its diff (fold key "lf:<path>"); the files start open as localAutoOpen says.
  localSection(t, body, pr, key) {
    const failed = this.localLoading !== key && this.localError?.key === key ? this.localError.text : null;
    if (failed) {
      body.child(div().text_size(11).text_color(t.blocked).child(`Could not read local changes: ${failed}`));
      return;
    }
    const have = this.localDiff?.key === key ? this.localDiff : null;
    if (!have?.files.length) return;
    const add = have.files.reduce((n, f) => n + f.add, 0), del = have.files.reduce((n, f) => n + f.del, 0);
    const start = localAutoOpen(have.files), shown = have.files.slice(0, LOCAL_MAX);
    body.child(v_flex().id("prs-local").min_w(0).gap(2).pb(8).border_b(1).border_color(t.border)
      .child(h_flex().gap(8).text_size(11.5)
        .child(div().font_semibold().child("Local"))
        .child(div().text_color(t.dim).child(`· ${have.files.length} file${have.files.length === 1 ? "" : "s"}`))
        .child(div().text_color(t.done).child(`+${add}`)).child(div().text_color(t.blocked).child(`−${del}`))
        .child(div().text_color(t.dim).child("· not on GitHub")))
      .children(shown.map((f, i) => {
        const fold = `lf:${f.path}`;
        const open = start !== this.unfolded.has(fold);
        return v_flex().id(`local-${i}`).min_w(0)
          .child(h_flex().id(`local-${i}-head`).gap(6).py(2).items_center().rounded(4).text_size(11.5).cursor_pointer()
            .hover((s) => s.bg(t.hover)).on_click(this.fold(fold))
            .child(div().flex_none().flex().items_center().text_color(t.dim).child(ico(open ? "chevron-down" : "chevron-right", 12)))
            .child(div().flex_1().min_w(0).truncate().text_color(t.muted).child(f.path))
            .children(localBadges(f).map((b) => div().flex_none().px(6).rounded(9).border_1().border_color(t.border).text_size(10.5).text_color(t.muted).child(b)))
            .child(div().text_color(t.done).child(`+${f.add}`)).child(div().text_color(t.blocked).child(`−${f.del}`)))
          .when(open, (e) => e.child(this.fileDiff(t, `local-${i}`, pr, have.patches, f.path, [], false, true)));
      }))
      .when(have.files.length > shown.length, (e) => e.child(div().text_size(11).text_color(t.dim).child(`Showing ${shown.length} of ${have.files.length}. The rest are only in the worktree.`))));
  }

  // The open diff of one file: at most DIFF_SHOW_MAX rows, each annotation under the row of its endLine, and on top
  // the annotations whose line is not in the rows. Before the diffs load: the annotations and a shimmer. With no
  // diff text (binary, too large, or a failed load): the annotations and a link to GitHub. local: a file of the Local
  // section, which is not on GitHub, so its notes are plain text with no link.
  fileDiff(t, id, pr, patches, path, list, failed, local = false) {
    const box = (a) => this.annotationBox(t, a, `${id}-ann-${list.indexOf(a)}`);
    const boxes = (items) => v_flex().gap(6).py(4).min_w(0).children(items.map(box));
    const gh = (text) => div().id(`${id}-gh`).py(4).text_size(11).text_color(t.accent).cursor_pointer()
      .on_click(() => this.openUrl(`${pr.url}/files`)).child(text);
    const note = (text) => div().py(4).text_size(11).text_color(t.dim).child(text);
    const wrap = v_flex().min_w(0).pb(8);
    if (!patches) return wrap.when(list.length > 0, (e) => e.child(boxes(list))).when(!failed, (e) => e.child(shimmer(t, null, 12)));
    const p = patches.get(path);
    const rows = p?.patch ? diffRows(p.patch) : null;
    if (!rows) return wrap.when(list.length > 0, (e) => e.child(boxes(list)))
      .child(p && p.patch === "" ? note("No text changes.") : local ? note("Binary file, or no text diff.") : gh("Diff too large. Open on GitHub."));
    const rowsShown = rows.slice(0, DIFF_SHOW_MAX), more = rows.length - rowsShown.length;
    const { under, top } = placeAnnotations(rowsShown, list);
    const mono = settings().font_family ?? "JetBrains Mono";
    return wrap.when(top.length > 0, (e) => e.child(boxes(top)))
      .child(v_flex().min_w(0).rounded(4).border_1().border_color(t.border).overflow_hidden()
        .children(rowsShown.map((r, k) => {
          const line = this.diffLine(t, r, mono);
          return under.has(k) ? v_flex().min_w(0).child(line).child(div().px(6).child(boxes(under.get(k)))) : line;
        })))
      .when(more > 0, (e) => e.child(local ? note(`${more} more line${more === 1 ? "" : "s"} not shown.`) : gh(`${more} more line${more === 1 ? "" : "s"}. Open on GitHub.`)));
  }

  // One diff row. A long line wraps, and its number stays on the first row.
  diffLine(t, r, mono) {
    if (r.kind === "@") return div().px(10).py(1).min_w(0).truncate().bg(t.raised).font_family(mono).text_size(11).text_color(t.dim).child(r.text);
    return h_flex().items_start().gap(8).px(10).min_w(0).font_family(mono).text_size(11.5)
      .when(r.kind === "+", (e) => e.bg(alpha(t.done, 0.12))).when(r.kind === "-", (e) => e.bg(alpha(t.blocked, 0.12)))
      .child(div().w(36).flex_none().text_color(t.dim).child(r.number == null ? "" : String(r.number)))
      .child(div().w(8).flex_none().text_color(r.kind === "+" ? t.done : r.kind === "-" ? t.blocked : t.dim).child(r.kind))
      .child(div().flex_1().min_w(0).whitespace_normal().text_color(r.kind === "" ? t.dim : t.foreground).child(r.text.replace(/\t/g, "  ")));
  }

  levelColor(t, level) {
    return level === "failure" ? t.blocked : level === "warning" ? t.working : t.dim;
  }

  // One check annotation: its heading, title, full message (plain text, wrapped), the check name, and a link to the
  // check run (https only).
  annotationBox(t, a, id) {
    const c = this.levelColor(t, a.level);
    return v_flex().id(id).min_w(0).gap(4).p(8).rounded(4).border_1().border_color(c).text_size(11.5)
      .child(div().font_semibold().text_color(c).child(annotationHeading(a)))
      .when(Boolean(a.title), (e) => e.child(div().font_semibold().child(a.title)))
      .child(div().min_w(0).whitespace_normal().child(a.message))
      .child(div().text_size(11).text_color(t.dim).child(a.check))
      .when(/^https:\/\//i.test(a.url ?? ""), (e) => e.child(div().id(`${id}-details`).text_size(11).text_color(t.accent).cursor_pointer()
        .on_click(() => this.openUrl(a.url)).child("View details")));
  }

  // Progress, only before a PR: the push and the draft PR to come. Forge does both at the end of a round, so the
  // steps only show the state.
  steps(t, body, steps) {
    body.when(steps.length > 0, (e) => e.child(div().pt(6).text_size(11.5).text_color(t.dim).child("Progress"))
      .children(steps.map((st, i) => h_flex().id(`step-${i}`).gap(8).items_center().child(this.stepIcon(t, st.status))
        .child(v_flex().id(`step-text-${i}`).min_w(0).when(Boolean(st.tip), (x) => x.tooltip(st.tip.slice(0, 2000)))
          .child(div().text_size(12.5).child(st.label))
          .when(Boolean(st.sub), (x) => x.child(div().text_size(11).truncate().text_color(st.status === "failed" ? t.blocked : t.dim).child(st.sub)))))));
  }
}
