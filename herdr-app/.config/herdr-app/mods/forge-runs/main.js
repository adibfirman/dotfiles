// forge-runs: the "projects" section of the sidebar. Every forge run on this machine, one row each (its tooltip
// names the space it belongs to). Click opens the run window (a modal dialog over the main area: it dims the rest, and the chat input gets the keyboard); right-click
// offers Rename and Remove (Remove opens the remove-run popup, which asks first and deletes the run's worktrees too); the "+" in the header opens the Start dialog, where you pick the space.
// The run window has the run's chat at the left (its terminal, or a "Start a chat" panel), the bar on top, and at the
// right the Graph | Pull request | References tabs with the graph, the pull requests, or the references below them at full width. The rounds are a
// button on the graph (forge-window). A tab click is handled inside the run window (forge-window part `right`) and opens no window; only a chat terminal change opens the window again (a dialog has no key, so the shown one closes first).
// It also posts a notification when a run needs you, ends, or stops, and when a running run shows a notice (once).
// It also posts node-end and chat-turn alerts with sounds (done, blocked), and publishes the run list in shared "forge.runs".

import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex, InputState, Input } from "gpui-base";
import { spaces, panes, terminals, openOverlay, closeOverlay, notify, exec, theme, shared, setShared, layout, home, checking, nextCommand, run, hc, readTextFile, appHome, playSound } from "herdr";
import { soundsEnabled, nodeSnapshot, nodeEnds, nodeToast, chatEvent, chatToast, unreadAfter, runToast, toastArgs } from "./alerts.js";
import { orphans, branchText, branchLines } from "./spaces.js";
import { openState, runWindowLayout, rightShown, rightDiffers, chatViewOf, chatViewDiffers, queueOpen, dropOpen, claimOpen, isCurrentOpen, releaseOpen } from "./window.js";
import { rowMark, chatWorking } from "./mark.js";

// A Lucide icon from omarchy-chrome/; it takes the text color of its parent.
const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();

const forgeBin = () => `${home()}/.local/bin/forge`;

const isLiveChat = (t) => t.state === "live" && !(t.reported === true && t.program?.shell === true && !t.program?.agent);
const live = (a) => (a && terminals().some((t) => t.address === a && isLiveChat(t)) ? a : null);
// The step names of forge runs, in words for a row.
const STEP_WORD = { explore: "Explore", prove: "Prove", plan: "Plan", execute: "Execute" };

// The status in words for a row: Old for an old run, Chat for a 0-round chat-only run, the step while it runs, Done, Stopped.
function statusWord(f) {
  if (f.old) return "Old";
  if (f.status === "chat") return "Chat";
  if (f.status === "done") return "Done";
  if (f.status === "stopped") return "Stopped";
  return STEP_WORD[f.step] ?? "Running";
}

// The run's chat terminal, when its chat record names one that is live. The record is the path in the run's `chat`
// field (forge runs --json); a run without that field uses <run>/chat.json (forge chat writes the file). A missing or
// broken file means no chat.
async function chatTerminal(f) {
  const text = await readTextFile(f.chat || `${f.dir}/chat.json`).catch(() => null);
  let addr = null;
  try {
    addr = JSON.parse(text ?? "null")?.terminal ?? null;
  } catch {
    addr = null;
  }
  return live(addr);
}

// A forge run opens in one floating window (not a tab). shared "forge.window" tells this list which run is open,
// which terminal its left side shows (terminal), which tab it shows (tab), and the round the window shows (round, null
// for the newest). A tab click is handled inside the run window and opens no window. Nothing here waits on a shell call: the window shows at once,
// and each mod in it loads its own data.
// Only one window opens at a time. A call that comes while one is opening is kept (a timer job never replaces a waiting
// job, a user job does). An open that has not finished after 10 s no longer blocks later opens (R156).
// Each job carries the close mark of its request: a window closed since then drops it.
let slot = { busy: false, gen: 0, at: null };
let pendingOpen = null;

// Chat unread: forge.unread holds the runs whose chat turn ended while their window was not open.
// An open window (openRun === dir) clears the run.
function markUnread(dir, kind, openRun) {
  const saved = shared("forge.unread") ?? {};
  const now = unreadAfter(saved, dir, kind, openRun);
  if (now !== saved) setShared("forge.unread", now);
}

