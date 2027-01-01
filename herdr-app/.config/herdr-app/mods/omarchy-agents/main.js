// Agents in grouped or priority views; parents take their most urgent sub-agent's place.
// A viewed done agent stays in Done until left. A forge run's top terminal keeps done until its run is opened and left.

import { surface, menuRow } from "./ui.js";
import { ScrollRail } from "./scroll-rail.js";
import { requestClose } from "./close.js";
import { View, div, image, svg } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { agents, terminals, panes, focused, spaces, run, theme, shared, setShared, setAgentOrder, openOverlay, closeOverlay, props, window, layout, home } from "herdr";
import { headerCount } from "./count.js";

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
// About how many characters a row's text gets at the sidebar's width (12px mono is ~7px; icon, time and status take ~120px).
const room = () => Math.floor(((find(layout(), "sidebar")?.size?.px ?? 243) - 120) / 7);

// To the rail (on macOS wide enough for the traffic lights), or back to the width it had.
function toggleSidebar() {
  const width = find(layout(), "sidebar")?.size?.px;
  if (!narrow()) setShared("sidebar.width", width);
  // Mods edited before the rail went by width still read the flag.
  setShared("sidebar.collapsed", !narrow());
  run("layout.resize", { id: "sidebar", px: narrow() ? (shared("sidebar.width") ?? 268) : window()?.platform === "macos" ? 76 : 44 });
}

const clean = (s) => (s ?? "").replace(/^[^\p{L}\p{N}]+/u, "").trim();

function leadPanes(all) {
  const leads = new Map();
  for (const p of all) {
    if (!p.terminal) continue;
    const current = leads.get(p.tab);
    // First agent, else first focused terminal, else first terminal in the tab.
    if (!current || (!current.program?.agent && (p.program?.agent || (!current.focused && p.focused)))) leads.set(p.tab, p);
  }
  return leads;
}

function title(tab, l) {
  const prog = l?.program?.name;
  const live = clean(l?.title);
  const telling = live && live !== prog && !/^[~/]|^[A-Za-z]:\\/.test(live) && !live.includes("@") && live.toLowerCase() !== l?.program?.key;
  return (tab.name === prog || !tab.named) && telling ? live : tab.name;
}
const RANK = { blocked: 4, done: 3, working: 2, idle: 1 };
// A terminal's raw status word (terminals() can report a string or {state}); a listed agent's own word wins.
const rawStatus = (k, listed) => {
  const s = listed.get(k.address) ?? k.status;
  return typeof s === "object" ? s?.state ?? null : s;
};
// A sub-agent without a pane isn't in agents(): its raw word, error counting as
// blocked. It's never done: it reports to its parent, and the parent's done is the news.
// A forge run's top terminal has no parent that shows it, so it keeps done (keepDone) until its run is seen.
const kidStatus = (k, listed, keepDone = false) => {
  const s = rawStatus(k, listed);
  return s === "error" ? "blocked" : s === "done" && !keepDone ? "idle" : s;
};
// A forge terminal's short name from its label (forge=<ticket>/<cycle>/<id>, or <ticket>/chat): the node id or "chat".
const forgeName = (k) => {
  const parts = String(k.labels?.forge ?? "").split("/");
  return parts.length > 1 ? parts.at(-1) : null;
};
const SORTS = [
  { id: "priority", label: "Priority", icon: "clock" },
  { id: "grouped", label: "Grouped by space", icon: "layers" },
];
const sortOf = () => SORTS.find((s) => s.id === shared("agents.sort")) ?? SORTS[0];
const SECTION = { 4: "needs you", 3: "done", 2: "working", 1: "idle" };
const SECTION_STATUS = { 4: "blocked", 3: "done", 2: "working" };

function duration(ms) {
  const m = Math.floor(ms / 60000);
  if (m < 1) return "<1m";
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  return h < 24 ? `${h}h` : `${Math.floor(h / 24)}d`;
}

// The agent's icon from the app's program table: a one-color glyph or a picture.
function icon(p, size, color) {
  if (!p?.icon) return null;
  return p.tint ? svg(p.icon).size(size).flex_none().text_color(color) : image(p.icon).w(size).h(size).flex_none();
}

