// forge-window: one part of a forge run window. props.part picks it:
//   "bar":    the run title, the branch, the status of the shown round in words, the notice, Resume (when the round
//             is stopped), Hide panel or Show panel (shared "forge.right", one choice for every run), and close.
//   "right":  the tabs row (Graph | Pull request | References) and, below it, the view of the shown tab as a nested view
//             (graph, Prs or Refs). A tab click switches the nested view in place and opens no window. The first tab
//             comes from the layout prop tab. The bar and graph keep the last status in shared "forge.status", so a
//             reopened window shows it at once. The chat state lives in shared "forge.chat".
//   "graph":  the state machine of the shown round (graph.js): one box for each node kind, and each loop as an arrow that goes back. A click on a box with more than one node lists its nodes. A click on a running box opens its terminal in a forge peek dialog (openForgePeek). Its top left has
//             the round button ("Round n of total"): a click opens the rounds, newest first. A click on a row writes
//             round in shared "forge.window". The shown round has a mark.
//   "chat-head": the strip above the live chat terminal: "Chat", the terminal address, "Open in tab" / "Go to tab", and
//             "Handoff" (two clicks: it asks `forge handoff --run <dir>` through shared "forge.handoffRun", which forge-runs runs).
//   "agent":  the chat area, when the run has no live chat terminal (forge-runs shows the terminal instead): a centered
//             "Start a chat" button (`forge chat --run <dir>`), for an old run too. A new run also has a box
//             for claude parameters, for example `--model fable`: the button, or Enter in the box, passes them after "--", and the box
//             first shows the ones that the chat keeps in chat.json. A run with no saved session shows the agent pills; a run whose
//             chat.json keeps a session locks the agent (no pills) and shows Handoff, which clears the session so the agent can change.
//   "output": the output file of a finished box (a click on it opens a modal dialog on top of the run window, outputOverlay
//             in graph.js): the title and the path, then the file
//             as text (a .md file as markdown with each line break kept, any other file as a code block). It re-reads the file every 8 s.
// The data is `forge status --run <dir> [--round <n>] --json`. It loads on the 8 s timer of the old forge mod, on a
// change of the run folder, and when the shown round changes. The window does not move: every part stops presses.
import { View, div, svg, PathBuilder } from "gpui-kit";
import { v_flex, h_flex, Popover, TextView, TextareaState, Textarea } from "gpui-base";
import { props, theme, panes, closeOverlay, openOverlay, exec, home, shared, setShared, notify, run, settings, watchFolder, readTextFile } from "herdr";
import { GRAPH_DEFAULTS, boxBorder, boxPadY, layoutMachine, machineSubLine, kindName, subLine, statusWords, cap, fenced, hardBreaks, isMarkdown, opensOutput, outputOverlay, OUTPUT_MAX } from "./graph.js";
// Copies of ../prs and ../forge-refs: Herdr loads no file outside the mod folder. Edit the source, then copy (test/copies.test.mjs).
import Prs from "./prs/main.js";
import { busyLive } from "./prs/model.js";
import Refs from "./forge-refs/main.js";
import { tabClick, tabName, rightChange } from "./tabs.js";
import { chatLabel, chatArgs, keptParams, keptAgent, keptSession, chatAgentOptions, handoffLabel } from "./chat.js";
import { keptStatus, statusSlot } from "./status.js";

// A forge terminal opens in the forge-peek dialog: the run title on top (mod forge-peek), the terminal below. A modal
// dialog dims the rest and takes the keyboard. One at a time: shared "forge.peek" = { id, terminal } holds the open
// one (the output dialog of a finished node takes the same slot, see openOutput). A copy of the same function is in
// omarchy-agents/main.js (a mod loads no file outside its folder).
function openForgePeek(terminal) {
  const old = shared("forge.peek");
  if (old?.id) {
    try {
      closeOverlay(old.id);
    } catch {
      // already closed
    }
  }
  const id = openOverlay({ kind: "dialog", modal: true, width: 0.7, height: 0.75, layout: { type: "column", background: "chrome", children: [
    { type: "block", size: { px: 32 }, content: { mod: "forge-peek", props: { terminal } } },
    { type: "block", size: { weight: 1 }, content: { terminal } },
  ] } });
  setShared("forge.peek", { id, terminal });
}

// A Lucide icon from omarchy-chrome/; it takes the text color of its parent.
const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();

const forgeBin = () => `${home()}/.local/bin/forge`;
const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);
// Herdr's zoom scales the px we give and paint_path geometry, not on_size_change sizes (see the old forge mod).
const zoomOf = (s) => (Number(s?.zoom) > 0 ? Number(s.zoom) : 1);
const DATA_PARTS = new Set(["bar", "graph"]);
const SOURCE_WORD = { qa: "Q and A", pr: "pull request", user: "you" };
const HEAD_H = GRAPH_DEFAULTS.headH;

const capWord = (s) => (s ? s[0].toUpperCase() + s.slice(1) : "");
const cut = (s, n) => (s.length > n ? `${s.slice(0, n)}…` : s);
const statusColor = (t, s) => (s === "done" ? t.done : s === "running" ? t.working : s === "failed" || s === "stopped" ? t.blocked : s === "waiting" ? t.accent : t.input);

// The round the window shows, or null for the newest one.
const shownRound = (p) => {
  const w = shared("forge.window");
  return w?.run === p.run && Number(w.round) > 0 ? Number(w.round) : null;
};

// Writes one field of shared "forge.window" when that window shows this run. The sidebar sees it on its next render.
function patchWindow(p, patch) {
  const win = shared("forge.window");
  if (win?.run === p.run) setShared("forge.window", { ...win, ...patch });
}

// The arrow head of an edge that ends at `end` and comes from `before` (screen px). The line stops at `stop`.
function arrowHead(end, before, head) {
  const dx = end.x - before.x;
  const dy = end.y - before.y;
  const len = Math.hypot(dx, dy) || 1;
  const d = { x: dx / len, y: dy / len };
  const side = { x: -d.y, y: d.x };
  const w = head * 0.55;
  return {
    stop: { x: end.x - d.x * head * 0.8, y: end.y - d.y * head * 0.8 },
    tri: [
      [end.x, end.y],
      [end.x - d.x * head + side.x * w, end.y - d.y * head + side.y * w],
      [end.x - d.x * head - side.x * w, end.y - d.y * head - side.y * w],
    ],
  };
}