function openRunWindow(f, tab, opts = {}) {
  return runJob({ f, tab, timer: opts.timer === true, onlyRun: opts.onlyRun ?? null, mark: shared("forge.closed") ?? 0 });
}

async function runJob(job) {
  const c = claimOpen(slot, Date.now());
  if (!c.go) {
    pendingOpen = queueOpen(pendingOpen, job);
    return;
  }
  slot = c.slot;
  const gen = slot.gen;
  try {
    await openRunWindowNow(job, gen);
  } finally {
    // A stuck open that finishes late was taken over: it frees nothing (R157).
    if (isCurrentOpen(slot, gen)) {
      slot = releaseOpen(slot, gen);
      const next = pendingOpen;
      pendingOpen = null;
      if (next) runJob(next);
    }
  }
}

async function openRunWindowNow(job, gen) {
  const { f } = job;
  const win0 = shared("forge.window");
  if (dropOpen(job, shared("forge.closed"), win0)) return;
  let { tb, round } = openState(win0, f.dir, job.tab);
  const title = f.title || f.ticket;
  // Left: the run's live chat terminal, else the chat area (forge-window part agent).
  const term = await chatTerminal(f);
  // A close during the wait above drops this open.
  if (dropOpen({ mark: job.mark }, shared("forge.closed"), null)) return;
  // a stuck open that finishes late must not open a window (R157)
  if (!isCurrentOpen(slot, gen)) return;
  // A round click or a tab click made during the wait is kept: read the window again.
  ({ tb, round } = openState(shared("forge.window"), f.dir, job.tab));
  // The right side follows shared "forge.right" (the bar button, ctrl-s ]). forge.window keeps the choice it opened with.
  const right = rightShown(shared("forge.right"));
  const chatView = chatViewOf(shared("forge.chatView"));
  const win = runWindowLayout({ f, tb, term, title, right, chatView });
  // The run window is a modal dialog: it dims the rest and takes the keyboard, so the chat input has it at once.
  // A dialog has no key, so the shown one closes first (a chat change opens it again).
  const old = shared("forge.window");
  if (old?.id) {
    try {
      closeOverlay(old.id);
    } catch {
      // already closed
    }
  }
  const id = openOverlay({ kind: "dialog", modal: true, width: 0.9, height: 0.88, layout: win });
  setShared("forge.window", { run: f.dir, id, terminal: term, tab: tb, round, right, chatView });
  if (term && shared("forge.chat")?.run === f.dir && shared("forge.chat")?.state === "opening") {
    setShared("forge.chat", { run: f.dir, state: null, at: Date.now() });
  }
  markUnread(f.dir, null, f.dir);
}

// ctrl-s ] (which-key sends "forge-runs.toggle-right"): hide or show the right side of the open run window, the same
// as the bar button. With no window open it does nothing, so the next window does not open hidden by surprise.
function toggleRight() {
  if (!shared("forge.window")?.run) return;
  setShared("forge.right", !rightShown(shared("forge.right")));
}

// Closes the run window like its ×: forge.lastWindow keeps the run and the tab, and a cleared forge.window stops
// the reopen. The id can be stale (Herdr closes a window whose terminal ends).
function closeRunWindow() {
  const win = shared("forge.window");
  if (!win?.id) return;
  try {
    closeOverlay(win.id);
  } catch {
    // already closed
  }
  if (win.run) setShared("forge.lastWindow", { run: win.run, tab: win.tab ?? "graph" });
  setShared("forge.window", null);
  setShared("forge.preview", null);
  setShared("forge.closed", (shared("forge.closed") ?? 0) + 1);
  pendingOpen = null;
}

// Where a space is now: its first terminal's live folder, else where it was made.
function place(s, ps) {
  const tabs = new Set((s.tabs ?? []).map((c) => c.id));
  return ps.find((p) => tabs.has(p.tab) && p.cwd)?.cwd || s.folder;
}

// The folder a space works in: where most of its panes are (agent panes 2, shells 1). Its stored folder
// only breaks a tie or fills in for an empty space: a space made from one repo can live in another.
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

