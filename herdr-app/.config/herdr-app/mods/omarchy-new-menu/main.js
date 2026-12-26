import { surface, menuRow, UI } from "./ui.js";
import { View, div, svg, image } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { theme, spaces, panes, knownAgents, run, openOverlay, closeOverlay, props, window, keys, shared, setShared, notify } from "herdr";

const outOfForge = (cwd) => cwd.replace(/\/\.forge(\/.*)?$/, "");

function workFolder(space, allPanes) {
  if (!space) return null;
  const tabs = new Set((space.tabs ?? []).map(x => x.id));
  const score = new Map();
  for (const p of allPanes) if (tabs.has(p.tab) && p.cwd) {
    const cwd = outOfForge(p.cwd);
    score.set(cwd, (score.get(cwd) ?? 0) + (p.status ? 2 : 1));
  }
  if (space.folder) score.set(space.folder, (score.get(space.folder) ?? 0) + 0.5);
  let best = null, top = 0;
  for (const [folder, n] of score) if (n > top) [best, top] = [folder, n];
  return best ?? space.folder ?? null;
}

// The last agents each machine reported, shown at once while knownAgents() checks again.
const KNOWN = "new-menu.agents";

function shortcut(name) {
  const k = keys().find(b => b.section === "global" && b.action === name);
  if (!k?.keys.trim()) return "";
  const mac = window()?.platform === "macos";
  const names = mac ? { ctrl: "⌃", alt: "⌥", shift: "⇧", cmd: "⌘", fn: "fn" } : { ctrl: "Ctrl", alt: "Alt", shift: "Shift", cmd: "Super", fn: "Fn" };
  const alias = { secondary: mac ? "cmd" : "ctrl", super: "cmd", win: "cmd" };
  return k.keys.trim().split(/\s+/).map(stroke => {
    const parts = stroke.split("-");
    let key = parts.pop();
    if (key === "") { key = "-"; parts.pop(); }
    const held = new Set(parts.map(m => alias[m.toLowerCase()] ?? m.toLowerCase()));
    if (/^[A-Z]$/.test(key)) held.add("shift");
    const label = key.length === 1 ? key.toUpperCase() : key[0].toUpperCase() + key.slice(1).toLowerCase();
    return [...Object.keys(names).filter(m => held.has(m)).map(m => names[m]), label].join(mac ? "" : "+");
  }).join(" ");
}

export default class NewMenu extends View {
  init(_props, cx) {
    const machine = spaces().find(s => s.active)?.machine;
    const where = machine ?? "";
    this.agents = shared(KNOWN)?.[where] ?? [];
    this.handle = cx.focus_handle();
    this.handle.focus();
    cx.spawn(async cx => {
      try {
        this.agents = await knownAgents({ on: machine });
        setShared(KNOWN, { ...shared(KNOWN), [where]: this.agents });
      }
      catch { this.failed = true; }
      cx.notify();
    });
  }
  row(id, icon, name, action, hint = "", enabled = true) {
    const t = theme();
    return menuRow(t, h_flex().id(id)).flex_none()
      .text_color(enabled ? t.foreground : t.dim).when(enabled, el => el.hover(s => s.bg(t.selected)))
      .on_click(() => { if (enabled) { closeOverlay(props().overlay); action(); } })
      .child(icon).child(div().flex_1().min_w(0).truncate().child(name)).child(div().text_size(11).text_color(t.dim).child(hint));
  }
  startForgeChat(space) {
    const cwd = workFolder(space, panes());
    if (!cwd) {
      notify({ title: "Forge Chat", body: "Active space has no folder.", level: "error" });
      return;
    }
    setShared("forge.startChat", { space: space?.id ?? null, cwd, at: Date.now() });
  }
  render() {
    const t = theme();
    const space = spaces().find(s => s.active);
    const installed = this.agents.filter(a => a.installed);
    const choices = this.failed ? installed : [...installed, ...this.agents.filter(a => !a.installed).slice(0, 2)];
    const existingPrTab = space ? panes().find(p => p.mod === "pr-review" && space.tabs.some(tb => tb.id === p.tab))?.tab : null;
    const openPrReview = () => existingPrTab
      ? run("tab.select", { id: existingPrTab })
      : run("tab.new", { name: "Review PR", space: space?.id, mod: "pr-review", props: { part: "board" } });
    return surface(t, v_flex(), "menu").min_h(0).w_full().h(Math.min(547, 195 + UI.menuHeight + Math.max(1, choices.length + (this.failed ? 1 : 0)) * UI.menuHeight)).p(5).text_size(12.8)
      .id("new-menu").track_focus(this.handle)
      .on_key_down((e) => {
        if (e.modifiers.control || e.modifiers.platform || e.modifiers.alt) return;
        const agent = /^[1-9]$/.test(e.key) ? installed[Number(e.key) - 1] : null;
        if (!agent) return;
        closeOverlay(props().overlay);
        run("tab.new", { name: agent.name, space: space?.id, argv: agent.run });
      })
      .child(this.row("terminal", svg("icons/shell.svg").size(14), "Terminal", () => run("tab.new", { space: space?.id }), shortcut("tab.new")))
      .child(this.row("forge-chat", svg("mods/omarchy-chrome/forge.svg").size(14).text_color(t.accent), "Forge Chat", () => this.startForgeChat(space), "", Boolean(space)))
      .child(this.row("pr-review", svg("mods/omarchy-chrome/git-pull-request.svg").size(14).text_color(t.foreground), "Review PR", openPrReview))
      .child(div().px(9).pt(8).pb(4).text_size(11).text_color(t.dim).child("Start an agent"))
      .child(v_flex().flex_1().min_h(0).overflow_y_scrollbar()
        .children(choices.map((a, i) => this.row(a.key, a.tint ? svg(a.icon).size(14).text_color(t.foreground) : image(a.icon).size(14), a.name,
          () => run("tab.new", { name: a.name, space: space?.id, argv: a.run }), a.installed ? (i < 9 ? String(i + 1) : "") : "not installed", a.installed)))
        .when(this.failed || this.agents.length === 0, el => el.child(div().px(9).py(6).text_color(t.dim).child(this.failed ? "Could not check installed agents" : "Checking installed agents…"))))
      .child(div().h(1).mx(4).my(5).bg(t.border))
      .child(this.row("space", div().w(14).child("+"), "New space", () => run("space.new"), shortcut("space.new")))
      .child(this.row("worktree", svg("mods/omarchy-new-menu/branch.svg").size(14), "New worktree…", () => openOverlay({ frame: "none", mod: "omarchy-worktree", kind: "dialog", width: 460, height: 280, props: { space: space?.id, folder: panes().find(p => p.focused)?.cwd, action: "new" } }), "", Boolean(space)))
      .child(this.row("worktree-open", svg("mods/omarchy-new-menu/branch.svg").size(14), "Open worktree\u2026", () => openOverlay({ frame: "none", mod: "omarchy-worktree", kind: "dialog", width: 560, height: 480, props: { space: space?.id, folder: panes().find(p => p.focused)?.cwd, action: "open" } }), "", Boolean(space)));
  }
}