// The grid of a space is no run. Its terminal has the label forge=grid-<space id>/chat, and its row opens the tab of the
// grid (mod grid) in place of a run window.
const gridInfo = (ticket) => {
  const id = ticket.match(/^grid-(sp\w+)$/)?.[1];
  if (!id) return null;
  const name = spaces().find((s) => s.id === id)?.name;
  return { grid: id, title: name ? `Grid · ${name}` : "Grid" };
};
function openGridTab(id) {
  const space = spaces().find((s) => s.id === id);
  if (!space) return;
  const tab = panes().find((p) => p.mod === "grid" && space.tabs.some((tb) => tb.id === p.tab))?.tab;
  run("space.select", { id });
  if (tab) run("tab.select", { id: tab });
  else run("tab.new", { name: "Grid", space: id, mod: "grid", props: { space: id } });
}

// A forge terminal opens in the forge-peek dialog: the run title on top (mod forge-peek), the terminal below. A modal
// dialog dims the rest and takes the keyboard. One at a time: shared "forge.peek" = { id, terminal } holds the open
// one. A copy of the same function is in forge-window/main.js (a mod loads no file outside its folder).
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

export default class Agents extends View {
  init(_props, cx) {
    this.rail = new ScrollRail();
    if (props()?.sortMenu) return;
    this.folded = new Set();
    // Each agent's last state and when it changed (ms), kept across restarts.
    this.changed = JSON.parse(localStorage.getItem("changed") ?? "{}");
    this.pendingPins = JSON.parse(localStorage.getItem("pins") ?? "[]");
    if (!this.pendingPins.length) localStorage.removeItem("pins");
    this.migratingPins = new Set();
    // Forge top terminals whose done you saw by opening their run, kept across restarts.
    this.seen = new Set(JSON.parse(localStorage.getItem("seen") ?? "[]"));
    cx.timer.every(30000, (cx) => cx.notify());
  }

  // Stamps agents whose state changed. Done and idle count as one: looking at a
  // finished agent turns done into idle, and looking isn't the agent doing anything.
  track(list, now) {
    let dirty = false;
    for (const a of list) {
      const s = a.status === "done" ? "idle" : a.status;
      if (this.changed[a.address]?.s === s) continue;
      this.changed[a.address] = { s, at: now };
      dirty = true;
    }
    if (!dirty) return;
    // Gone and old: the list alone is empty right after a start.
    const listed = new Set(list.map((a) => a.address));
    for (const [k, c] of Object.entries(this.changed)) if (!listed.has(k) && now - c.at > 30 * 86400000) delete this.changed[k];
    localStorage.setItem("changed", JSON.stringify(this.changed));
  }

  // Keep offline pins until their terminal returns, and keep each pending until
  // core echoes the label so a failed write doesn't erase the old pin.
  migratePins(all) {
    const listed = new Map(all.filter((t) => t.state === "live").map((t) => [t.address, t]));
    const pending = this.pendingPins.filter((address) => {
      const terminal = listed.get(address);
      if (!terminal) return true;
      if (terminal.labels?.["herdr.pinned"]) return false;
      if (!this.migratingPins.has(address)) {
        this.migratingPins.add(address);
        run("terminal.pin", { terminal: address, pinned: true });
      }
      return true;
    });
    if (pending.length === this.pendingPins.length) return;
    this.pendingPins = pending;
    if (pending.length) localStorage.setItem("pins", JSON.stringify(pending));
    else localStorage.removeItem("pins");
  }

  since(a) {
    return this.changed[a.address]?.at ?? 0;
  }

  // Opening a forge run (its window, or a peek at a top terminal) marks its done tops seen. A run that showed done
  // stays held, its done still shown, until you leave it: another run, another sub-agent, or another focused agent.
  // An idle run is not held: holding it would bring back the done you already saw.
  holdRun(g) {
    for (const k of g.tops) if (rawStatus(k, this.listed) === "done") this.seen.add(k.address);
    localStorage.setItem("seen", JSON.stringify([...this.seen]));
    this.heldRun = g.status === "done" ? g.ticket : null;
    this.heldFocus = focused()?.agent ?? null;
  }

  // A seen mark lasts while its terminal is live and done: its next done is news.
  // Right after a start terminals() can be empty, so an empty list drops nothing.
  forgetSeen(byAddr) {
    if (!byAddr.size) return;
    let dirty = false;
    for (const a of this.seen) {
      const k = byAddr.get(a);
      if (k?.state === "live" && rawStatus(k, this.listed) === "done") continue;
      this.seen.delete(a);
      dirty = true;
    }
    if (dirty) localStorage.setItem("seen", JSON.stringify([...this.seen]));
  }