// Which one space a run belongs to: the space saved in run.json (forge start --space, an id or a name), else the
// one older runs recorded in shared "forge.spaces", else the space most in the run's folder (agent panes 2,
// shells 1, the space's own folder 1).
function ownerOf(f, sp, ps) {
  const saved = f.space ? sp.find((s) => s.id === f.space || s.name === f.space) : null;
  if (saved) return saved.id;
  const recorded = (shared("forge.spaces") ?? {})[f.dir];
  if (recorded && sp.some((s) => s.id === recorded)) return recorded;
  const inside = (cwd) => cwd === f.worktree || (cwd ?? "").startsWith(`${f.worktree}/`);
  let best = null, bestScore = 0;
  for (const s of sp) {
    const tabs = new Set((s.tabs ?? []).map((x) => x.id));
    const score = ps.filter((p) => tabs.has(p.tab) && inside(p.cwd)).reduce((n, p) => n + (p.status ? 2 : 1), 0) + (s.folder === f.worktree ? 1 : 0);
    if (score > bestScore) [best, bestScore] = [s.id, score];
  }
  return best;
}

// The sidebar's rail goes by its width.
function find(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const found = find(child, id);
    if (found) return found;
  }
  return null;
}
const narrow = () => (find(layout(), "sidebar")?.size?.px ?? Infinity) < 160;

export default class ForgeRuns extends View {
  init(_props, cx) {
    this.forge = [];
    this.renaming = null; // the run folder whose row shows the title box (Rename)
    this.renameIn = InputState.new({ placeholder: "Title" });
    this.renameIn.on("submit", (_e, cx) => this.saveRename(cx));
    this.renameIn.on("blur", (_e, cx) => { if (this.renaming) { this.renaming = null; cx.notify(); } });
    this.prev = null; // the last poll's state per run, for the notifications
    this.noticed = new Map(); // per run folder: the notices this mod has shown (or saw on its first poll)
    this.wasRunning = new Set(); // the runs whose last poll said "running", so a run that just ended still has its last nodes read
    this.nodePrev = new Map(); // per run folder: the last node statuses
    this.primed = false; // false until the first poll: that poll only records what is there
    this.openAt = shared("forge.open")?.at ?? null; // a request from before this mod loaded is not acted on
    this.startChatAt = shared("forge.startChat")?.at ?? null;
    this.startRunChatAt = shared("forge.startRunChat")?.at ?? null;
    this.rightAsked = null; // "<window id>:<right shown>" of the last reopen that followRight asked for
    this.chatViewAsked = null; // "<window id>:<chatView>" of the last reopen that followChatView asked for
    this.working = new Set();
    this.loadForge(cx);
    cx.timer.every(8000, (cx) => this.loadForge(cx));
    this.runsAgain = shared("forge.runsAgain") ?? null; // the remove-run popup bumps it after it removes a run
    cx.timer.every(2000, (cx) => {
      this.startChatRequested();
      this.startRunChatRequested();
      this.openRequested(cx);
      this.followWindow(cx);
      this.followRight();
      this.followChatView();
      const again = shared("forge.runsAgain") ?? null;
      if (again !== this.runsAgain) {
        this.runsAgain = again;
        this.forgeKey = null;
        this.loadForge(cx);
      }
    });
    // "forge-runs.close": ctrl-s then escape, sent by the which-key popup. One press closes a peek and the run
    // window: overlay.close closes the top dialog or popup (a peek is one), and it cannot tell if one was open.
    // The short wait lets the which-key popup close first, so overlay.close does not take that popup.
    cx.spawn(async (cx) => {
      for (;;) {
        const cmd = await nextCommand();
        if (cmd === "toggle-right") {
          // The short wait lets the which-key popup close first, so the new window opens on top.
          try {
            cx.timer.after(60, toggleRight);
          } catch {
            toggleRight();
          }
          continue;
        }
        if (cmd !== "close") continue;
        const closeAll = () => {
          run("overlay.close");
          closeRunWindow();
        };
        try {
          cx.timer.after(60, closeAll);
        } catch {
          closeAll();
        }
      }
    });
  }

  loadForge(cx) {
    cx.spawn(async (cx) => {
      const r = await exec(forgeBin(), ["runs", "--json"], { timeout: 20000 }).catch(() => null);
      if (r?.code !== 0) return;
      let next;
      try {
        next = JSON.parse(r.stdout);
      } catch {
        return; // a bad list: keep the last one and show nothing new
      }
      this.killOrphans(next);
      this.announce(next);
      await this.notices(next);
      await this.chatAlerts(next);
      this.primed = true;
      this.forge = next;
      this.publish();
      const key = JSON.stringify(next.map((f) => [f.dir, f.title, f.status, f.step, f.round, f.needsUser, f.branch, !!shared("forge.unread")?.[f.dir], this.working.has(f.dir)]));
      if (key === this.forgeKey) return;
      this.forgeKey = key;
      cx.notify();
    });
  }

