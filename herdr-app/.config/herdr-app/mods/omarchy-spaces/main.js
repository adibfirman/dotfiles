// Workspace spaces: stable colored avatars, each repo's worktrees under it as branch rows (a folder of repos
// shows each repo that has worktrees, under a header that folds), grouped by machine when more than one is known. After a space's name, the repo
// its first terminal is in now, only where unusual: branch, ahead/behind. Agent state lives in the agents list, not here. Click to
// switch, right-click for its menu, drag to reorder.

import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { spaces, machines, panes, run, openOverlay, exec, hc, theme, shared, setShared, watchFolder, window, layout, layoutOptions, keys as keyBindings } from "herdr";
import { runOmarchy } from "./ui-actions.js";
import { ScrollRail } from "./scroll-rail.js";

function find(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const found = find(child, id);
    if (found) return found;
  }
  return null;
}

// The sidebar's rail goes by its width, not a flag: dragging its edge narrows it too.
const narrow = () => (find(layout(), "sidebar")?.size?.px ?? Infinity) < 160;
// About how many characters a row's text gets at the sidebar's width (12px mono is ~7px; badge, gaps and status take ~84px).
const room = () => Math.floor(((find(layout(), "sidebar")?.size?.px ?? 243) - 84) / 7);

// Where a space is now: its first terminal's live folder, else where it was made.
// `ps`: panes(), read once by the caller (each read copies every pane).
function place(s, ps) {
  const tabs = new Set((s.tabs ?? []).map((c) => c.id));
  return ps.find((p) => tabs.has(p.tab) && p.cwd)?.cwd || s.folder;
}
// The folder a space works in: where most of its panes are (agent panes 2, shells 1). Its stored folder only
// breaks a tie or fills in for an empty space. Its worktree rows go by this, not by its first terminal.
// A shell in <root>/.forge (where forge keeps its runs) works in <root>.
const outOfForge = (cwd) => cwd.replace(/\/\.forge(\/.*)?$/, "");
function workFolder(w, ps) {
  const tabs = new Set((w.tabs ?? []).map((x) => x.id));
  const score = new Map();
  for (const p of ps) if (tabs.has(p.tab) && p.cwd) {
    const cwd = outOfForge(p.cwd);
    score.set(cwd, (score.get(cwd) ?? 0) + (p.status ? 2 : 1));
  }
  if (w.folder) score.set(w.folder, (score.get(w.folder) ?? 0) + 0.5);
  let best = null, top = 0;
  for (const [folder, n] of score) if (n > top) [best, top] = [folder, n];
  return best ?? place(w, ps);
}
const rowHeight = ({ tree }) => (tree ? 24 : 26);
const where = (s, ps) => JSON.stringify([s.machine ?? null, place(s, ps)]);
const treeWhere = (s, ps) => JSON.stringify([s.machine ?? null, workFolder(s, ps)]);
const base = (path) => path.replace(/\/+$/, "").split("/").pop();
// Changes made outside Herdr (an editor's save, a commit in another app): looked
// for this often, in repos the list shows, while the window is in front.
const FALLBACK = 60000;
// The machines' connection: asked for this often, and not believed once the last answer is this old.
const MACHINES_EVERY = 3000;
const STALE = 10000;

// The tree drawn before each row's name. A space hangs off its machine, a repo (or the space's own worktrees)
// off its space, a repo's worktrees off that repo. `last`: nothing follows on that level.
const arm = (last) => (last ? "└─" : "├─");
const bar = (last) => (last ? "\u00a0\u00a0\u00a0" : "│\u00a0\u00a0");
// One text size on every row, so the lines of a row and the next one meet.
const twig = (prefix, t) => div().flex_none().text_size(11.5).text_color(t.dim).child(prefix);