  // Looking at a done agent makes it idle; it stays with Done until you leave
  // it rather than drop away under you. Any other change moves it at once.
  hold(list) {
    const cur = list.find((a) => a.focused);
    const same = cur && cur.address === this.held?.address;
    // Arriving, or any change but done turning idle, sets what it was.
    if (!same || cur.status !== "idle") this.held = cur ? { address: cur.address, rank: RANK[cur.status] ?? 0 } : null;
  }

  rank(a) {
    const sawDone = a.address === this.held?.address && this.held.rank === RANK.done && a.status === "idle";
    return sawDone ? RANK.done : RANK[a.status] ?? 0;
  }

  sortMenu(t) {
    const on = sortOf().id;
    return surface(t, v_flex(), "menu")
      .w_full()
      .p(4)
      .text_size(12)
      .child(div().px(8).pt(4).pb(6).text_size(11).text_color(t.dim).child("sort agents"))
      .children(SORTS.map((s) => menuRow(t, h_flex(), s.id === on)
        .id(`sort-${s.id}`)
        .on_click(() => {
          setShared("agents.sort", s.id);
          closeOverlay(props().overlay);
        })
        .child(svg(`mods/omarchy-chrome/${s.icon}.svg`).size(14).flex_none().text_color(t.muted))
        .child(div().flex_1().child(s.label))
        .when(s.id === on, (el) => el.child(svg("mods/omarchy-chrome/check.svg").size(14).flex_none().text_color(t.foreground)))));
  }

  // A forge terminal (label forge=…) opens in forge-peek, with its run title; any other terminal in Herdr's peek.
  peek(addr) {
    const k = terminals().find((t) => t.address === addr);
    if (typeof k?.labels?.forge === "string") openForgePeek(addr);
    else run("terminal.peek", { terminal: addr });
  }

  // Live sub-agents of `addr`, depth first, each with the tree lines in front of it.
  tree(all, addr, lead = []) {
    const kids = all.filter((k) => k.parent === addr && k.state === "live");
    return kids.flatMap((k, i) => {
      const last = i === kids.length - 1;
      return [
        { t: k, lines: [...lead, last ? "└" : "├"] },
        ...this.tree(all, k.address, [...lead, last ? "" : "│"]),
      ];
    });
  }

  subRow(t, s, shown, compact) {
    const k = s.t;
    const st = kidStatus(k, this.listed, s.keep);
    const pic = icon(k.program, 14, t.foreground);
    const on = k.address === shown;
    return h_flex()
      .id(`sub-${k.address}`)
      .tooltip(k.address)
      .pl(39)
      .pr(8)
      .rounded(0)
      .h(24)
      .flex_none()
      .gap(0)
      .items_center()
      .text_size(12.5)
      .when(on, (el) => el.bg(t.foreground + "2e"))
      .hover((s) => s.bg(t.foreground + "14"))
      .on_hover((over, cx) => {
        if (over) this.hovered = k.address;
        else if (this.hovered === k.address) this.hovered = null;
        cx.notify();
      })
      .on_click((_e, cx) => {
        // A top terminal's peek opens its run; a sub-row outside the held run leaves it.
        if (s.run) this.holdRun(s.run);
        else if (s.ticket !== this.heldRun) this.heldRun = null;
        this.peek(k.address);
        cx.notify();
      })
      .children(s.lines.map(l => div().self_start().mt(-4).w(9).h(17).mr(4).flex_none()
        .when(Boolean(l), el => el.border_l(1.5).border_color(t.input))
        .when(l === "└" || l === "├", el => el.border_b(1.5).rounded_bl(0))))
      .when(Boolean(pic), el => el.child(div().mr(8).child(pic)))
      .child(div().flex_1().truncate().text_color(on ? t.foreground : t.muted).child(s.name || k.name || k.template || k.program?.name || k.address))
      .child(this.status(t, { status: st }, compact))
      .when(this.hovered === k.address || this.arming === k.address, (el) => el.child(this.closer(t, k.address, st)));
  }