  // Ends the Spaces terminals of runs that are no longer in `next` (a `forge remove` typed in a shell).
  // Only terminals with the forge.spaces label are ended, so no other terminal is.
  killOrphans(next) {
    const dirs = next.map((x) => x.dir);
    for (const a of orphans(terminals(), dirs)) hc(["kill", a]).catch(() => {});
  }

  // The open run window follows its chat: when the chat terminal changes (the chat opened, or its terminal ended),
  // reopen the window once, centered. Herdr closes a window whose terminal ends, so this also brings it back.
  // A click on a round does not change the terminal, so it does not reopen. Only the window's × stops this.
  followWindow(cx) {
    const win = shared("forge.window");
    if (!win?.run || this.following) return;
    this.following = true;
    cx.spawn(async () => {
      try {
        const f = this.forge.find((x) => x.dir === win.run);
        const now = shared("forge.window");
        if (now?.run !== win.run) return;
        if (!f) {
          // The run was removed: close its window, so it does not stay open. Not before the first list has loaded.
          if (this.primed) {
            closeRunWindow();
            if (shared("forge.lastWindow")?.run === win.run) setShared("forge.lastWindow", null);
          }
          return;
        }
        const term = await chatTerminal(f);
        if (term !== (now.terminal ?? null)) await openRunWindow(f, undefined, { timer: true, onlyRun: win.run });
      } finally {
        this.following = false;
      }
    });
  }

  // shared "forge.runs": the list with each run's owning space, for the agents list's forge groups.
  publish() {
    const sp = spaces(), ps = panes();
    const list = this.forge.map((f) => ({ dir: f.dir, ticket: f.ticket ?? f.id, title: f.title || f.ticket || f.id, space: ownerOf(f, sp, ps), status: statusWord(f), needsUser: Boolean(f.needsUser) }));
    const key = JSON.stringify(list);
    if (key === this.published) return;
    this.published = key;
    setShared("forge.runs", list);
  }

  // shared "forge.open" = {dir, tab, at}: another mod (the agents list, the Start dialog, cmd-escape) asks for a run window.
  openRequested(cx) {
    const o = shared("forge.open");
    if (!o?.at || o.at === this.openAt) return;
    const f = this.forge.find((x) => x.dir === o.dir);
    // A run started a moment ago is not in the list until the next poll: keep the request for up to 30 s.
    if (!f && Date.now() - o.at < 30_000) {
      if (!this.openWaiting) {
        this.openWaiting = true;
        this.loadForge(cx);
      }
      return;
    }
    this.openAt = o.at;
    this.openWaiting = false;
    if (f) openRunWindow(f, o.tab ?? "graph");
  }

  // shared "forge.startChat" = { space, cwd, at }: omarchy-new-menu asks to start a blank chat-only run
  // and open its tab. Runs here (not in the popup overlay) via global exec() so closing the menu does
  // not cancel it and we never touch an expired render cx.
  startChatRequested() {
    const req = shared("forge.startChat");
    if (!req?.at || req.at === this.startChatAt) return;
    this.startChatAt = req.at;
    if (!req.cwd) {
      notify({ title: "Forge Chat", body: "Active space has no folder.", level: "error" });
      return;
    }
    Promise.resolve().then(async () => {
      const bin = forgeBin();
      const startArgs = ["start", "--chat-only", "--json", ...(req.space ? ["--space", req.space] : [])];
      try {
        if (shared("forge.window")?.id) closeRunWindow();
        const r1 = await exec(bin, startArgs, { cwd: req.cwd, timeout: 30_000 });
        if (r1.code !== 0) {
          notify({ title: "Forge Chat", body: (r1.stderr || r1.stdout || "Could not start Forge chat").trim().slice(0, 300), level: "error" });
          return;
        }
        const { run: runDir, id } = JSON.parse(r1.stdout);
        setShared("forge.openChatTab", { run: runDir, id, at: Date.now() });
        setShared("forge.runsAgain", Date.now());
        const r2 = await exec(bin, ["chat", "--run", runDir, "--focus"], { cwd: req.cwd, timeout: 60_000 });
        if (r2.code !== 0) {
          notify({ title: "Forge Chat", body: (r2.stderr || r2.stdout || "Could not open Forge chat").trim().slice(0, 300), level: "error" });
        }
      } catch (err) {
        notify({ title: "Forge Chat", body: String((err?.message ?? err) || "Could not start Forge chat").trim().slice(0, 300), level: "error" });
      }
    });
  }