// The zoom that shows the whole graph in a window of W x H px, and the offset that centres it.
function fitView(L, W, H) {
  const pad = 24;
  const z = Math.max(0.2, Math.min(1.2, (W - 2 * pad) / L.width, (H - 2 * pad) / L.height));
  return { z, ox: (W - L.width * z) / 2, oy: (H - L.height * z) / 2 };
}

// forge status for one run folder and round (the newest round when round is null).
async function fetchStatus(dir, round) {
  const args = ["status", "--run", dir, ...(round ? ["--round", String(round)] : []), "--json"];
  const r = await exec(forgeBin(), args, { timeout: 30_000 }).catch((e) => ({ code: 1, stdout: "", stderr: String(e) }));
  if (r.code !== 0) return { error: (r.stderr || r.stdout || "forge status failed").trim().slice(0, 300) };
  try {
    return { st: JSON.parse(r.stdout) };
  } catch {
    return { error: "forge status printed no JSON" };
  }
}

export default class ForgeWindow extends View {
  init(_p, cx) {
    this.own = _p ?? props() ?? {};
    Object.assign(this, { st: null, error: null, removed: false, loadGen: 0, loadedRound: null, busy: false, roundsOpen: false, views: {}, cur: null,
      size: { width: 640, height: 420 }, zoom: 1, drag: null, dragged: false, lay: null, layFor: null, slotKey: null });
    const p = this.given();
    if (p.part === "chat-head") return;
    if (p.part === "right") {
      this.tab = tabName(p.tab);
      this.entity = this.make(cx, this.tab, false);
      this.releaseStaleLock(p.run);
      cx.timer.every(4000, (cx) => { this.releaseStaleLock(p.run); cx.notify(); });
      return;
    }
    if (p.run && DATA_PARTS.has(p.part)) this.st = keptStatus(shared("forge.status"), p.run, shownRound(p));
    if (p.part === "output") {
      // The output dialog reads its file on open and every 8 s while it is open.
      this.out = null;
      this.loadFile(cx);
      cx.timer.every(8000, (cx) => this.loadFile(cx));
      return;
    }
    if (p.part === "agent") {
      this.chatAgent = "";
      this.chatAgents = [];
      this.chatDefaultAgent = "";
      this.chatAgentTouched = false;
      this.chatSession = ""; // the saved session of chat.json: it locks the agent until a handoff clears it
      this.confirmHandoff = false;
      this.handingOff = false;
      // The parameter box of the chat. An old run has none: its chat.json is not in the run folder.
      this.chatForm = TextareaState.new({ placeholder: "--model <name> --effort <level>", rows: 1 });
      this.chatForm.set_auto_grow(1, 3);
      // Enter in the box starts the chat, the same as a click on the button.
      this.chatForm.on("submit", (_e, cx) => this.openChat(cx));
      this.loadChatAgentConfig(cx);
      if (p.run && !p.old) this.loadChatParams(cx, p.run);
      return;
    }
    if (!p.run || !DATA_PARTS.has(p.part)) return;
    this.load(cx);
    cx.timer.every(8000, (cx) => this.load(cx));
    this.watch(cx);
  }

  // The box first shows the parameters that the chat of the run keeps. Text that the user typed meanwhile stays.
  // The saved session of chat.json locks the agent; a handoff clears it, and then this runs again.
  loadChatParams(cx, run, reset = false) {
    if (reset) this.chatAgentTouched = false;
    cx.spawn(async (cx) => {
      const text = await readTextFile(`${run}/chat.json`).catch(() => null);
      const kept = keptParams(text);
      const agent = keptAgent(text);
      const session = keptSession(text);
      let changed = false;
      if (kept && !this.chatForm.value()) {
        this.chatForm.set_value(kept);
        changed = true;
      } else if (reset && !kept && this.chatForm.value()) {
        this.chatForm.set_value("");
        changed = true;
      }
      if (!this.chatAgentTouched && agent !== this.chatAgent) {
        this.chatAgent = agent;
        changed = true;
      }
      if (session !== this.chatSession) {
        this.chatSession = session;
        changed = true;
      }
      if (changed) {
        try { cx.notify(); } catch {}
      }
    });
  }

  loadChatAgentConfig(cx) {
    cx.spawn(async (cx) => {
      const r = await exec(forgeBin(), ["settings", "--json"], { cwd: home(), timeout: 15_000 }).catch(() => null);
      if (!r || r.code !== 0) return;
      try {
        const s = JSON.parse(r.stdout);
        if (Array.isArray(s?.agents)) this.chatAgents = s.agents.filter((a) => typeof a === "string" && a);
        this.chatDefaultAgent = String(s?.agentsFile?.roles?.chat || s?.agentsFile?.default || "").trim();
        try { cx.notify(); } catch {}
      } catch {
        // leave defaults empty so Start a chat still works
      }
    });
  }

  // The props of this view: the ones init got (a nested view has no props() of its own), else the window props.
  given() {
    return this.own ?? props() ?? {};
  }

  // The nested view of one tab. reset asks the Pull request view to start clean.
  make(cx, tab, reset) {
    const p = this.given();
    let Class;
    let args;
    if (tab === "pr") {
      Class = Prs;
      args = { run: p.run, ...(reset ? { reset: true } : {}) };
    } else if (tab === "refs") {
      Class = Refs;
      args = { run: p.run, worktree: p.worktree, ...(p.old ? { old: true } : {}) };
    } else {
      Class = ForgeWindow;
      args = { part: "graph", run: p.run };
    }
    return cx.new(Class, args);
  }

  // A tab click: swap the nested view in place. No window opens or closes.
  switchTab(cx, patch) {
    const ch = rightChange(this.tab, patch);
    if (!ch) return;
    try { this.entity.release(); } catch {}
    this.tab = ch.tab;
    this.entity = this.make(cx, ch.tab, ch.reset);
    patchWindow(this.given(), { tab: ch.tab });
    cx.notify();
  }

  // ---------------------------------------------------------------- data