  // Stops the agent. One that is working or needs you takes a second click within 3s.
  closer(t, address, status) {
    const armed = this.arming === address;
    return div()
      .id(`kill-${address}`)
      .flex_none()
      .ml(4)
      .p(2)
      .rounded(0)
      .text_color(armed ? t.blocked : t.dim)
      .when(armed, (el) => el.bg(t.blocked + "26"))
      .cursor_pointer()
      .hover((s) => s.bg(t.foreground + "14").text_color(armed ? t.blocked : t.foreground))
      .tooltip(armed ? "Click again to stop it" : "Stop agent")
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .on_click((_e, cx) => {
        cx.stop_propagation();
        if ((status === "working" || status === "blocked") && !armed) {
          this.arming = address;
          cx.timer.after(3000, (cx) => { if (this.arming === address) this.arming = null; cx.notify(); });
        } else {
          this.arming = null;
          this.hovered = null;
          requestClose("terminal.kill", { terminal: address });
        }
        cx.notify();
      })
      .child(svg("mods/omarchy-chrome/x.svg").size(13));
  }

  // compact: a ! for blocked where a header already says "Needs you".
  status(t, a, compact = false) {
    const color = t[a.status] ?? t.dim;
    if (a.status === "working") return div().size(7).mx(3).flex_none().rounded(0).bg(t.working).loop("opacity", { from: 0.35, to: 1, period: 1200 });
    if (a.status === "blocked" && compact) return div().size(14).flex_none().rounded(0).bg(t.blocked + "26").text_size(10.5).font_bold().text_color(t.blocked).flex().items_center().justify_center().child("!");
    if (a.status === "blocked") return div().flex_none().px(6).h(18).rounded(0).bg(t.blocked + "26").text_size(10.5).font_semibold().text_color(t.blocked).flex().items_center().child("Needs you");
    // Idle: a hollow square; done: a filled one.
    if (a.status === "idle") return div().size(7).mx(3).flex_none().rounded(0).border(1).border_color(t.idle ?? t.dim);
    return div().size(7).mx(3).flex_none().rounded(0).bg(a.status === "done" ? color : t.dim + "00");
  }