  // shared "forge.startRunChat" = { run, args, at }: forge-window's "Start a chat" button asks to run
  // `forge chat` here (not in the modal overlay) so closing/reopening the window never strands exec().
  startRunChatRequested() {
    const req = shared("forge.startRunChat");
    if (!req?.at || req.at === this.startRunChatAt || !req.run || !Array.isArray(req.args)) return;
    this.startRunChatAt = req.at;
    Promise.resolve().then(async () => {
      const r = await exec(forgeBin(), req.args, { timeout: 60_000 }).catch((e) => ({ code: 1, stderr: String(e?.message ?? e) }));
      const cur = shared("forge.chat");
      if (cur?.run === req.run && cur.at === req.at) {
        setShared("forge.chat", { run: req.run, state: r.code === 0 ? null : `error: ${(r.stderr || r.stdout || "").trim().slice(0, 200)}`, at: req.at });
      }
    });
  }

  // setShared re-renders every mod, so render calls this: a request in "forge.open" (the agents list,
  // the Start dialog, cmd-escape) or a tab change in "forge.window" (the window's tabs) acts at once, not on the
  // next 2 s tick. It runs after the frame, not inside it. A run not in the list yet is left to openRequested
  // on the timer, which loads the list first.
  sharedChanged() {
    if (checking()) return;
    this.startChatRequested();
    this.startRunChatRequested();
    const o = shared("forge.open");
    if (o?.at && o.at !== this.openAt) {
      const f = this.forge.find((x) => x.dir === o.dir);
      if (f) {
        this.openAt = o.at;
        openRunWindow(f, o.tab ?? "graph");
      }
      return;
    }
    this.followRight();
    this.followChatView();
  }

  // The open run window follows shared "forge.right" (the bar button, ctrl-s ]): a window that was opened with the
  // other choice opens again with the new layout, the same way a chat change does. sharedChanged calls this right
  // after the change, and the 2 s timer calls it as a backup. One request per window id and choice: the renders
  // before the new window is up do not ask again.
  followRight() {
    const win = shared("forge.window");
    const want = shared("forge.right");
    if (!rightDiffers(win, want)) return;
    const key = `${win.id}:${rightShown(want)}`;
    if (key === this.rightAsked) return;
    const f = this.forge.find((x) => x.dir === win.run);
    if (!f) return;
    this.rightAsked = key;
    openRunWindow(f, win.tab);
  }

  // The open run window follows shared "forge.chatView": a window with a live terminal that was opened with the
  // other chatView opens again with the new layout.
  followChatView() {
    const win = shared("forge.window");
    const want = shared("forge.chatView");
    if (!chatViewDiffers(win, want)) return;
    const key = `${win.id}:${chatViewOf(want)}`;
    if (key === this.chatViewAsked) return;
    const f = this.forge.find((x) => x.dir === win.run);
    if (!f) return;
    this.chatViewAsked = key;
    openRunWindow(f, win.tab);
  }

  // `ev` is an event from alerts.js: { title, extra, level, sound }. The toast has the event title and a body with the repos and the run title.
  // A click switches to the run's space, else to the active one: every notification needs an action, because
  // agent-notify sends only those to the system (while Herdr is not in front). An `action` argument replaces that click.
  // `ev.sound` is "done" or "blocked": it plays after the toast, unless sounds are off in settings.json.
  tell(f, ev, action = null) {
    const sp = spaces();
    const space = ownerOf(f, sp, panes()) ?? sp.find((s) => s.active)?.id ?? sp[0]?.id;
    const args = toastArgs(f, ev, ev.level, space);
    notify(action ? { ...args, action } : args);
    if (ev.sound) this.ding(ev.sound);
  }

  // Plays a sound when settings.json does not turn sounds off. A read or play error is ignored.
  async ding(sound) {
    try {
      const text = await readTextFile(`${appHome()}/settings.json`).catch(() => null);
      if (soundsEnabled(text)) playSound(sound);
    } catch {
      // no sound
    }
  }