  load(cx) {
    const p = this.given();
    if (!p.run) return;
    const round = shownRound(p);
    const g = ++this.loadGen;
    this.loadedRound = round;
    cx.spawn(async (cx) => {
      const r = await fetchStatus(p.run, round);
      if (g !== this.loadGen) return;
      // A failed load with no run.json: the run folder is gone.
      const removed = Boolean(r.error) && (await readTextFile(`${p.run}/run.json`).catch(() => "")) === null;
      const before = JSON.stringify([this.st, this.error, this.removed]);
      if (r.st) this.st = r.st;
      if (r.st) {
        const slot = statusSlot(p.run, round, r.st);
        const k = JSON.stringify(slot);
        if (k !== this.slotKey) {
          this.slotKey = k;
          setShared("forge.status", slot);
        }
      }
      this.error = r.error ?? null;
      this.removed = removed;
      if (JSON.stringify([this.st, this.error, this.removed]) !== before) cx.notify();
    });
  }

  // One watch per part: a change under the run folder reloads the status at once.
  watch(cx) {
    const dir = this.given().run;
    cx.spawn(async (cx) => {
      for (;;) {
        try {
          await watchFolder(dir);
        } catch {
          return; // the 8 s timer still refreshes
        }
        this.load(cx);
      }
    });
  }

  // The output file: read on open and every 8 s. The end of the file is read (tail), so a big file shows its end, and
  // wc tells whether it was cut. A file that cannot be read (tail fails) is shown as missing. Only a change is drawn.
  async loadFile(cx) {
    const file = String(this.given().file ?? "");
    let next = { missing: true };
    if (file) {
      const tail = await exec("/usr/bin/tail", ["-c", String(OUTPUT_MAX), file], { timeout: 15_000 }).catch(() => null);
      if (tail?.code === 0) {
        const size = await exec("/usr/bin/wc", ["-c", file], { timeout: 15_000 }).catch(() => null);
        const total = size?.code === 0 ? Number(String(size.stdout).trim().split(/\s+/)[0]) : NaN;
        next = { missing: false, text: String(tail.stdout ?? ""), cut: total > OUTPUT_MAX };
      }
    }
    const same = this.out && this.out.missing === next.missing && this.out.text === next.text && this.out.cut === next.cut;
    if (same) return;
    this.out = next;
    cx.notify();
  }

  // A click on a finished box: its output file in a modal dialog on top of the run window (outputOverlay). It takes the
  // slot of the forge peek, shared "forge.peek" = { id, file }: one forge dialog at a time is over the run window, and
  // cmd-escape (forge-close) closes it first.
  openOutput(n) {
    const old = shared("forge.peek");
    if (old?.id) {
      try {
        closeOverlay(old.id);
      } catch {
        // already closed
      }
    }
    const id = openOverlay(outputOverlay(n));
    setShared("forge.peek", { id, file: n.output });
  }

  // Esc closes the output dialog without its × button: clear shared "forge.peek" then too, when it names this dialog.
  async close(_cx) {
    const p = this.given();
    if (p.part === "output" && p.overlay && shared("forge.peek")?.id === p.overlay) setShared("forge.peek", null);
  }

  // ---------------------------------------------------------------- actions