// `git worktree list --porcelain` -> its linked worktrees (the first entry is the main checkout; missing and
// bare ones are left out). A detached one is named by its short commit.
function linkedWorktrees(text) {
  const all = [];
  for (const block of text.split(/\n\s*\n/)) {
    const w = {};
    for (const line of block.split("\n")) {
      if (line.startsWith("worktree ")) w.path = line.slice(9);
      else if (line.startsWith("HEAD ")) w.head = line.slice(5);
      else if (line.startsWith("branch ")) w.branch = line.slice(7).replace(/^refs\/heads\//, "");
      else if (line.startsWith("prunable")) w.gone = true;
      else if (line === "bare") w.gone = true;
    }
    if (w.path) all.push(w);
  }
  return all.slice(1).filter((w) => !w.gone).map((w) => ({ path: w.path, branch: w.branch ?? ((w.head ?? "").slice(0, 7) || "detached") }));
}
const inside = (cwd, dir) => cwd === dir || (cwd ?? "").startsWith(`${dir}/`);
// Each child folder with its own .git folder (a main checkout, not a worktree): its name, then its worktree list.
const CHILD_REPOS = 'for d in */; do [ -d "$d.git" ] || continue; printf "## %s\\n" "${d%/}"; git -C "$d" worktree list --porcelain; echo; done';

// A space speaks up only when something in it needs you.
export function tone(t, status) {
  return t[status] ?? t.unknown;
}

export default class Spaces extends View {
  init(_props, cx) {
    this.rail = new ScrollRail();
    this.git = {}; // where() -> { name, branch, ahead, behind, repo, linked }, null: not a repo
    this.trees = {}; // where() -> [{ repo: name, null for the place's own repo, items: [{ path, branch }] }]
    this.checked = {}; // where() -> when it was last looked at
    this.unsure = new Set(); // where()s git couldn't answer for (a machine away)
    this.pending = new Set(); // where()s to look at next
    this.busy = {}; // pane -> an agent working or a program in front of its shell
    this.ready = {}; // machine -> its layout was readable at the last look
    this.at = {}; // space -> its where() at the last look
    this.watching = new Set(); // local repos' git folders
    // Spaces made while this runs wait (at most a moment) for their git, so a
    // worktree appears under its repo instead of jumping there.
    this.shown = new Set(spaces().map((s) => s.id));
    this.born = {};
    this.pressed = null;
    this.over = null;
    this.machines = [];
    this.reconnecting = JSON.parse(localStorage.getItem("machines.reconnecting") ?? "{}");
    for (const state of Object.values(this.reconnecting)) state.busy = false;
    this.folded = new Set(JSON.parse(localStorage.getItem("machines.folded") ?? "[]"));
    this.treeFolded = new Set(JSON.parse(localStorage.getItem("spaces.treeFolded") ?? "[]")); // folded repo headers
    this.machinesAt = 0; // when `hc machine ls` last answered
    this.wasStale = true; // the labels show "unknown": no answer yet, or an old one
    this.wasActive = true; // the window was in front at the last look
    this.refreshMachines(cx);
    // Asks only while the window is in front. A label that turns to "unknown" (or back) draws without waiting
    // for another reason to.
    cx.timer.every(MACHINES_EVERY, cx => {
      if (window()?.active) this.refreshMachines(cx);
      const stale = this.stale();
      if (stale !== this.wasStale) { this.wasStale = stale; cx.notify(); }
    });
    // `git status` walks the whole tree, on another machine a process there:
    // only when its answer could have changed (see `due`).
    cx.timer.every(250, (cx) => this.checkNew(cx));
  }

  checkNew(cx) {
    const now = Date.now();
    // Back in front: the machines are asked for now, not at the next tick.
    const active = Boolean(window()?.active);
    if (active && !this.wasActive) this.refreshMachines(cx);
    this.wasActive = active;
    const sp = spaces();
    for (const s of sp) if (!this.shown.has(s.id)) this.born[s.id] ??= now;
    const due = this.due(now, sp, panes());
    if (due.size) this.refreshGit(due, cx);
    // The delete dialog (worktree-delete) asks for a new look after it removed a worktree.
    const ask = shared("spaces.lookAgain");
    if (ask && ask !== this.lookedAgain) {
      this.lookedAgain = ask;
      this.refreshGit(Object.keys(this.trees), cx);
    }
    if (sp.some((s) => !this.shown.has(s.id)) || this.orderingDue(now)) cx.notify();
  }

  // Places whose git could have changed: new ones (a new space, a cd), where a
  // command or an agent's turn just ended (a checkout, a commit, edits), those on
  // a machine that is back, and repos in view whose fallback is due.
  due(now, sp, ps) {
    // Moved there: what it knew of that place may be old.
    const at = {};
    for (const s of sp) at[s.id] = where(s, ps);
    const keys = new Set(Object.values(at).filter((k) => JSON.parse(k)[1]));
    // Where each space works most: its worktree rows come from there.
    for (const s of sp) { const k = treeWhere(s, ps); if (JSON.parse(k)[1]) keys.add(k); }
    const due = new Set([...keys].filter((k) => !(k in this.git)));
    for (const [id, k] of Object.entries(at)) if (this.at[id] && this.at[id] !== k && keys.has(k)) due.add(k);
    this.at = at;
    const spaceOf = {};
    for (const s of sp) for (const t of s.tabs ?? []) spaceOf[t.id] = s;
    const busy = {};
    for (const p of ps) {
      if (!p.terminal || !spaceOf[p.tab]) continue;
      busy[p.pane] = p.status === "working" || !(p.program?.shell || p.program?.agent);
      if (this.busy[p.pane] && !busy[p.pane]) this.sameRepo(at[spaceOf[p.tab].id], keys).forEach((k) => due.add(k));
    }
    this.busy = busy;
    for (const m of machines()) {
      const ready = m.layout === "ready";
      if (ready && this.ready[m.name] === false) for (const k of keys) if (JSON.parse(k)[0] === m.name) due.add(k);
      this.ready[m.name] = ready;
    }
    if (window().active) {
      for (const k of keys) {
        // A folder of repos is asked too: a worktree made there shows without a cd.
        const asks = this.git[k] || this.unsure.has(k) || k in this.trees;
        if (asks && !this.folded.has(JSON.parse(k)[0]) && now - (this.checked[k] ?? 0) > FALLBACK) due.add(k);
      }
    }
    return due;
  }

  // `key` and the other places in its repo (a commit there moves their ahead/behind).
  sameRepo(key, keys) {
    const repo = this.git[key]?.repo;
    return [key, ...(repo ? [...keys].filter((k) => this.git[k]?.repo === repo) : [])];
  }

  // One look at a time: a slow `hc` is not asked again before it answered. Draws only when the answer changed.
  refreshMachines(cx) {
    if (this.machinesBusy) return;
    this.machinesBusy = true;
    cx.spawn(async cx => {
      let changed = false;
      try {
        const r = await hc(["machine", "ls", "--json"]);
        if (r.code === 0) {
          const next = (JSON.parse(r.stdout).machines ?? []).filter((m) => !m.temporary);
          // A fresh answer ends an "unknown" label now, also when it says the same as before.
          changed = this.wasStale || JSON.stringify(next) !== JSON.stringify(this.machines);
          this.machines = next;
          this.machinesAt = Date.now();
          this.wasStale = false;
        }
      } catch {}
      this.machinesBusy = false;
      if (changed) cx.notify();
    });
  }

  // The last answer about the machines is too old to believe.
  stale() {
    return Date.now() - this.machinesAt > STALE;
  }

  rebuilt(machine) {
    return machine?.state === "unreachable" && /^a different core answers there \("[^"]+"\)$/.test(machine.why ?? "");
  }

  reconnect(machine, cx) {
    const name = machine.name;
    if (this.reconnecting[name]?.busy) return;
    const state = this.reconnecting[name] ??= { machine, removed: false };
    state.busy = true;
    state.error = null;
    localStorage.setItem("machines.reconnecting", JSON.stringify(this.reconnecting));
    cx.notify();
    cx.spawn(async cx => {
      try {
        const ask = async args => {
          const r = await hc([...args, "--json"]);
          if (r.code !== 0) {
            let error;
            try { error = JSON.parse(r.stdout || r.stderr).error?.message; } catch {}
            throw new Error(error || r.stderr || r.stdout || "Couldn't connect.");
          }
        };
        if (!state.removed) {
          await ask(["machine", "rm", name]);
          state.removed = true;
          localStorage.setItem("machines.reconnecting", JSON.stringify(this.reconnecting));
        }
        const args = ["machine", "add"];
        if (machine.via) args.push("--via", machine.target);
        else args.push(machine.target);
        args.push("--name", name);
        if (machine.session) args.push("--session", machine.session);
        if (machine.temporary) args.push("--temp");
        await ask(args);
        this.folded.delete(name);
        localStorage.setItem("machines.folded", JSON.stringify([...this.folded]));
        delete this.reconnecting[name];
      } catch (e) {
        state.error = String(e.message ?? e);
        state.busy = false;
      }
      localStorage.setItem("machines.reconnecting", JSON.stringify(this.reconnecting));
      this.refreshMachines(cx);
      cx.notify();
    });
  }

  // One look at a time, each place once however often it was asked for meanwhile.
  refreshGit(keys, cx) {
    for (const k of keys) this.pending.add(k);
    if (this.refreshing) return;
    this.refreshing = true;
    cx.spawn(async (cx) => {
      while (this.pending.size) {
        const keys = [...this.pending];
        this.pending.clear();
        for (const key of keys) await this.check(key, cx);
      }
      const used = new Set(Object.values(this.git).filter(Boolean).map((g) => JSON.parse(g.repo)).filter(([on]) => !on).map(([, repo]) => repo));
      for (const repo of this.watching) if (!used.has(repo)) this.watching.delete(repo);
      this.refreshing = false;
      cx.notify();
    });
  }

  // One place's git: branch, ahead/behind, its repo.
  async check(key, cx) {
    const [on, cwd] = JSON.parse(key);
    this.checked[key] = Date.now();
    this.unsure.delete(key);
    try {
      // No optional locks: a status that touched the index would wake the watch again.
      // Writes nothing under .git (index lock, fsmonitor cookie): watch() would wake on it.
      const r = await exec("git", ["--no-optional-locks", "-c", "core.fsmonitor=false", "status", "--porcelain=v2", "--branch"], { cwd, on });
      if (r.code !== 0) {
        // Only git's own "no" is remembered as no repo; anything else is asked again.
        if (!/not a git repository/i.test(r.stderr)) { this.unsure.add(key); this.git[key] = null; return; }
        this.git[key] = null;
        // A folder of repos: each child repo that has worktrees, in one look.
        const kids = await exec("sh", ["-c", CHILD_REPOS], { cwd, on });
        if (kids.code !== 0) return;
        const groups = [];
        for (const part of kids.stdout.split(/^## /m).slice(1)) {
          const nl = part.indexOf("\n");
          const items = linkedWorktrees(part.slice(nl + 1));
          if (items.length) groups.push({ repo: part.slice(0, nl).trim(), items });
        }
        this.trees[key] = groups;
        return;
      }
      // The repo's own .git folder names it; a worktree's top differs from it.
      const top = await exec("git", ["rev-parse", "--show-toplevel"], { cwd, on });
      const common = await exec("git", ["rev-parse", "--path-format=absolute", "--git-common-dir"], { cwd, on });
      const repo = common.stdout.trim();
      const name = repo.endsWith("/.git") ? base(repo.slice(0, -5)) : base(repo).replace(/\.git$/, "");
      const info = { name, branch: null, ahead: 0, behind: 0, repo: JSON.stringify([on, repo]), linked: repo !== `${top.stdout.trim()}/.git` };
      for (const line of r.stdout.split("\n")) {
        if (line.startsWith("# branch.head ")) info.branch = line.slice(14);
        else if (line.startsWith("# branch.ab ")) {
          const [a, b] = line.slice(12).split(" ");
          info.ahead = Math.abs(parseInt(a, 10)) || 0;
          info.behind = Math.abs(parseInt(b, 10)) || 0;
        }
      }
      this.git[key] = info;
      if (!on) this.watch(repo, cx);
      if (!info.linked) {
        const wt = await exec("git", ["worktree", "list", "--porcelain"], { cwd, on });
        if (wt.code === 0) this.trees[key] = [{ repo: null, items: linkedWorktrees(wt.stdout) }].filter((g) => g.items.length);
      } else {
        // A new worktree (made here or by a command): the places that list worktrees look again.
        const listed = Object.values(this.trees).some((gs) => gs.some((g) => g.items.some((it) => inside(cwd, it.path))));
        if (!listed) for (const k of Object.keys(this.trees)) if (k !== key && JSON.parse(k)[0] === on) this.pending.add(k);
      }
    } catch {
      // Couldn't ask (the machine is away): keep what it showed, look again later.
      this.git[key] ??= null;
      this.unsure.add(key);
    }
  }

  watch(repo, cx) {
    if (this.watching.has(repo)) return;
    this.watching.add(repo);
    cx.spawn(async (cx) => {
      try {
        while (this.watching.has(repo)) {
          await watchFolder(repo);
          const mine = JSON.stringify([null, repo]);
          if (this.watching.has(repo)) this.refreshGit(Object.keys(this.git).filter((k) => this.git[k]?.repo === mine), cx);
        }
      } catch { this.watching.delete(repo); }
    });
  }

  menu(w) {
    // A popup is as tall as its items; height is only the most.
    openOverlay({ frame: "none", mod: "omarchy-menu", kind: "popup", width: 200, height: 260, props: { tab: "space", target: { id: w.id } } });
  }

  orderingDue(now) {
    return this.ordering && now - this.ordering.at >= 1000
      && this.ordering.machines.every(name => machines().some(m => m.name === name && m.layout === "ready"));
  }

  // The sidebar's rows, in order: each space, and under a space whose place lists worktrees (its repo, or a
  // folder of repos) one row per worktree (a header per repo in a folder of repos). A space open in one of those
  // worktrees shows as that worktree's row, not as a space row of its own; Herdr's order keeps it right after
  // the space that lists it, so the numbers stay in the order they show.
  ordered() {
    const sp = spaces(), ps = panes();
    const ready = (w) => this.shown.has(w.id) || where(w, ps) in this.git || Date.now() - (this.born[w.id] ??= Date.now()) > 1500;
    for (const w of sp) if (!this.shown.has(w.id) && ready(w)) this.shown.add(w.id);
    const machineOf = (w) => w.machine ?? null;
    const list = sp.map((w, i) => ({ w, i, key: where(w, ps), tkey: treeWhere(w, ps), at: place(w, ps), g: this.git[where(w, ps)] ?? null }));
    // One space lists each repo's worktrees: the first one at that place (or in that repo).
    const owners = [];
    const seen = new Set();
    for (const r of list) {
      if (!this.trees[r.tkey]?.length) continue;
      const id = this.git[r.tkey]?.repo ?? r.tkey;
      if (seen.has(id)) continue;
      seen.add(id);
      owners.push(r);
    }
    // A space in a listed worktree: shown on that worktree's row.
    const listedBy = new Map();
    const openIn = (o, path) => list.find((r) => r !== o && machineOf(r.w) === machineOf(o.w) && inside(r.at, path));
    const exactIn = (o, path) => list.find((r) => r !== o && machineOf(r.w) === machineOf(o.w) && r.at && r.at.replace(/\/+$/, "") === path);
    for (const o of owners) for (const g of this.trees[o.tkey]) {
      if (g.repo !== null && o.at) {
        const repoPath = `${o.at.replace(/\/+$/, "")}/${g.repo}`;
        const rr = exactIn(o, repoPath);
        if (rr && !listedBy.has(rr.w.id)) listedBy.set(rr.w.id, o);
      }
      for (const it of g.items) {
        const r = openIn(o, it.path);
        if (r && !listedBy.has(r.w.id)) listedBy.set(r.w.id, o);
      }
    }
    const ACTIVE = new Set(["working", "blocked", "done"]);
    const recency = (w) => ACTIVE.has(w.status) ? Math.max(0, ...(w.tabs ?? []).map((t) => t.changed_at ?? 0)) : -1;
    const autoPin = layoutOptions().auto_pin_sessions !== false;
    const topList = list.filter((r) => !listedBy.has(r.w.id));
    if (autoPin) {
      const block = (r) => list.findIndex((k) => machineOf(k.w) === machineOf(r.w));
      const score = (r) => {
        let best = recency(r.w);
        for (const [id, o] of listedBy) if (o === r) {
          const kid = list.find((k) => k.w.id === id);
          if (kid) best = Math.max(best, recency(kid.w));
        }
        return best;
      };
      topList.sort((a, b) => block(a) - block(b) || score(b) - score(a));
    }
    // The key bound to each position ("ctrl-3"): a row's tooltip names it.
    const bound = new Map(keyBindings().filter((k) => k.action.startsWith("space.select:")).map((k) => [k.action.slice(13), k.keys]));
    const keyAt = (i) => bound.get(String(i + 1)) ?? null;
    const rows = [];
    const order = [];
    for (const r of topList) {
      order.push(r.w.id);
      for (const [id, o] of listedBy) if (o === r) order.push(id);
      if (!this.shown.has(r.w.id)) continue;
      const machine = machineOf(r.w);
      rows.push({ kind: "space", ...r, machine, tree: null, hotkey: keyAt(r.i) });
      if (!owners.includes(r)) continue;
      const groups = this.trees[r.tkey];
      groups.forEach((g, gi) => {
        const lastGroup = gi === groups.length - 1;
        const fkey = JSON.stringify([r.tkey, g.repo]);
        const repoPath = g.repo !== null && r.at ? `${r.at.replace(/\/+$/, "")}/${g.repo}` : null;
        const repoOpen = repoPath ? list.find((x) => machineOf(x.w) === machine && x.at && x.at.replace(/\/+$/, "") === repoPath) : null;
        if (g.repo !== null) rows.push({ kind: "repo", machine, fkey, name: g.repo, path: repoPath, w: repoOpen?.w ?? null, count: g.items.length, lastGroup });
        g.items.forEach((it, n) => {
          const open = list.find((x) => listedBy.get(x.w.id) === r && inside(x.at, it.path));
          rows.push({ kind: "worktree", machine, item: it, deep: g.repo !== null, lastGroup, lastItem: n === g.items.length - 1, w: open?.w ?? null, i: open?.i ?? -1, hotkey: open ? keyAt(open.i) : null });
        });
      });
    }
    // Each row's tree text. The last space of a machine closes its line; the rows under a space carry that on.
    const lastSpaceAt = new Map();
    rows.forEach((r, n) => { if (r.kind === "space") lastSpaceAt.set(r.machine, n); });
    let lastSpace = false;
    rows.forEach((r, n) => {
      if (r.kind === "space") {
        lastSpace = lastSpaceAt.get(r.machine) === n;
        r.prefix = arm(lastSpace);
      } else if (r.kind === "repo") r.prefix = bar(lastSpace) + arm(r.lastGroup);
      else r.prefix = bar(lastSpace) + (r.deep ? bar(r.lastGroup) : "") + arm(r.lastItem);
    });
    // Simulate the batch so later indexes include earlier moves. An attempted
    // write can lose a sync conflict: allow the echo to settle before retrying.
    const now = sp.map((w) => w.id);
    const key = JSON.stringify([now, order, machines()]);
    if (now.every((id, i) => id === order[i])) {
      this.ordering = null;
    } else if (this.ordering?.key !== key || this.orderingDue(Date.now())) {
      const byId = new Map(sp.map((w) => [w.id, w]));
      const moved = new Set();
      this.ordering = { key, at: Date.now(), machines: [] };
      for (let i = 0; i < order.length; i++) {
        const from = now.indexOf(order[i]);
        if (from === i) continue;
        run("space.move", { id: order[i], index: i + 1 });
        moved.add(byId.get(order[i])?.machine ?? null);
        now.splice(i, 0, now.splice(from, 1)[0]);
      }
      this.ordering.machines = [...moved];
    }
    return rows;
  }

  repoRow(r, t) {
    const w = r.w;
    const on = Boolean(w?.active);
    const busy = w && ["working", "blocked", "done"].includes(w.status);
    return h_flex().relative().id(`wt-repo-${r.fkey}`).h(22).flex_none().pl(9).pr(8).gap(6).items_center().text_size(11.5)
      .text_color(on ? t.foreground : t.muted)
      .when(on, (el) => el.bg(t.foreground + "2e").child(div().absolute().left(-1).top(0).bottom(0).w(2).bg(t.accent)))
      .cursor_pointer().hover((s) => s.bg(t.foreground + "14").text_color(t.foreground))
      .on_click(() => {
        if (w) run("space.select", { id: w.id });
        else if (r.path) run("space.new", { folder: r.path, machine: r.machine ?? "" });
      })
      .child(twig(r.prefix, t))
      .child(div().flex_1().min_w(0).truncate().child(r.name))
      .when(Boolean(w), (el) => el.child(div().size(6).flex_none().rounded_full().bg(busy ? t[w.status] : t.muted)))
      .child(div().flex_none().text_size(10.5).text_color(t.dim).child(String(r.count)));
  }

  // Delete a worktree: opens the delete dialog, which shows what a delete loses. This computer's worktrees only.
  trasher(t, r) {
    const { path, branch } = r.item;
    return div()
      .id(`trash-${path}`)
      .flex_none()
      .ml(4)
      .p(2)
      .rounded(0)
      .text_color(t.dim)
      .cursor_pointer()
      .hover((s) => s.bg(t.foreground + "14").text_color(t.blocked))
      .tooltip("Delete worktree…")
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .on_click((_e, cx) => {
        cx.stop_propagation();
        this.overTree = null;
        openOverlay({ mod: "worktree-delete", kind: "dialog", width: 520, height: 440, props: { path, branch } });
        cx.notify();
      })
      .child(svg("mods/omarchy-changes/graph/icons/trash.svg").size(13));
  }

  // One worktree: its branch. A dot when a space is open in it (in its status color when an agent there works,
  // waits, or is done). Click switches to that space, or opens the worktree as a new space.
  worktreeRow(r, t) {
    const { item, w } = r;
    const on = w?.active;
    const busy = w && ["working", "blocked", "done"].includes(w.status);
    // The delete button: on hover (or while armed), for this computer's worktrees only.
    const trash = !r.machine && (w ? this.hovered === w.id : this.overTree === item.path);
    return h_flex().relative().id(`wt-${r.machine ?? ""}-${item.path}`).h(22).flex_none().pl(9).pr(8).gap(6).items_center().text_size(11.5)
      .text_color(on ? t.foreground : w ? t.muted : t.dim)
      .when(on, (el) => el.bg(t.foreground + "2e").child(div().absolute().left(-1).top(0).bottom(0).w(2).bg(t.accent)))
      .cursor_pointer().hover((s) => s.bg(t.foreground + "14").text_color(t.foreground))
      .tooltip(w ? [item.path, `space ${w.name}`, r.hotkey].filter(Boolean).join(" · ") : `${item.path} · click to open it as a space`)
      .on_click(() => (w ? run("space.select", { id: w.id }) : run("space.new", { folder: item.path, machine: r.machine ?? "" })))
      .when(Boolean(w), (el) => el.on_mouse_down("right", () => this.menu(w)).on_hover((over, cx) => {
        if (over) this.hovered = w.id;
        else if (this.hovered === w.id) this.hovered = null;
        cx.notify();
      }))
      // A row with no space open in it: hover shows the delete button too.
      .when(!w, (el) => el.on_hover((over, cx) => {
        if (over) this.overTree = item.path;
        else if (this.overTree === item.path) this.overTree = null;
        cx.notify();
      }))
      .child(twig(r.prefix, t))
      .child(div().flex_1().min_w(0).truncate().child(item.branch))
      .when(Boolean(w), (el) => el.child(div().size(6).flex_none().rounded_full().bg(busy ? tone(t, w.status) : t.accent)))
      .when(trash, (el) => el.child(this.trasher(t, r)))
      .when(Boolean(w) && (this.hovered === w.id || this.arming === w.id), (el) => el.child(this.closer(t, w)));
  }

  // A remote machine's connection, as the core on this computer sees it: online only while connected, anything
  // else offline, with the core's own word for it (and its reason) on hover. An answer older than STALE is not
  // believed: unknown.
  link(m, machine, t) {
    const state = this.stale() ? null : machine?.state ?? "asleep";
    const label = state === null ? "unknown" : state === "connected" ? "online" : "offline";
    const icon = { online: "circle-dot", offline: "circle-slash", unknown: "circle" }[label];
    const why = state === null ? "hc has not answered for a while" : [state.replace(/_/g, " "), machine?.why].filter(Boolean).join(" · ");
    return h_flex().id(`machine-link-${m}`).flex_none().gap(4).items_center().tooltip(why)
      .child(svg(`mods/omarchy-chrome/${icon}.svg`).size(11).flex_none().text_color(label === "online" ? t.ansi2 : t.dim))
      .child(label);
  }

  // The rows, under a header per machine once one isn't this computer.
  grouped(t, collapsed) {
    const rows = this.ordered();
    // The rail shows spaces only: a space open in a worktree keeps its badge there.
    const draw = (r) => collapsed
      ? (r.kind === "space" || (r.kind === "worktree" && r.w) ? [this.compact(r, t)] : [])
      : [r.kind === "repo" ? this.repoRow(r, t) : r.kind === "worktree" ? this.worktreeRow(r, t) : this.row(r, t)];
    const remote = [...new Set([...rows.map(r => r.machine).filter(Boolean), ...this.machines.map(m => m.name), ...Object.keys(this.reconnecting)])].sort();
    const loading = m => {
      const layout = machines().find(k => k.name === m)?.layout;
      return layout === "loading" || (!layout && this.machines.some(k => k.name === m && k.state === "connected"))
        || spaces().some(s => (s.machine ?? null) === m && !this.shown.has(s.id));
    };
    const loadingRow = m => div().id(`machine-loading-${m ?? "local"}`).h(26).flex_none().px(8).text_size(12).text_color(t.dim).child(collapsed ? "…" : "Loading…");
    if (!remote.length) return loading(null) && !rows.length ? [loadingRow(null)] : rows.flatMap(draw);
    const machineNames = [null, ...remote];
    return machineNames.flatMap((m) => {
      const mine = rows.filter((r) => r.machine === m);
      const repair = this.reconnecting[m];
      const machine = this.machines.find(k => k.name === m) ?? repair?.machine;
      const connected = !m || machine?.state === "connected";
      const rebuilt = this.rebuilt(machine) || !!repair;
      const folded = this.folded.has(m);
      const head = h_flex().id(`machine-${m ?? "local"}`).h(24).flex_none().px(collapsed ? 0 : 8).when(collapsed, el => el.w(30).justify_center()).gap(7).items_center().text_size(11).text_color(t.dim)
        .cursor_pointer().hover(s => s.bg(t.foreground + "14").text_color(t.foreground))
        .on_click((_e, cx) => {
          folded ? this.folded.delete(m) : this.folded.add(m);
          localStorage.setItem("machines.folded", JSON.stringify([...this.folded]));
          cx.notify();
        })
        .child(svg(`mods/omarchy-chrome/${m ? "server" : "monitor"}.svg`).size(13).flex_none())
        .when(!collapsed, el => el.child(div().flex_1().truncate().child(m ?? "This computer"))
          .when(Boolean(m) && !rebuilt, el => el.child(this.link(m, machine, t)))
          .when(rebuilt, el => el.child(h_flex().flex_none().gap(3).items_center()
            .child(div().max_w(140).truncate().child(repair?.error || "rebuilt ·"))
            .child(div().id(`machine-connect-${m}`).text_color(repair?.error ? t.blocked : t.muted)
              .hover(s => s.text_color(t.foreground))
              .tooltip(repair?.error || "This machine was rebuilt or replaced. Click to connect to the new one.")
              .on_click((_e, cx) => { cx.stop_propagation(); this.reconnect(machine, cx); })
              .child(repair?.busy ? "Connecting…" : "Connect"))))
          .when(connected, el => el.child(div().id(`machine-add-${m ?? "local"}`).flex_none().px(4).rounded(0).hover(s => s.bg(t.foreground + "14").text_color(t.foreground))
            .on_click((_e, cx) => { cx.stop_propagation(); run("space.new", { machine: m ?? "" }); }).child("+")))
          .child(svg(`mods/omarchy-chrome/chevron-${folded ? "right" : "down"}.svg`).size(11).flex_none()));
      const empty = h_flex().id(`machine-new-${m ?? "local"}`).h(26).flex_none().px(8).gap(7).items_center().rounded(0)
        .text_size(12).text_color(t.dim).hover(s => s.bg(t.foreground + "14").text_color(t.foreground))
        .on_click(() => run("space.new", { machine: m ?? "" }))
        .child(svg("mods/omarchy-chrome/plus.svg").size(12)).when(!collapsed, el => el.child("New space there"));
      if (!collapsed && rebuilt) return [head];
      return [head, ...(folded ? [] : mine.length ? mine.flatMap(draw) : [loading(m) ? loadingRow(m) : empty])];
    });
  }

  // After the name: "herdr \u00b7 spike \u21912 \u21931". The repo or branch goes when the name
  // already says it (a worktree is named after its branch). master/main show only when there's room.
  gitTail(g, tree, name, t) {
    const raw = g.branch ?? "detached";
    const same = (a) => a.toLowerCase() === name.toLowerCase();
    const repo = tree || same(g.name) ? "" : g.name;
    const join = (branch) => [repo, branch].filter(Boolean).join(" \u00b7 ");
    // A cut-off "de…" says nothing: drop what can't show 12 characters (or all of itself).
    const fits = (w) => room() - name.length - 3 >= Math.min(w.length, 12);
    const usual = raw === "master" || raw === "main";
    const where = [join(same(raw) ? "" : raw), join(same(raw) || usual ? "" : raw), join("")].find(fits) ?? "";
    return h_flex()
      .flex_1()
      .min_w(0)
      .gap(5)
      .justify_end()
      .items_center()
      .text_size(11.5)
      .text_color(t.dim)
      .when(Boolean(where), (el) => el.child(div().min_w(0).truncate().child(where)))
      .when(g.ahead > 0, (el) => el.child(div().flex_none().text_color(t.ansi2).child(`\u2191${g.ahead}`)))
      .when(g.behind > 0, (el) => el.child(div().flex_none().text_color(t.ansi1).child(`\u2193${g.behind}`)));
  }

  // Closes the space. One with an agent working or waiting on you takes a second click within 3s.
  closer(t, w) {
    const armed = this.arming === w.id;
    return div()
      .id(`close-${w.id}`)
      .flex_none()
      .ml(4)
      .p(2)
      .rounded(0)
      .text_color(armed ? t.blocked : t.dim)
      .when(armed, (el) => el.bg(t.blocked + "26"))
      .cursor_pointer()
      .hover((s) => s.bg(t.foreground + "14").text_color(armed ? t.blocked : t.foreground))
      .tooltip(armed ? "Click again to close it" : "Close space")
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .on_click((_e, cx) => {
        cx.stop_propagation();
        if ((w.status === "working" || w.status === "blocked") && !armed) {
          this.arming = w.id;
          cx.timer.after(3000, (cx) => { if (this.arming === w.id) this.arming = null; cx.notify(); });
        } else {
          this.arming = null;
          this.hovered = null;
          runOmarchy("space.close", { id: w.id, confirmed: armed });
        }
        cx.notify();
      })
      .child(svg("mods/omarchy-chrome/x.svg").size(13));
  }

  row({ w, i, g, tree, prefix, hotkey }, t) {
    const on = w.active;
    const fromIndex = this.pressed === null ? -1 : spaces().findIndex(s => s.id === this.pressed);
    return v_flex()
      .relative()
      .id(`space-${w.id}`)
      .when(Boolean(hotkey), (el) => el.tooltip(hotkey))
      .px(8)
      .h(rowHeight({ tree }))
      .flex_none()
      .justify_center()
      .rounded(0)
      .border(1)
      .border_color(t.foreground + "00")
      .when(on, (el) => el.bg(t.foreground + "2e"))
      .when(!on, (el) => el.hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40")))
      .when(on, (el) => el.child(div().absolute().left(-1).top(-1).bottom(-1).w(2).bg(t.accent)))
      .when(this.pressed === w.id && this.over !== w.id, (el) => el.opacity(0.5))
      .when(this.pressed !== null && this.over === w.id && this.pressed !== w.id, (el) => el.child(
        div().absolute().left(0).right(0).h(2).bg(t.accent)
          .when(fromIndex < i, line => line.bottom(0))
          .when(fromIndex > i, line => line.top(0)),
      ))
      .on_mouse_down("left", () => {
        this.pressed = w.id;
        this.over = w.id;
      })
      .on_mouse_move((_e, cx) => {
        const source = spaces().find(s => s.id === this.pressed);
        const over = source && (source.machine ?? null) === (w.machine ?? null) ? w.id : null;
        if (this.pressed !== null && this.over !== over) {
          this.over = over;
          cx.notify();
        }
      })
      .on_mouse_up("left", (_e, cx) => {
        const from = this.pressed;
        const over = this.over;
        this.pressed = null;
        this.over = null;
        if (from !== null && over === w.id && from !== w.id) {
          const index = spaces().findIndex(s => s.id === w.id);
          if (index !== -1) run("space.move", { id: from, index: index + 1 });
        } else if (from === w.id) run("space.select", { id: w.id });
        cx.notify();
      })
      .on_mouse_down("right", () => this.menu(w))
      .on_hover((over, cx) => {
        if (over) this.hovered = w.id;
        else if (this.hovered === w.id) this.hovered = null;
        cx.notify();
      })
      .child(
        h_flex()
          .gap(8)
          .items_center()
          .when(Boolean(tree), el => el.pl(22).child(svg("mods/omarchy-chrome/branch.svg").size(13).text_color(t.dim)))
          .when(!tree, el => el.child(twig(prefix, t)))
          .child(div().flex_shrink(0).max_w(room() * 7).truncate().text_color(t.foreground).child(w.name))
          .child(g ? this.gitTail(g, tree, w.name, t) : div().flex_1())
          // A space with an agent working, waiting on you, or finished gets a square in that status color.
          .when(!tree && ["working", "blocked", "done"].includes(w.status), el => el.child(div().size(6).flex_none().ml(6).bg(tone(t, w.status))))
          .when(this.hovered === w.id || this.arming === w.id, el => el.child(this.closer(t, w))),
      );
  }

  // The 44px rail: a square badge like the wide row's, status as a corner square.
  compact({ w, i }, t) {
    const on = w.active;
    return div()
      .id(`space-${w.id}`)
      .relative()
      .size(30)
      .flex_none()
      .flex()
      .items_center()
      .justify_center()
      .rounded(0)
      .border(1)
      .text_size(12)
      .font_bold()
      .tooltip(w.name)
      .when(on, (el) => el.bg(t.accent).border_color(t.accent).text_color(t.accent_foreground))
      .when(!on, (el) => el.border_color(t.border).text_color(t.muted).hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground)))
      .on_click(() => run("space.select", { id: w.id }))
      .on_mouse_down("right", () => this.menu(w))
      .child(String(i + 1))
      .when(["working", "blocked", "done"].includes(w.status), (el) => el.child(div().absolute().top(2).right(2).size(5).bg(on ? t.accent_foreground : tone(t, w.status))
        .when(w.status === "working", (d) => d.loop("opacity", { from: 0.35, to: 1, period: 1200 }))));
  }

  render() {
    const t = theme();
    const collapsed = narrow();
    const palette = ["ansi6", "ansi3", "ansi4", "ansi5", "ansi2", "ansi1"];
    const sp = spaces();
    const ids = new Set(sp.map(p => p.id));
    const kept = Object.fromEntries(Object.entries(shared("space.colors") ?? {}).filter(([id]) => ids.has(id)));
    let changed = Object.keys(kept).length !== Object.keys(shared("space.colors") ?? {}).length;
    for (const p of sp) {
      if (kept[p.id] || p.name === "~") continue;
      const uses = c => Object.values(kept).filter(v => v === c).length;
      kept[p.id] = palette.reduce((best, c) => uses(c) < uses(best) ? c : best);
      changed = true;
    }
    if (changed) setShared("space.colors", kept);
    const head = h_flex().id("spaces-head").h(26).flex_none().when(collapsed, el => el.justify_center()).when(!collapsed, el => el.pl(18).pr(10).justify_between()).items_center().text_size(11).text_color(t.dim)
      .when(!collapsed, el => el.child(h_flex().items_center().gap(6)
        .child(svg("mods/omarchy-chrome/layers.svg").size(14).flex_none())
        .child("Spaces")))
      .child(div().id("space-new").size(22).flex_none().flex().items_center().justify_center().rounded(0).border(1).border_color(t.foreground + "00").hover(s => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground))
        .on_click((_e, cx) => { cx.stop_propagation(); run("space.new"); }).child(svg("mods/omarchy-chrome/plus.svg").size(14)));
    return v_flex().size_full().min_h(0).bg(t.chrome).pt(10).text_size(12)
      .child(head)
      .child((collapsed ? this.rail.render("spaces-rail", this.grouped(t, true), t.chrome) : v_flex().flex_1().min_h(0).px(10).pt(6).pb(10).gap(2).overflow_y_scrollbar().mode("always").children(this.grouped(t, false))).on_mouse_up("left", (_e, cx) => { this.pressed = null; cx.notify(); }));
  }
}