  // Compare this poll with the last one. Never on the first poll, and never for a run seen for the first time.
  announce(next) {
    const snap = (f) => ({ status: f.status ?? null, needs: Boolean(f.needsUser) });
    // After a reload this.prev is empty: compare with the poll saved in shared state, so no event is lost.
    const saved = shared("forge.lastPoll");
    const prev = this.prev ?? (saved && typeof saved === "object" ? new Map(Object.entries(saved)) : null);
    this.wasRunning = new Set(prev ? [...prev].filter(([, v]) => v?.status === "running").map(([dir]) => dir) : []);
    this.prev = new Map(next.map((f) => [f.dir, snap(f)]));
    const keep = JSON.stringify(Object.fromEntries(this.prev));
    if (keep !== this.savedPoll) {
      this.savedPoll = keep;
      setShared("forge.lastPoll", Object.fromEntries(this.prev));
    }
    if (!prev) return;
    for (const f of next) {
      const was = prev.get(f.dir), now = this.prev.get(f.dir);
      if (!was) continue;
      if (now.needs && !was.needs) this.tell(f, runToast("needs"));
      if (now.status === "done" && was.status !== "done") this.tell(f, runToast("done"));
      if (now.status === "stopped" && was.status !== "stopped") this.tell(f, runToast("stopped"));
    }
  }

  // Each running run: its status (forge status --json). A notice it has, that this mod has not shown yet, is shown
  // once. The first poll only records the notices there are.
  async notices(next) {
    const first = !this.primed;
    for (const f of next) {
      if (f.status !== "running" && !this.wasRunning.has(f.dir)) continue;
      const r = await exec(forgeBin(), ["status", "--run", f.dir, "--json"], { timeout: 20000 }).catch(() => null);
      if (r?.code !== 0) continue;
      let st;
      let text = "";
      try {
        st = JSON.parse(r.stdout);
        text = String(st.notice ?? "").trim();
      } catch {
        continue;
      }
      this.nodeAlerts(f, st, first);
      if (f.status !== "running" || !text) continue;
      const seen = this.noticed.get(f.dir) ?? new Set();
      this.noticed.set(f.dir, seen);
      if (seen.has(text)) continue;
      seen.add(text);
      if (!first) this.tell(f, runToast("notice", text));
    }
    this.dropGone("forge.nodePoll", next);
  }

  // Removes the entries of runs that are no longer in `next` from a shared map keyed by run folder.
  dropGone(key, next) {
    const saved = shared(key);
    if (!saved || typeof saved !== "object") return;
    const dirs = new Set(next.map((x) => x.dir));
    const kept = Object.fromEntries(Object.entries(saved).filter(([dir]) => dirs.has(dir)));
    if (Object.keys(kept).length !== Object.keys(saved).length) setShared(key, kept);
  }

  // Node ends of one run: a toast and a sound when a node went to done or failed since the last poll. The new
  // snapshot is saved before the toast, so a reload does not show it twice. The first poll with nothing saved only records.
  nodeAlerts(f, st, first) {
    const snap = nodeSnapshot(st);
    const saved = shared("forge.nodePoll") ?? {};
    const prev = saved[f.dir] ?? this.nodePrev.get(f.dir) ?? null;
    this.nodePrev.set(f.dir, snap);
    setShared("forge.nodePoll", { ...saved, [f.dir]: snap });
    if (first && !saved[f.dir]) return;
    const ends = nodeEnds(prev, snap);
    if (!ends.length) return;
    const ev = nodeToast(ends, (id) => st.nodes.find((n) => n.id === id)?.title || id);
    this.tell(f, ev);
  }

  // Chat turns: a toast and a sound when a run's chat terminal goes to done or blocked. A new terminal gives no alert.
  // The status is saved before the toast, so a reload does not show it twice. The first poll only records.
  // The same turn end marks the run's chat as unread, unless the run's window is open.
  async chatAlerts(next) {
    const working = new Set();
    for (const f of next) {
      const addr = await chatTerminal(f);
      if (!addr) continue;
      const term = terminals().find((t) => t.address === addr);
      if (!term) continue;
      if (chatWorking(term.status)) working.add(f.dir);
      const saved = shared("forge.chatPoll") ?? {};
      const was = saved[f.dir];
      const prev = was?.terminal === addr ? was.status : null;
      setShared("forge.chatPoll", { ...saved, [f.dir]: { terminal: addr, status: term.status } });
      const kind = this.primed ? chatEvent(prev, term.status) : null;
      markUnread(f.dir, kind, shared("forge.window")?.run ?? null);
      if (!kind) continue;
      this.tell(f, chatToast(kind));
    }
    this.working = working;
    this.dropGone("forge.chatPoll", next);
    this.dropGone("forge.unread", next);
  }