  // Resume the stopped run: forge resume --run <dir>.
  resume(cx) {
    const p = this.given();
    if (this.busy || !p.run) return;
    this.busy = true;
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(forgeBin(), ["resume", "--run", p.run], { timeout: 120_000 }).catch((e) => ({ code: 1, stdout: "", stderr: String(e) }));
      this.busy = false;
      const said = (r.stderr || r.stdout || "").trim().slice(0, 400);
      notify({ title: "Forge: resume", body: r.code === 0 ? "The run continues." : said || "Resume failed.", level: r.code === 0 ? "success" : "error" });
      this.load(cx);
      cx.notify();
    });
  }

  // Start (or reuse) the run chat: forge chat --run <dir>, and for a new run the words of the parameter box
  // after "--". forge-runs shows its terminal once chat.json names it.
  openChat(cx) {
    const p = this.given();
    const now = Date.now();
    if (!p.run || chatLabel(shared("forge.chat"), p.run, now).opening || handoffLabel(shared("forge.handoff"), p.run, now).running) return;
    const at = now;
    // A saved session keeps its own agent: forge resumes it, so no --agent is passed.
    const args = chatArgs(p.run, this.chatForm?.value() ?? "", p.old === true, this.chatSession ? "" : this.chatAgent);
    setShared("forge.chat", { run: p.run, state: "opening", at });
    setShared("forge.startRunChat", { run: p.run, args, at });
    cx.notify();
  }

  // Hand the chat off: `forge handoff --run <dir>`, run by forge-runs (shared "forge.handoffRun"), not here: the run
  // window is a modal overlay that closes and reopens. shared "forge.handoff" shows the state to every part.
  handoff(cx, p) {
    if (!p.run || p.old || handoffLabel(shared("forge.handoff"), p.run, Date.now()).running) return;
    const at = Date.now();
    this.confirmHandoff = false;
    setShared("forge.handoff", { run: p.run, state: "running", at });
    setShared("forge.handoffRun", { run: p.run, at });
    try { cx.notify(); } catch {}
  }

  // The Handoff button with its inline confirm: the first click asks "Confirm handoff?" (with Cancel, and it falls back
  // after 8 s), so one stray click never ends a live session. The second click runs it. Not shown for an old run.
  handoffButton(t, p, id) {
    const h = handoffLabel(shared("forge.handoff"), p.run, Date.now());
    const chip = (bid) => div().id(bid).flex_none().h(22).px(7).flex().items_center().rounded(5).border_1().text_size(11);
    if (h.running) return chip(id).border_color(t.border).bg(t.background).text_color(t.dim).child("Handing off…");
    if (this.confirmHandoff) {
      return h_flex().id(`${id}-confirm`).flex_none().gap(4).items_center()
        .child(chip(id).border_color(t.blocked).bg(t.background).text_color(t.blocked).cursor_pointer()
          .hover((s) => s.bg(t.hover)).tooltip("Run forge handoff for this run now")
          .on_click((_e, cx) => { cx.stop_propagation(); this.handoff(cx, p); })
          .child("Confirm handoff?"))
        .child(chip(`${id}-cancel`).border_color(t.border).bg(t.background).text_color(t.muted).cursor_pointer()
          .hover((s) => s.bg(t.hover).text_color(t.foreground))
          .on_click((_e, cx) => { cx.stop_propagation(); this.confirmHandoff = false; cx.notify(); })
          .child("Cancel"));
    }
    return chip(id).border_color(t.border).bg(t.background).text_color(t.muted).cursor_pointer()
      .hover((s) => s.bg(t.hover).text_color(t.foreground))
      .tooltip("Hand off this chat: forge saves it, so the next chat can use another agent")
      .on_click((_e, cx) => {
        cx.stop_propagation();
        this.confirmHandoff = true;
        try {
          cx.timer.after(8000, (cx2) => {
            if (!this.confirmHandoff) return;
            this.confirmHandoff = false;
            try { cx2.notify(); } catch {}
          });
        } catch {
          // no timer: Cancel still works
        }
        cx.notify();
      })
      .child("Handoff");
  }

  // ---------------------------------------------------------------- view

  render(cx) {
    const t = theme();
    this.zoom = zoomOf(settings());
    const p = this.given();
    if (p.part === "chat-head") return this.chatHead(t, p);
    if (p.part === "right") return this.right(t, p, cx);
    if (p.part === "agent") return this.agent(t, p, cx);
    if (p.part === "output") return this.output(t, p);
    if (!p.run || !DATA_PARTS.has(p.part)) return div();
    // A click on another round (shared "forge.window".round) loads that round's status.
    if (shownRound(p) !== this.loadedRound) this.load(cx);
    if (p.part === "bar") return this.bar(t, p);
    return this.graph(t, p);
  }

  // The header strip above the live chat terminal on the left side of the run window: "Chat" and the terminal address
  // on the left; "Open in tab" / "Go to tab" and "Handoff" on the right. A failed handoff shows its error in place of the address.
  chatHead(t, p) {
    const existingPane = p.terminal ? panes().find((x) => x.terminal === p.terminal) : null;
    const h = handoffLabel(shared("forge.handoff"), p.run, Date.now());
    const openInTab = (_e, cx) => {
      cx.stop_propagation();
      if (!p.terminal) return;
      const win = shared("forge.window");
      if (win?.id) {
        try { closeOverlay(win.id); } catch {}
        setShared("forge.window", null);
        setShared("forge.closed", (shared("forge.closed") ?? 0) + 1);
      }
      if (existingPane) {
        run("tab.select", { id: existingPane.tab });
        return;
      }
      run("terminal.keep", { terminal: p.terminal });
    };
    return h_flex().id("fw-chat-head").size_full().px(10).gap(8).items_center().bg(t.chrome).border_b(1).border_color(t.border).text_size(12)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(div().flex_none().font_semibold().text_color(t.foreground).child("Chat"))
      .child(div().id("fw-chat-note").flex_1().min_w(0).truncate().text_size(11).text_color(h.error ? t.blocked : t.dim)
        .tooltip(h.error ?? "").child(h.error ?? (p.terminal ? String(p.terminal) : "")))
      .when(Boolean(p.terminal), (e) => e.child(
        div().id("fw-chat-tab").flex_none().h(22).px(7).flex().items_center().rounded(5)
          .border_1().border_color(t.border).bg(t.background).text_size(11).text_color(t.muted)
          .cursor_pointer().hover((s) => s.bg(t.hover).text_color(t.foreground))
          .tooltip(existingPane ? "Switch to this chat's tab" : "Open this chat as a tab (also visible on iOS)")
          .on_click(openInTab)
          .child(existingPane ? "Go to tab" : "Open in tab")
      ))
      .when(Boolean(p.run) && p.old !== true, (e) => e.child(this.handoffButton(t, p, "fw-chat-handoff")));
  }

  // The output dialog of a finished box: a header with the title, the path (dim, cut), and a close button; below it the
  // file as text in a scrolling area. Until the first read it shows Loading.
  output(t, p) {
    const file = String(p.file ?? "");
    const o = this.out;
    const head = h_flex().id("fw-out-head").h(38).flex_none().px(12).gap(10).items_center().bg(t.chrome).border_b(1).border_color(t.border)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(v_flex().flex_1().min_w(0)
        .child(div().min_w(0).truncate().font_semibold().text_size(12.5).child(String(p.title || file)))
        .child(div().min_w(0).truncate().text_size(11).text_color(t.dim).tooltip(file).child(file)))
      .child(div().id("fw-out-close").flex_none().w(26).h(26).flex().items_center().justify_center().rounded(6).text_color(t.muted).cursor_pointer()
        .hover((s) => s.bg(t.hover).text_color(t.foreground)).tooltip("Close (esc)")
        .on_click(() => {
          if (shared("forge.peek")?.id === p.overlay) setShared("forge.peek", null);
          closeOverlay(p.overlay);
        }).child(ico("x", 14)));
    let body;
    if (!o) body = div().text_color(t.dim).child("Loading…");
    else if (o.missing) body = div().text_color(t.blocked).child(`The file is not there: ${file}`);
    else {
      body = v_flex().min_w(0).gap(8)
        .when(o.cut, (e) => e.child(div().text_size(11).text_color(t.blocked).child("This file was cut: only its last 400,000 bytes are shown.")))
        .child(TextView.markdown("fw-out-md", isMarkdown(file) ? hardBreaks(o.text) : fenced(o.text)).selectable());
    }
    return v_flex().id("fw-output").size_full().min_h(0).bg(t.background).text_color(t.foreground)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(head)
      .child(div().id("fw-out-body").flex_1().min_h(0).overflow_y_scrollbar().p(14).text_size(12).child(body));
  }

  button(t, id, label, onClick, primary = false) {
    const on = !this.busy;
    return div().id(id).h(26).px(10).flex().flex_none().items_center().rounded(6).text_size(12)
      .bg(primary && on ? t.solid : t.raised).text_color(primary && on ? t.solid_foreground : on ? t.foreground : t.dim)
      .when(on, (e) => e.cursor_pointer().hover((s) => s.bg(primary ? t.solid : t.hover)).on_click((_e, cx) => onClick(cx)))
      .child(label);
  }

  note(t, text) {
    return div().size_full().flex().items_center().justify_center().p(20).text_color(t.dim).child(text);
  }

  // The chat area, shown where the chat terminal would be (no live chat): a title, one line, and the Start a chat
  // button, also for an old run. A new run has the parameter box left of the button and a caption below them. An error
  // takes the place of the caption. With no saved session the agent pills let you pick the harness; with a saved session
  // (chat.json) the agent is locked: no pills, a line that names it, and a Handoff button that clears the session.
  agent(t, p, cx) {
    const c = chatLabel(shared("forge.chat"), p.run, Date.now());
    const opening = c.opening;
    const h = handoffLabel(shared("forge.handoff"), p.run, Date.now());
    // A finished handoff changed chat.json: read it again, so the agent pills come back.
    if (this.handingOff && !h.running) {
      this.handingOff = false;
      if (p.run && !p.old) this.loadChatParams(cx, p.run, true);
    }
    this.handingOff = h.running;
    const error = c.error || h.error;
    const failed = Boolean(error);
    const withBox = !p.old && Boolean(this.chatForm);
    const locked = !p.old && Boolean(this.chatSession);
    const agents = this.chatAgents ?? [];
    const opts = agents.length > 0
      ? chatAgentOptions(agents, this.chatDefaultAgent, this.chatAgent)
      : [];
    const agentRow = !locked && opts.length > 0
      ? h_flex().id("fw-chat-agents").gap(6).items_center().justify_center()
          .child(div().text_size(11).text_color(t.dim).child("Agent"))
          .children(opts.map((opt) => {
            const active = opt.value === this.chatAgent || (opt.value === "" && this.chatAgent === this.chatDefaultAgent);
            return div().id("fw-chat-agent-" + (opt.value || "default")).h(24).px(10).flex().flex_none().items_center().rounded(12).border_1().text_size(11.5).cursor_pointer()
              .when(active, (e) => e.border_color(t.accent).bg(t.raised).text_color(t.foreground).font_semibold())
              .when(!active, (e) => e.border_color(t.border).bg(t.background).text_color(t.muted).hover((s) => s.bg(t.hover).text_color(t.foreground)))
              .on_click((_e, cx) => {
                this.chatAgentTouched = true;
                this.chatAgent = opt.value;
                cx.notify();
              })
              .child(opt.label);
          }))
      : null;
    const lockedRow = locked
      ? h_flex().id("fw-chat-locked-row").gap(8).items_center().justify_center()
          .child(div().id("fw-chat-locked").text_size(11.5).text_color(t.muted).text_center()
            .child(`Resume ${this.chatAgent || this.chatDefaultAgent || "saved"} session`))
          .child(this.handoffButton(t, p, "fw-agent-handoff"))
      : null;
    const busy = opening || h.running;
    const start = div().id("fw-chat").h(32).px(16).flex().flex_none().items_center().rounded(6).text_size(12.5)
      .bg(t.solid).text_color(t.solid_foreground)
      .when(busy, (x) => x.opacity(0.5))
      .when(!busy, (x) => x.cursor_pointer().hover((s) => s.opacity(0.9)).on_click((_e, cx) => this.openChat(cx)))
      .child(opening ? "Starting…" : "Start a chat");
    return v_flex().id("fw-agent").size_full().min_h(0).items_center().justify_center().gap(14).px(24).bg(t.background).text_color(t.foreground)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(v_flex().items_center().gap(4)
        .child(div().text_size(14).font_semibold().child("Chat with this run"))
        .child(div().text_size(11.5).text_color(t.dim).text_center().child("Your configured agent, with this run as context.")))
      .when(Boolean(agentRow), (e) => e.child(agentRow))
      .when(Boolean(lockedRow), (e) => e.child(lockedRow))
      .child(withBox
        ? h_flex().id("fw-chat-row").w_full().max_w(460).gap(8).items_center()
          .child(div().id("fw-chat-params").flex_1().min_w(0).px(10).py(6).rounded(6).border_1().border_color(t.input).bg(t.background)
            .child(Textarea.new(this.chatForm).text_size(12)))
          .child(start)
        : start)
      .when(failed || withBox, (e) => e.child(div().w_full().max_w(460).text_size(11).text_color(failed ? t.blocked : t.dim).text_center()
        .child(failed ? error : "agent parameters · kept for the next start")));
  }

  // The bar: the run title, the branch, the status in words, the stop reason or the notice (one line each, the full text
  // in the tooltip), Resume (stopped only), settings gear, panel toggle, and close.
  bar(t, p) {
    const st = this.st;
    const title = st?.run?.title || p.title || st?.run?.id || "";
    // A failed load means the status in st is old: it is not shown as live.
    const stale = Boolean(this.error);
    const color = st && !stale && !st.run?.old ? statusColor(t, st.status) : t.dim;
    const words = this.removed ? "This run was removed" : stale ? "Status unavailable" : st ? statusWords(st) : "Loading…";
    // The stop reason of a stopped round. It wins over the notice.
    const reason = !this.removed && !stale && st && !st.run?.old && st.status === "stopped" ? String(st.stopReason ?? "").trim() : "";
    const second = reason
      ? div().id("fw-reason").flex_1().min_w(0).truncate().text_size(11.5).text_color(t.dim).tooltip(reason).child(reason)
      : st?.notice ? div().id("fw-notice").flex_1().min_w(0).truncate().text_size(11.5).text_color(t.accent).tooltip(st.notice).child(st.notice) : null;
    const titleEl = div().min_w(0).truncate().font_semibold().tooltip(this.error ?? title).child(title);
    return h_flex().id("fw-bar").size_full().px(14).gap(10).items_center().bg(t.chrome).border_b(1).border_color(t.border).text_size(12.5)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(div().flex().flex_none().items_center().text_color(t.accent).child(ico("forge", 15)))
      .child(second ? titleEl.flex_none().max_w(260) : titleEl.flex_1())
      .when(Boolean(st?.run?.branch), (e) => e.child(div().flex_none().text_color(t.muted).child(st.run.branch)))
      .child(div().flex_none().px(7).py(1).rounded(10).text_size(11).bg(alpha(color, 0.16)).text_color(color).tooltip(this.error ?? (reason || words)).child(words))
      .when(Boolean(second), (e) => e.child(second))
      .when(st?.status === "stopped" && !stale && !st.run?.old, (e) => e.child(this.button(t, "fw-resume", "Resume", (cx) => this.resume(cx), true)))
      .when(!st?.run?.old && Boolean(p.run), (e) => e.child(
        div().id("fw-settings").flex_none().w(26).h(26).flex().items_center().justify_center().rounded(6)
          .bg(t.raised).text_color(t.muted).cursor_pointer()
          .hover((s) => s.bg(t.hover).text_color(t.foreground))
          .tooltip("Run settings: override models and agents for this run")
          .on_click((_e, cx) => {
            cx.stop_propagation();
            openOverlay({ mod: "forge-models", kind: "dialog", width: 680, height: 640, props: { run: p.run, title } });
          })
          .child(ico("settings", 13))
      ))
      .child(this.rightButton(t))
      .child(div().id("fw-close").flex_none().w(26).h(26).flex().items_center().justify_center().rounded(6).text_color(t.muted).cursor_pointer()
        .hover((s) => s.bg(t.hover).text_color(t.foreground)).tooltip("Close the window (ctrl-s esc)")
        // Closed by you: the sidebar stops reopening it. cmd-escape can bring it back.
        .on_click(() => {
          const w = shared("forge.window");
          if (w?.run) setShared("forge.lastWindow", { run: w.run, tab: w.tab ?? "graph" });
          setShared("forge.window", null);
          setShared("forge.closed", (shared("forge.closed") ?? 0) + 1);
          closeOverlay(p.overlay);
        }).child(ico("x", 14)));
  }

  // The bar button left of ×: hide or show the right side (shared "forge.right", one choice for every run). forge-runs
  // sees the change and opens the window again with the other layout, the same way a chat change does. ctrl-s ] too.
  rightButton(t) {
    const shown = shared("forge.right") !== false;
    return h_flex().id("fw-right-toggle").h(26).px(8).gap(6).flex_none().items_center().rounded(6).text_size(12)
      .bg(t.raised).text_color(t.foreground).cursor_pointer().hover((s) => s.bg(t.hover))
      .tooltip(`${shown ? "Hide" : "Show"} the Graph, Pull request and References panel (ctrl-s ])`)
      .on_click(() => setShared("forge.right", !shown))
      .child(ico("panel-right", 14))
      .child(shown ? "Hide panel" : "Show panel");
  }

  // The three tabs. An Add of a pull request (shared "prs.busy") or an Add reference (shared "refs.busy") of this run locks the
  // switch: a switch would close it mid-way. Only a busy job of this run counts. A refs.busy older than 180 s (or with
  // no time, from before the time was kept) is a lock left by a quit app, so it does not count. A prs.busy with no `at`
  // or older than 10 s is a lock left by a cancelled task, so it does not count either.
  right(t, p, cx) {
    return v_flex().id("fw-right").size_full().min_h(0).gap(6)
      .child(div().h(32).flex_none().child(this.tabs(t, p)))
      .child(div().id("fw-panel").flex_1().min_h(0).rounded(8).border_1().border_color(t.border).bg(t.background).overflow_hidden().child(this.entity));
  }

  // D83: the shared value goes, not only the tab check. It touches only the lock of its own run.
  releaseStaleLock(run) {
    const cur = shared("prs.busy");
    if (cur && cur.run === run && !busyLive(cur, Date.now())) setShared("prs.busy", null);
  }

  tabs(t, p) {
    const tab = this.tab;
    const refsBusy = shared("refs.busy");
    const refsLive = Boolean(refsBusy?.at) && Date.now() - refsBusy.at <= 180_000;
    const busy = [busyLive(shared("prs.busy"), Date.now()) ? shared("prs.busy") : null, refsLive ? refsBusy : null].find((x) => x?.run === p.run);
    const locked = busy ? busy.label : null;
    const cache = shared("prs.cache");
    const prOpen = cache?.run === p.run && Boolean(cache.open);
    const item = (id, label, v) => {
      const on = tab === v;
      const patch = tabClick({ tab, v, locked, prOpen });
      return div().id(id).h_full().px(12).flex().items_center().text_size(12.5).border_b(2)
        .border_color(on ? t.accent : t.chrome).text_color(on ? t.foreground : locked ? t.dim : t.muted)
        .when(on, (e) => e.font_semibold())
        .when(!on && Boolean(locked), (e) => e.tooltip(`Wait: ${locked} is running`))
        .when(patch !== null, (e) => e.cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click((_e, cx) => this.switchTab(cx, patch)))
        .child(label);
    };
    return h_flex().id("fw-tabs").size_full().px(2).gap(2).items_center().bg(t.chrome)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(item("fw-tab-graph", "Graph", "graph"))
      .child(item("fw-tab-pr", "Pull request", "pr"))
      .child(item("fw-tab-refs", "References", "refs"));
  }

  // The round button, floating at the top left of the graph (it stays put when the graph is panned or zoomed). It
  // shows the shown round and the count. A click opens the list of rounds, newest first (Popover, as the old forge
  // mod's view menu). A row writes round in shared "forge.window" and closes the list.
  roundsButton(t, p) {
    const list = [...(this.st?.rounds ?? [])].sort((a, b) => b.n - a.n);
    const shown = shownRound(p) ?? this.st?.round;
    const label = list.length ? `Round ${shown} of ${list.length}` : "Rounds";
    const trigger = h_flex().id("fw-rounds-btn").h(24).max_w(300).px(9).gap(6).items_center().rounded(6).border_1().border_color(t.input).bg(t.raised)
      .cursor_pointer().hover((x) => x.bg(t.hover)).text_size(12)
      .child(div().min_w(0).truncate().text_color(t.foreground).child(label))
      .child(div().flex_none().flex().items_center().text_color(t.dim).child(ico("chevron-down", 12)));
    const rows = list.map((r) => {
      const on = r.n === shown;
      const fu = r.followup;
      const text = fu?.text ? String(fu.text).replace(/\s+/g, " ").trim() : "";
      return v_flex().id(`fw-round-${r.n}`).flex_none().gap(3).px(8).py(6).rounded(5).cursor_pointer()
        .bg(on ? t.selected : t.popover).hover((x) => x.bg(t.hover))
        .on_click((_e, cx) => { patchWindow(p, { round: r.n }); this.roundsOpen = false; cx.notify(); })
        .child(h_flex().gap(6).items_center()
          .child(div().flex_1().font_semibold().text_size(12.5).child(`Round ${r.n}`))
          .when(on, (e) => e.child(div().flex().items_center().text_color(t.accent).child(ico("circle-dot", 12)))))
        .child(div().text_size(11.5).text_color(t.muted).child(`Starts at ${cap(r.start)}`))
        .when(Boolean(fu), (e) => e.child(div().text_size(11.5).text_color(t.dim)
          .child(fu.source ? `Follow-up from ${SOURCE_WORD[fu.source] ?? "a source"}: ${cut(text, 60)}` : `Follow-up: ${cut(text, 60)}`)));
    });
    const menu = v_flex().id("fw-rounds-menu").w(340).max_h(360).overflow_y_scrollbar().p(4).gap(2).rounded(8).bg(t.popover).border_1().border_color(t.border).shadow_md()
      .children(rows.length ? rows : [div().px(8).py(6).text_size(12).text_color(t.dim).child(this.error ?? "No rounds yet.")]);
    return div().id("fw-rounds-wrap").absolute().left(10).top(10)
      .child(Popover.new("fw-rounds").anchor("top_left").open(Boolean(this.roundsOpen))
        .on_open_change((o, cx) => { this.roundsOpen = o; cx.notify(); })
        .trigger(trigger).content(menu));
  }

  // The state machine of the shown round: 4 areas, one box for each node kind, the arrows to the next kind, one arrow
  // that goes back for each loop with its count and its limit, zoom and pan. A click on a box with more than one node
  // opens the list of its nodes (kindPanel).
  graph(t, p) {
    const st = this.st;
    if (!st) return this.note(t, this.error ?? "Loading…");
    if (st.round === 0 && (!st.nodes || st.nodes.length === 0)) {
      return v_flex().id("fw-graph-empty").size_full().min_h(0).items_center().justify_center().p(24).bg(t.background).text_color(t.dim)
        .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
        .child(div().text_size(12.5).text_center().child("No round yet. Discuss in chat, then run forge begin when ready."));
    }
    if (this.layFor !== st) {
      this.lay = layoutMachine(st);
      this.layFor = st;
    }
    const L = this.lay;
    const key = String(shownRound(p) ?? st.round ?? "latest");
    const W = this.size.width;
    const H = this.size.height;
    const v = this.views[key] ?? fitView(L, W, H);
    this.cur = { key, v };
    const { z, ox, oy } = v;
    const X = (x) => x * z + ox;
    const Y = (y) => y * z + oy;
    const head = Math.max(4, 7 * Math.sqrt(z));

    // The edges: one stroke path and one arrow path.
    let lines = PathBuilder.stroke(1.25);
    let arrows = PathBuilder.fill();
    for (const e of L.edges) {
      const pts = e.points.map((q) => ({ x: X(q.x), y: Y(q.y) }));
      const end = pts[pts.length - 1];
      const before = e.curve ? pts[2] : pts[pts.length - 2];
      const { stop, tri } = arrowHead(end, before, head);
      lines = lines.move_to(pts[0].x, pts[0].y);
      if (e.curve) lines = lines.cubic_bezier_to(stop.x, stop.y, pts[1].x, pts[1].y, pts[2].x, pts[2].y);
      else {
        for (const q of pts.slice(1, -1)) lines = lines.line_to(q.x, q.y);
        lines = lines.line_to(stop.x, stop.y);
      }
      arrows = arrows.add_polygon(tri, true);
    }
    const layer = (path, color) => div().absolute().left(0).top(0).w(W).h(H).child(window.paint_path(path.build(), color));
    const els = [layer(lines, alpha(t.muted, 0.75)), layer(arrows, alpha(t.muted, 0.9))];
    // The text of each loop arrow: its name, its count, and its limit.
    for (const l of L.labels ?? []) {
      els.push(div().absolute().left(X(l.x)).top(Y(l.y)).h(L.metrics.statusH * z).text_size(10.5 * z).text_color(t.muted).child(l.text));
    }

    // The 4 areas: a frame, the step name in capitals, and the step status.
    for (const a of L.areas) {
      els.push(div().absolute().left(X(a.x)).top(Y(a.y)).w(a.w * z).h(a.h * z).rounded(8 * z).border_1().border_color(t.border).bg(t.surface));
      els.push(h_flex().absolute().left(X(a.x)).top(Y(a.y)).w(a.w * z).h(HEAD_H * z).px(10 * z).gap(6 * z).items_center().text_size(11.5 * z)
        .child(div().font_semibold().text_color(t.muted).child(a.name.toUpperCase()))
        .child(div().text_color(statusColor(t, a.status)).child(capWord(a.status))));
    }

    // The boxes: the name of the kind, then the status word and the note. A box with one node acts as that node: a
    // running node opens its terminal in a forge peek dialog, and a finished node with an output file opens that file. A
    // box with more than one node opens the list of its nodes. Boxes of an old run do not open a file.
    for (const b of L.boxes) {
      const members = (st.nodes ?? []).filter((x) => b.nodes.includes(x.id));
      const n = members.length === 1 ? members[0] : null;
      const many = members.length > 1;
      const focus = n?.status === "running" && Boolean(n?.terminal);
      const finished = opensOutput(n, st.run);
      const color = statusColor(t, b.status);
      // The box height comes from the layout (title lines, status line); each line here has the same height as in the layout. The border sits inside the box height, so the padding gives up the border width.
      const M = L.metrics;
      els.push(v_flex().id(`fw-box-${key}-${b.id}`).absolute().left(X(b.x)).top(Y(b.y)).w(b.w * z).h(b.h * z).justify_center()
        .px(M.padX * z).py(boxPadY(M, boxBorder(b.status)) * z).gap(M.titleGap * z).rounded(8 * z).bg(t.background).border(boxBorder(b.status)).border_color(color)
        .when(focus || finished || many, (e) => e.cursor_pointer().hover((s) => s.bg(t.hover))
          .on_click((_e, cx) => {
            if (this.dragged) return;
            if (many) {
              // The open list belongs to one shown round (key): on another round it is closed.
              const open = this.kindOpen?.key === key && this.kindOpen.kind === b.id;
              this.kindOpen = open ? null : { key, kind: b.id };
              cx.notify();
            } else if (focus) openForgePeek(n.terminal);
            else this.openOutput(n);
          }))
        // The title is one child that holds all its lines, so the box has one gap (titleGap) between title and status, as boxHeight counts.
        .child(v_flex().flex_none().min_w(0).h(b.titleLines * M.titleLineH * z)
          .children(b.title.split("\n").map((line) => div().h(M.titleLineH * z).min_w(0).truncate().text_size(12.5 * z).font_semibold().text_color(b.status === "none" ? t.dim : t.foreground).child(line))))
        .child(div().h(M.statusH * z).min_w(0).truncate().text_size(10.5 * z).text_color(b.status === "none" ? t.dim : color).child(machineSubLine(b))));
    }

    // The zoom control, at the bottom right.
    const ctl = (id, label, f, tip) => div().id(id).h(24).min_w(24).px(6).flex().items_center().justify_center().rounded(5).text_size(12).cursor_pointer()
      .text_color(t.muted).hover((s) => s.bg(t.hover).text_color(t.foreground)).tooltip(tip)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation()).on_click((_e, cx) => { f(); cx.notify(); }).child(label);
    els.push(h_flex().absolute().right(10).bottom(10).gap(2).p(3).rounded(7).bg(t.popover).border_1().border_color(t.border)
      .child(ctl("fw-zoom-out", ico("minus", 12), () => this.zoomBy(0.8), "Zoom out (ctrl or cmd and scroll)"))
      .child(ctl("fw-zoom-fit", `${Math.round(z * 100)}%`, () => delete this.views[key], "Fit the graph to the window"))
      .child(ctl("fw-zoom-in", ico("plus", 12), () => this.zoomBy(1.25), "Zoom in (ctrl or cmd and scroll)")));
    const canvas = div().id("fw-canvas").flex_1().min_h(0).relative().overflow_hidden().bg(t.canvas)
      .on_size_change((s, cx) => {
        const n = { width: s.width / this.zoom, height: s.height / this.zoom };
        if (Math.abs(n.width - this.size.width) > 1 || Math.abs(n.height - this.size.height) > 1) {
          this.size = n;
          cx.notify();
        }
      })
      .on_scroll_wheel((e, cx) => {
        const at = this.pointer(e);
        // ctrl or cmd with the wheel zooms; the wheel alone pans.
        if (e.modifiers?.control || e.modifiers?.platform) this.zoomBy(Math.exp(e.delta.y * 0.003), at);
        else this.pan(e.delta.x / this.zoom, e.delta.y / this.zoom);
        cx.notify();
      })
      .on_mouse_down("left", (e) => {
        this.dragged = false;
        this.drag = { x: e.position.x, y: e.position.y, v: { ...this.cur.v } };
      })
      .on_mouse_move((e, cx) => {
        const d = this.drag;
        if (!d) return;
        const dx = (e.position.x - d.x) / this.zoom;
        const dy = (e.position.y - d.y) / this.zoom;
        if (!this.dragged && Math.hypot(dx, dy) < 3) return;
        this.dragged = true;
        this.views[this.cur.key] = { ...d.v, ox: d.v.ox + dx, oy: d.v.oy + dy };
        cx.notify();
      })
      .on_mouse_up("left", () => { this.drag = null; })
      .on_hover((h) => { if (!h) this.drag = null; })
      .children(els);

    const panel = this.kindPanel(t, st, key);
    const oldNote = st.run?.old === true ? "This run is from the earlier forge. It is read-only." : null;
    return v_flex().id("fw-graph").size_full().min_h(0).bg(t.background).text_color(t.foreground)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .when(Boolean(oldNote), (e) => e.child(div().id("fw-old-note").flex_none().px(12).py(6).text_size(11.5).text_color(t.blocked).child(oldNote)))
      // The round button sits beside the canvas, not in it: the canvas clips and pans its children, and the old view menu was beside the graph too.
      .child(v_flex().id("fw-body").flex_1().min_h(0).relative().child(canvas).child(this.roundsButton(t, p))
        .when(Boolean(panel), (e) => e.child(panel)));
  }

  // The nodes of the kind box that the user opened, as a list at the right of the graph. A row acts as a box of a
  // single node: a running node opens its terminal in a forge peek dialog, and a finished node with an output file opens
  // that file. null when no box is open in the shown round (key), or when the kind has fewer than 2 nodes in the shown round.
  kindPanel(t, st, key) {
    const kind = this.kindOpen?.key === key ? this.kindOpen.kind : null;
    const members = kind ? (st.nodes ?? []).filter((n) => n.kind === kind) : [];
    if (members.length < 2) return null;
    const rows = members.map((n) => {
      const focus = n.status === "running" && Boolean(n.terminal);
      const finished = opensOutput(n, st.run);
      const color = statusColor(t, n.status);
      return v_flex().id(`fw-kind-row-${n.id}`).flex_none().gap(2).px(8).py(6).rounded(6).bg(t.background).border(boxBorder(n.status)).border_color(color)
        .when(focus || finished, (e) => e.cursor_pointer().hover((s) => s.bg(t.hover))
          .on_click(() => {
            if (focus) openForgePeek(n.terminal);
            else this.openOutput(n);
          }))
        .child(div().min_w(0).text_size(12.5).font_semibold().text_color(t.foreground).child(n.title || n.id))
        .child(div().min_w(0).truncate().text_size(10.5).text_color(color).child(subLine({ status: n.status || "waiting", note: String(n.note ?? "").trim() })));
    });
    return v_flex().id("fw-kind-panel").absolute().right(10).top(10).bottom(44).w(320).p(8).gap(6).rounded(8).bg(t.popover).border_1().border_color(t.border).shadow_md()
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(h_flex().flex_none().items_center().gap(6)
        .child(div().flex_1().min_w(0).truncate().font_semibold().text_size(12.5).child(`${kindName(kind)} (${members.length})`))
        .child(div().id("fw-kind-close").flex_none().w(22).h(22).flex().items_center().justify_center().rounded(5).text_color(t.muted).cursor_pointer()
          .hover((s) => s.bg(t.hover).text_color(t.foreground)).tooltip("Close the list")
          .on_click((_e, cx) => { this.kindOpen = null; cx.notify(); }).child(ico("x", 12))))
      .child(v_flex().id("fw-kind-rows").flex_1().min_h(0).overflow_y_scrollbar().gap(6).children(rows));
  }

  // A point in the canvas, in layout px (pointer positions arrive in real px).
  pointer(e) {
    const r = e.local_position ?? (e.bounds ? { x: e.position.x - e.bounds.x, y: e.position.y - e.bounds.y } : null);
    return r ? { x: r.x / this.zoom, y: r.y / this.zoom } : { x: this.size.width / 2, y: this.size.height / 2 };
  }

  // Zoom around a point (default: the middle), keeping that point still. 20% to 300%.
  zoomBy(factor, at = { x: this.size.width / 2, y: this.size.height / 2 }) {
    if (!this.cur) return;
    const v = this.views[this.cur.key] ?? this.cur.v;
    const z = Math.max(0.2, Math.min(3, v.z * factor));
    const wx = (at.x - v.ox) / v.z;
    const wy = (at.y - v.oy) / v.z;
    this.views[this.cur.key] = { z, ox: at.x - wx * z, oy: at.y - wy * z };
  }

  pan(dx, dy) {
    if (!this.cur) return;
    const v = this.views[this.cur.key] ?? this.cur.v;
    this.views[this.cur.key] = { ...v, ox: v.ox + dx, oy: v.oy + dy };
  }
}