  render(cx) {
    const t = theme();
    if (props()?.sortMenu) return this.sortMenu(t);
    const collapsed = narrow();
    const squeezed = (find(layout(), "sidebar")?.size?.px ?? 243) < 230;
    const sort = sortOf();
    let list = agents();
    this.listed = new Map(list.map((a) => [a.address, a.status]));
    const all = terminals();
    this.migratePins(all);
    const shown = focused()?.agent;
    const now = Date.now();
    this.track(list, now);
    this.hold(list);
    // Another focused agent leaves the held forge run.
    if (this.heldRun && (focused()?.agent ?? null) !== this.heldFocus) this.heldRun = null;
    const byPriority = sort.id === "priority";
    const urgency = new Map(list.map((a) => [a.address, Math.max(this.rank(a), ...this.tree(all, a.address).map((s) => RANK[kidStatus(s.t, this.listed)] ?? 0))]));
    const rankOf = (a) => urgency.get(a.address);
    if (byPriority) list = [...list].sort((x, y) => rankOf(y) - rankOf(x) || this.since(y) - this.since(x) || y.seq - x.seq);
    const pinned = list.filter((a) => a.pinned);
    const rest = list.filter((a) => !a.pinned);
    list = [...pinned, ...rest];
    setAgentOrder(list.map((a) => a.address));

    // Forge runs: their terminals (label forge=<ticket>/…) have no pane, and their parent is gone or is not an
    // agent here, so the list would never show them. One group row per run (by ticket), with its top-level
    // terminals (coordinator, classifier, chat) and their sub-agents under it. A forge terminal already shown
    // (listed itself, or under a listed agent through its parents) stays where it is.
    const byAddr = new Map(all.map((k) => [k.address, k]));
    const listedSet = new Set(list.map((a) => a.address));
    const shownUnder = (k) => {
      for (let p = k.parent, n = 0; p && n < 20; p = byAddr.get(p)?.parent, n++) if (listedSet.has(p)) return true;
      return false;
    };
    const forgeLive = all.filter((k) => k.state === "live" && typeof k.labels?.forge === "string");
    const forgeSet = new Set(forgeLive.map((k) => k.address));
    const runsInfo = shared("forge.runs") ?? [];
    const forgeGroups = [];
    for (const k of forgeLive.filter((k) => !listedSet.has(k.address) && !forgeSet.has(k.parent) && !shownUnder(k))) {
      const ticket = k.labels.forge.split("/")[0];
      let g = forgeGroups.find((x) => x.ticket === ticket);
      if (!g) {
        const info = runsInfo.find((r) => r.ticket === ticket) ?? gridInfo(ticket);
        g = { forge: true, address: `forge-${ticket}`, ticket, dir: info?.dir ?? null, grid: info?.grid ?? null, title: info?.title || ticket, tops: [] };
        forgeGroups.push(g);
      }
      g.tops.push(k);
    }
    this.forgetSeen(byAddr);
    for (const g of forgeGroups) {
      // A top keeps done until its run is seen, and while that run is held.
      const keep = (k) => !this.seen.has(k.address) || this.heldRun === g.ticket;
      g.subs = g.tops.flatMap((k, i) => {
        const last = i === g.tops.length - 1;
        return [{ t: k, lines: [last ? "└" : "├"], run: g, keep: keep(k) }, ...this.tree(all, k.address, [last ? "" : "│"])].map((x) => ({ ...x, ticket: g.ticket, name: forgeName(x.t) }));
      });
      g.status = g.subs.reduce((m, x) => { const st = kidStatus(x.t, this.listed, x.keep); return (RANK[st] ?? 0) > (RANK[m] ?? 0) ? st : m; }, "idle");
    }
    // A run's row opens its window (the projects list does that, on shared "forge.open").
    const openRun = (g) => {
      this.holdRun(g);
      if (g.grid) openGridTab(g.grid);
      else if (g.dir) setShared("forge.open", { dir: g.dir, view: "coord", at: Date.now() });
    };

    const withKids = (a, i) => {
      if (a.forge) return collapsed ? [forgeSquare(a)] : [forgeRow(a), ...(this.folded.has(a.address) ? [] : a.subs.map((s) => this.subRow(t, s, shown, byPriority)))];
      const subs = collapsed ? [] : this.tree(all, a.address);
      const r = row(a, i, subs);
      if (this.folded.has(a.address)) return [r];
      return [r, ...subs.map((s) => this.subRow(t, s, shown, byPriority))];
    };

    // The fold chevron; folded, the count too, colored by the most urgent one.
    const fold = (a, subs) => {
      const sts = subs.map((s) => kidStatus(s.t, this.listed, s.keep));
      const top = sts.reduce((m, s) => ((RANK[s] ?? 0) > (RANK[m] ?? 0) ? s : m), null);
      const open = !this.folded.has(a.address);
      return div()
        .id(`fold-${a.address}`)
        .h(18)
        .px(3)
        .gap(3)
        .flex()
        .items_center()
        .rounded(0)
        .text_size(11)
        .text_color(open ? t.dim : (t[top] ?? t.dim))
        .cursor_pointer()
        .hover((s) => s.bg(t.foreground + "14").text_color(t.foreground))
        .on_click((_e, cx) => {
          cx.stop_propagation();
          open ? this.folded.add(a.address) : this.folded.delete(a.address);
          cx.notify();
        })
        .child(svg(`mods/omarchy-chrome/chevron-${open ? "down" : "right"}.svg`).size(11).flex_none())
        .when(!open, (el) => el.child(String(subs.length)));
    };

    // A row reads "space \u00b7 detail": the detail is a tab someone named or the
    // agent's own title, never an automatic tab number unless two rows would
    // otherwise read the same.
    // Read the pane snapshot once: every host read copies the whole list into JS.
    const allPanes = panes();
    const leads = leadPanes(allPanes);
    const tabLabels = new Map(spaces().flatMap(s => s.tabs).map(tab => [tab.id, title(tab, leads.get(tab.id))]));
    const labels = new Map(list.map(a => [a.address, tabLabels.get(a.tab) ?? (a.title || a.program?.name || "")]));
    const label = (a) => labels.get(a.address);
    // The icon already names the program, so a detail that is only "Claude Code" or "Codex" says nothing.
    const isProgram = (a, l) => !l || /^\d+$/.test(l) || l === a.program?.name || l === "Claude Code";
    const work = a => {
      if (!isProgram(a, label(a))) return label(a);
      const own = (a.title ?? "").replace(/^[^\p{L}\p{N}]+/u, "").trim();
      return isProgram(a, own) ? null : own;
    };
    const detail = new Map(list.map(a => [a.address, work(a)]));
    const seen = {};
    // Where the agent is now (its pane's live folder), not where its space was started.
    const cwdOf = new Map(allPanes.map(p => [p.pane, p.cwd]));
    const place = a => {
      const c = cwdOf.get(a.pane);
      if (!c) return a.space_name;
      return c === home() ? "~" : c.split("/").filter(Boolean).pop() || a.space_name;
    };
    for (const a of list) { const k = `${place(a)}\u0000${detail.get(a.address) ?? ""}`; seen[k] = (seen[k] ?? 0) + 1; }
    for (const a of list) {
      if (detail.get(a.address) == null && seen[`${place(a)}\u0000`] > 1 && !isProgram(a, label(a))) detail.set(a.address, label(a));
    }

    const row = (a, i, subs = []) => {
      const pic = icon(a.program, 16, t.foreground);
      const more = detail.get(a.address);
      // An agent on another machine (`vps/t7`) says which.
      const machine = a.address.includes("/") ? a.address.split("/")[0] : null;
      // The 44px rail: the program's icon in a square, status as a corner square ("!" when it needs you).
      if (collapsed) {
        const corner = a.status === "blocked" ? div().absolute().top(1).right(1).size(11).bg(t.blocked).text_size(8.5).font_bold().text_color(t.background).flex().items_center().justify_center().child("!")
          : ["working", "done", "idle"].includes(a.status) ? div().absolute().top(2).right(2).size(5).when(a.status === "idle", (d) => d.border(1).border_color(t.idle ?? t.dim)).when(a.status !== "idle", (d) => d.bg(t[a.status] ?? t.dim))
            .when(a.status === "working", (d) => d.loop("opacity", { from: 0.35, to: 1, period: 1200 })) : null;
        return div()
          .id(`ag-${a.address}`)
          .relative()
          .size(30)
          .flex_none()
          .flex()
          .items_center()
          .justify_center()
          .rounded(0)
          .border(1)
          .text_size(11)
          .font_bold()
          .tooltip([label(a), more, a.address].filter(Boolean).join(" \u00b7 "))
          .when(a.focused, (el) => el.bg(t.foreground + "2e").border_color(t.foreground + "40"))
          .when(!a.focused, (el) => el.border_color(t.border).hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40")))
          .on_click(() => run("pane.focus", { pane: a.pane }))
          .child(pic ?? div().text_color(t.muted).child(String(i + 1)))
          .when(Boolean(corner), (el) => el.child(corner));
      }
      const when = this.since(a);
      const idle = a.status === "idle" && !a.focused;
      const isPinned = a.pinned;
      const pin = div()
        .id(`pin-${a.address}`)
        .flex_none()
        .p(2)
        .rounded(0)
        .text_color(t.dim)
        .cursor_pointer()
        .hover((s) => s.bg(t.foreground + "14").text_color(t.foreground))
        .tooltip(isPinned ? "Unpin" : "Pin to the top")
        .on_click((_e, cx) => {
          cx.stop_propagation();
          run("terminal.pin", { terminal: a.address, pinned: !isPinned });
          // The row moves away from under the pointer, and no hover-out comes.
          this.hovered = null;
          cx.notify();
        })
        .child(svg(`mods/omarchy-chrome/${isPinned ? "pin-off" : "pin"}.svg`).size(13));
      // Under a space header the space goes without saying; an automatic tab number says nothing.
      // Without a space header above (priority, pinned) the row names its space.
      const full = byPriority || isPinned;
      const where = place(a) || label(a);
      const name = full ? where : more ?? where;
      // The other half: the task beside the folder (else its space, when that differs), or the folder beside the task.
      const also = full ? more ?? (a.space_name !== where ? a.space_name : null) : more ? where : null;
      // Two cut-off halves ("flexspring-wizar… · …") read as broken: the second shows only when both fit whole.
      const fitsMore = Boolean(also) && also !== name && (name?.length ?? 0) + also.length + 3 <= room();
      return h_flex()
        .id(`ag-${a.address}`)
        .tooltip([name, also !== name ? also : null, a.address].filter(Boolean).join(" · "))
        .relative()
        .px(squeezed ? 6 : 8)
        .h(26)
        .flex_none()
        .rounded(0)
        .border(1)
        .border_color(t.foreground + "00")
        .items_center()
        .gap(squeezed ? 5 : 8)
        .when(a.focused, (el) => el.bg(t.foreground + "2e").child(div().absolute().left(-1).top(-1).bottom(-1).w(2).bg(t.accent)))
        .cursor_pointer()
        .when(!a.focused, (el) => el.hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40")))
        .on_hover((on, cx) => {
          if (on) this.hovered = a.address;
          else if (this.hovered === a.address) this.hovered = null;
          cx.notify();
        })
        .on_click(() => run("pane.focus", { pane: a.pane }))
        .when(Boolean(pic), el => el.child(div().id(`agent-fold-${a.address}`)
          .when(subs.length > 0, el => el.on_click((_e, cx) => {
            cx.stop_propagation();
            this.folded.has(a.address) ? this.folded.delete(a.address) : this.folded.add(a.address);
            cx.notify();
          })).child(pic)))
        .child(h_flex().flex_1().min_w(0).gap(5).items_center()
          .child(div().min_w(0).truncate().text_color(idle ? t.muted : t.foreground).child(name))
          .when(fitsMore, el => el.child(div().flex_1().min_w(0).truncate().text_color(t.dim).child(`\u00b7 ${also}`))))
        .when(Boolean(machine), el => el.child(div().text_size(10).text_color(t.dim).child(machine)))
        .when(subs.length > 0, el => el.child(fold(a, subs)))
        .when(this.hovered === a.address, el => el.child(pin))
        .when(Boolean(when) && !squeezed, el => el.child(div().flex_none().text_size(11).text_color(t.dim).child(duration(now - when))))
        .child(this.status(t, a, byPriority && !isPinned))
        .when(this.hovered === a.address || this.arming === a.address, el => el.child(this.closer(t, a.address, a.status)));
    };

    const forgeRow = (g) => h_flex()
      .id(`ag-${g.address}`)
      .px(squeezed ? 6 : 8)
      .h(26)
      .flex_none()
      .rounded(0)
      .border(1)
      .border_color(t.foreground + "00")
      .items_center()
      .gap(squeezed ? 5 : 8)
      .cursor_pointer()
      .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40"))
      .tooltip(g.grid ? `${g.title}: open its tab` : g.dir ? `${g.title}: open the run window` : `${g.ticket}: no run found`)
      .on_click((_e, cx) => {
        openRun(g);
        cx.notify();
      })
      .child(div().w(16).flex_none().flex().justify_center().text_color(t.accent).child(svg("mods/omarchy-chrome/forge.svg").size(14)))
      .child(div().flex_1().min_w(0).truncate().text_color(t.foreground).child(g.title))
      .when(g.subs.length > 0, (el) => el.child(fold(g, g.subs)))
      .child(this.status(t, { status: g.status }, byPriority));
    const forgeSquare = (g) => div()
      .id(`ag-${g.address}`)
      .size(30)
      .flex_none()
      .flex()
      .items_center()
      .justify_center()
      .rounded(0)
      .border(1)
      .border_color(t.border)
      .text_color(t[g.status] ?? t.accent)
      .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40"))
      .tooltip(g.title)
      .on_click(() => openRun(g))
      .child(svg("mods/omarchy-chrome/forge.svg").size(16));

    // Groups in list order: spaces (grouped) or priority sections. Agents of a
    // space are next to each other in agents(), so neighbours make a group.
    const groups = pinned.length ? [{ id: "pinned", label: "pinned", status: null, members: pinned }] : [];
    for (const a of rest) {
      const r = rankOf(a) || RANK.idle;
      const id = byPriority ? `sec-${r}` : `sp-${a.space}`;
      if (groups.at(-1)?.id === id) groups.at(-1).members.push(a);
      else groups.push({ id, label: byPriority ? SECTION[r] : a.space_name || "", status: byPriority ? SECTION_STATUS[r] : null, members: [a] });
    }

    // A group's header; it folds the group. Folded, it says how many and the most urgent state.
    const header = (g) => {
      const open = !this.folded.has(g.id);
      const top = g.members.reduce((m, a) => ((RANK[a.status] ?? 0) > (RANK[m] ?? 0) ? a.status : m), null);
      return h_flex()
        .id(g.id)
        .px(8)
        .pt(6)
        .h(26)
        .flex_none()
        .gap(6)
        .items_center()
        .text_size(11)
        .cursor_pointer()
        .hover((s) => s.text_color(t.foreground))
        .on_click((_e, cx) => {
          open ? this.folded.add(g.id) : this.folded.delete(g.id);
          cx.notify();
        })
        .child(div().truncate().text_color(t[g.status] ?? t.dim).child((g.label ?? "").toLowerCase()))
        .when(byPriority || !open, (el) => el.child(div().text_color(t.dim).child(String(g.members.length))))
        .child(div().flex_1())
        .when(!open, (el) => el
          .when(!byPriority && top && top !== "idle", (el) => el.child(this.status(t, { status: top }, true)))
          .child(svg("mods/omarchy-chrome/chevron-right.svg").size(11).flex_none().text_color(t.dim)));
    };
    // Forge runs join the section of their most urgent terminal (priority), or one "forge" group at the end.
    for (const g of collapsed ? [] : forgeGroups) {
      if (!byPriority) {
        if (groups.at(-1)?.id !== "forge") groups.push({ id: "forge", label: "forge", status: null, members: [] });
        groups.at(-1).members.push(g);
        continue;
      }
      const r = RANK[g.status] || RANK.idle;
      let grp = groups.find((x) => x.id === `sec-${r}`);
      if (!grp) {
        grp = { id: `sec-${r}`, label: SECTION[r], status: SECTION_STATUS[r] ?? null, members: [] };
        const at = groups.findIndex((x) => x.id.startsWith("sec-") && Number(x.id.slice(4)) < r);
        if (at < 0) groups.push(grp);
        else groups.splice(at, 0, grp);
      }
      grp.members.push(g);
    }
    const rows = collapsed
      ? [...list, ...forgeGroups].flatMap(withKids)
      : groups.flatMap((g) => [header(g), ...(this.folded.has(g.id) ? [] : g.members.flatMap(withKids))]);

    const st = shared("sidebar.folded") ?? {};
    const folded = !collapsed && st.agents === true;
    const flip = (_e, cx) => {
      const next = { ...st };
      if (folded) delete next.agents;
      else next.agents = true;
      setShared("sidebar.folded", next);
      // Same sizes as syncFolds in omarchy-chrome/fold.js, sent now so the click redraws at once.
      run("layout.resize", next.agents ? { id: "agents", px: 50 } : { id: "agents", weight: 2 });
      cx?.notify();
    };

    return v_flex()
      .size_full()
      .min_h(0)
      .bg(t.chrome)
      .pt(collapsed ? 0 : 10)
      .text_size(12)
      .when(!collapsed, (el) =>
        el.child(
          h_flex()
            .id("agents-head")
            .pl(18)
            .pr(10)
            .h(26)
            .flex_none()
            .items_center()
            .justify_between()
            .cursor_pointer()
            .on_click(flip)
            .child(
              h_flex()
                .items_center()
                .gap(6)
                .child(svg(`mods/omarchy-chrome/chevron-${folded ? "right" : "down"}.svg`).size(11).flex_none().text_color(t.dim))
                .child(svg("mods/omarchy-chrome/terminal.svg").size(14).flex_none().text_color(t.dim))
                .child(div().text_size(11).text_color(t.dim).child(`Agents ${headerCount(list, forgeGroups)}`)),
            )
            .child(
              div()
                .id("ag-sort")
                .text_size(11)
                .p(3)
                .rounded(0)
                .text_color(t.dim)
                .hover((s) => s.bg(t.foreground + "14").text_color(t.foreground))
                .on_click((_e, cx) => {
                  cx.stop_propagation();
                  openOverlay({ frame: "none", mod: "omarchy-agents", kind: "popup", width: 200, height: 140, props: { sortMenu: true } });
                })
                .tooltip(`Sort agents: ${sort.label}`)
                .child(svg(`mods/omarchy-chrome/${sort.icon}.svg`).size(14)),
            ),
        ),
      )
      .when(list.length === 0 && !forgeGroups.length && !collapsed && !folded, (el) =>
        el.child(div().px(12).text_size(12).text_color(t.dim).child("No agent status yet. Agents show up here when they report their status. Older versions and agents inside tmux may not.")),
      )
      .when(!folded, (el) => el.child(collapsed
        ? this.rail.render("agents-rail", rows, t.chrome, 10)
        : v_flex().id("ag-list").flex_1().min_h(0).px(10).pb(10).overflow_y_scrollbar().mode("always").children(rows)))
      .when(collapsed, (el) =>
        el.child(
          h_flex()
            .h(40)
            .flex_none()
            .items_center()
            .justify_center()
            .child(
              div()
                .id("collapse")
                .size(30)
                .flex()
                .items_center()
                .justify_center()
                .border(1)
                .border_color(t.foreground + "00")
                .bg(t.foreground + "0a")
                .text_color(t.muted)
                .tooltip("Expand sidebar")
                .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground))
                .on_click(toggleSidebar)
                .child(svg("mods/omarchy-chrome/chevron-right.svg").size(14)),
            ),
        ),
      );
  }
}