  // Rename: `forge rename --run <dir> "<title>"` changes only the title this list shows (not the ticket or the folder).
  // A failure shows its error; a success reloads the list.
  saveRename(cx) {
    const dir = this.renaming;
    const title = this.renameIn.value().trim();
    this.renaming = null;
    cx.notify();
    if (!dir || !title) return;
    cx.spawn(async (cx) => {
      const r = await exec(forgeBin(), ["rename", "--run", dir, "--title", title], { timeout: 20000 }).catch((e) => ({ code: 1, stderr: String(e?.message ?? e) }));
      if (r.code !== 0) {
        notify({ title: "Forge: rename failed", body: String(r.stderr || r.stdout || "").trim().slice(0, 300), level: "error" });
        return;
      }
      this.forgeKey = null;
      this.loadForge(cx);
    });
  }

  // The header's "+": the Start dialog. You pick the space there, then open a run or start one in it. Each space
  // comes with its work folder.
  start() {
    const ps = panes();
    const list = spaces().map((s) => ({ id: s.id, name: s.name, folder: workFolder(s, ps) }));
    openOverlay({ mod: "forge-start", kind: "dialog", width: 540, height: 640, props: { spaces: list } });
  }

  row(f, t, owners, sp, collapsed) {
    const { mark, color, spin } = rowMark(f, this.working.has(f.dir), t);
    const word = statusWord(f);
    const open = shared("forge.window")?.run === f.dir;
    const owner = sp.find((s) => s.id === owners.get(f.dir));
    // Unread: the chat turn ended while this run's window was not open. The title is bright until you open the window.
    const unread = !open && !!shared("forge.unread")?.[f.dir];
    const head = `${f.title || f.ticket} · ${branchText(f, "no branch")} · ${word} · ${owner ? `space ${owner.name}` : "no space"}${spin ? " · chat working" : ""}${unread ? " · chat unread" : ""}${f.needsUser ? " · needs you: open the run window" : ""}`;
    // A workspace whose repos are on 2 or more branches lists each repo's branch on its own line (omarchy-tabs also uses \n in a tooltip).
    const tip = [head, ...branchLines(f)].join("\n");
    if (collapsed) {
      return div().id(`run-${f.dir}`).size(30).flex_none().flex().items_center().justify_center().border(1)
        .border_color(open ? t.accent : t.border).text_color(color).tooltip(tip)
        .hover((s) => s.bg(t.foreground + "14")).on_click(() => openRunWindow(f)).child(ico(mark, 14).when(spin, (e) => e.spin(900)));
    }
    return h_flex().id(`run-${f.dir}`).h(36).flex_none().px(8).gap(7).items_center().text_size(12)
      .text_color(open ? t.foreground : t.muted).when(open, (e) => e.bg(t.accent + "26").border_l(2).border_color(t.accent))
      .cursor_pointer().hover((s) => s.bg(t.foreground + "14").text_color(t.foreground))
      .tooltip(tip)
      .on_click((_e, cx) => {
        cx.stop_propagation();
        // With the menu open, a click closes it; otherwise it opens the run window.
        if (this.menuFor === f.dir) { this.menuFor = null; cx.notify(); return; }
        if (this.renaming !== f.dir) openRunWindow(f);
      })
      // Right-click: Rename and Remove, at the row's right end.
      .on_mouse_down("right", (_e, cx) => { this.menuFor = this.menuFor === f.dir ? null : f.dir; cx.notify(); })
      .child(div().flex_none().flex().items_center().text_color(color).child(ico(mark, 12).when(spin, (e) => e.spin(900))))
      .child(v_flex().flex_1().min_w(0)
        .child(this.renaming === f.dir
          ? div().h(20).px(4).flex().items_center().rounded(4).border_1().border_color(t.accent).bg(t.background)
            .on_key_down((e, cx) => { if (e.key === "escape") { cx.stop_propagation(); this.renaming = null; cx.notify(); } })
            .child(Input.new(this.renameIn).h_full().text_size(12))
          : div().truncate().when(unread, (e) => e.text_color(t.foreground)).child(f.title || f.ticket))
        .child(div().truncate().text_size(10.5).text_color(t.dim).child(`${branchText(f, "no branch")} · ${word}`)))
      .children(this.menuItems(f, t));
  }

  // The row's right end: empty, or (after a right-click) Rename and Remove (Remove opens the
  // remove-run popup). The row icon and the tooltip show the state.
  menuItems(f, t) {
    const link = (id, text, color, tip, act) => div().id(id).flex_none().px(4).rounded(4).text_size(10.5).text_color(color)
      .hover((s) => s.bg(t.foreground + "14").text_color(t.foreground)).tooltip(tip)
      .on_click((_e, cx) => { cx.stop_propagation(); act(cx); }).child(text);
    if (this.menuFor === f.dir) return [
      link(`run-rename-${f.dir}`, "rename", t.muted, "Change the title this list shows", (cx) => {
        this.menuFor = null;
        this.renaming = f.dir;
        this.renameIn.set_value(f.title || f.ticket);
        this.renameIn.focus();
        cx.notify();
      }),
      link(`run-remove-${f.dir}`, "remove", t.blocked, "Remove this run (asks first)", (cx) => {
        this.menuFor = null;
        cx.notify();
        openOverlay({ mod: "remove-run", kind: "dialog", width: 560, height: 480, props: { dir: f.dir, ticket: f.ticket } });
      }),
    ];
    return [];
  }

  render() {
    Promise.resolve().then(() => this.sharedChanged());
    const t = theme();
    const collapsed = narrow();
    const sp = spaces(), ps = panes();
    const owners = new Map(this.forge.map((f) => [f.dir, ownerOf(f, sp, ps)]));
    const plus = div().id("runs-new").size(22).flex_none().flex().items_center().justify_center().rounded(0).border(1).border_color(t.foreground + "00")
      .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground)).on_click((_e, cx) => { cx.stop_propagation(); this.start(); })
      .tooltip("Forge: start a run (pick the space in the dialog)")
      .child(svg("mods/omarchy-chrome/plus.svg").size(14));
    // The gear: the model and the effort of each forge role (the forge-models dialog). They hold for every run.
    const gear = div().id("runs-models").size(22).flex_none().flex().items_center().justify_center().rounded(0).border(1).border_color(t.foreground + "00")
      .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground))
      .on_click((_e, cx) => { cx.stop_propagation(); openOverlay({ mod: "forge-models", kind: "dialog", width: 680, height: 640, props: {} }); })
      .tooltip("Forge: the agent, model, and effort of each role, for every run")
      .child(svg("mods/omarchy-chrome/settings.svg").size(13));
    const st = shared("sidebar.folded") ?? {};
    const folded = !collapsed && st.runs === true;
    const flip = (_e, cx) => {
      const next = { ...st };
      if (folded) delete next.runs;
      else next.runs = true;
      setShared("sidebar.folded", next);
      // Resize the runs pane now, with the same sizes that omarchy-chrome/fold.js uses, so the click redraws at once.
      run("layout.resize", next.runs ? { id: "runs", px: 50 } : { id: "runs", weight: 1 });
      cx?.notify();
    };
    return v_flex().size_full().min_h(0).bg(t.chrome).pt(10).text_size(12)
      .child(h_flex().id("runs-head").h(26).flex_none().when(collapsed, (el) => el.justify_center()).when(!collapsed, (el) => el.pl(18).pr(10).justify_between().cursor_pointer().on_click(flip)).items_center().text_size(11).text_color(t.dim)
        .when(!collapsed, (el) => el.child(h_flex().items_center().gap(6)
          .child(ico(folded ? "chevron-right" : "chevron-down", 11))
          .child(ico("forge", 14))
          .child(`Forge's ${this.forge.length}`)))
        // The narrow sidebar has room for one button: the plus.
        .child(collapsed ? plus : h_flex().flex_none().gap(2).items_center().child(gear).child(plus)))
      .when(!folded, (el) => el.child(v_flex().id("runs-list").flex_1().min_h(0).px(collapsed ? 0 : 10).pt(6).pb(10).gap(collapsed ? 6 : 2).when(collapsed, (el) => el.items_center()).overflow_y_scrollbar().mode("always")
        .when(!this.forge.length && !collapsed, (el) => el.child(div().px(8).text_size(12).text_color(t.dim).child("No runs. Use + to start one.")))
        .children(this.forge.map((f) => this.row(f, t, owners, sp, collapsed)))));
  }
}
