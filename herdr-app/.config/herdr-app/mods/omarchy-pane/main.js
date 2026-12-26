// A pane's header, for layouts that frame their panes:
//   { "tab": "active", "pane": { "header": { "content": { "mod": "omarchy-pane" } } } }
// Shows the program's icon (the app's program table), the agent's name or
// the terminal's title, the folder, and the agent's status; buttons split, zoom and close
// this pane. Props from the app: { pane, terminal }. Click: focus the pane.

import { View, div, svg, image } from "gpui-kit";
import { h_flex } from "gpui-base";
import { panes, terminals, props, run, theme, home, shared, setShared, openOverlay, notify } from "herdr";
import { openChat as openConversation, showTerminal, presentationPane, currentPresentation } from "./presentation.js";
import { requestClose } from "./close.js";

function icon(p, size, color) {
  if (!p?.icon) return null;
  return p.tint ? svg(p.icon).size(size).flex_none().text_color(color) : image(p.icon).w(size).h(size).flex_none();
}

function folder(cwd) {
  if (!cwd) return "";
  const h = home();
  return cwd === h ? "~" : cwd.startsWith(h + "/") ? "~" + cwd.slice(h.length) : cwd;
}

function isChatAgent(p, term) {
  if (term?.state !== "live") return false;
  const info = `${p?.app ?? ""} ${term?.report?.app ?? ""} ${term?.foreground?.name ?? ""} ${term?.program?.key ?? ""} ${term?.argv?.[0] ?? ""}`;
  return /claude|codex|\b(agy|antigravity)\b/i.test(info);
}

function forgeRunFor(term) {
  const label = term?.labels?.forge;
  if (typeof label !== "string" || !label.endsWith("/chat")) return null;
  const ticket = label.slice(0, -5);
  return (shared("forge.runs") ?? []).find((r) => r?.ticket === ticket) ?? null;
}

export default class Pane extends View {
  init() {
    this.hovered = false;
    this.moving = false;
  }

  me() {
    return props()?.presentation ? presentationPane(currentPresentation() ?? props(), panes()) : panes().find((p) => p.pane === props()?.pane);
  }

  // A tab's only pane has nothing to zoom over.
  alone(p) {
    return panes().filter((other) => other.tab === p.tab).length === 1;
  }

  selectView(p, term, mode, cx) {
    if (!p || !term || this.moving) return;
    const inChat = Boolean(props()?.presentation);
    if ((mode === "chat" && inChat) || (mode === "tui" && !inChat)) return;
    this.moving = true;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        const target = { pane: p.pane, tab: p.tab, terminal: term.address };
        if (mode === "chat") await openConversation(target);
        else await showTerminal(target);
      } catch (e) {
        notify({ title: mode === "chat" ? "Couldn't open chat" : "Couldn't switch to TUI", body: String(e?.message ?? e), level: "error" });
      }
      this.moving = false;
      cx.notify();
    });
  }

  viewToggle(t, p, term, inChat) {
    const seg = (id, label, active, mode) =>
      div()
        .id(id)
        .px(7)
        .h(18)
        .flex()
        .items_center()
        .rounded(0)
        .text_size(11)
        .cursor_pointer()
        .when(active, (el) => el.bg(t.foreground + "1e").text_color(t.foreground).font_semibold())
        .when(!active, (el) => el.text_color(t.dim).hover((s) => s.bg(t.foreground + "0f").text_color(t.foreground)))
        .on_click((_e, cx) => {
          cx.stop_propagation();
          this.selectView(p, term, mode, cx);
        })
        .child(label);
    return h_flex()
      .id(`ph-view-toggle-${p.pane}`)
      .flex_none()
      .items_center()
      .rounded(0)
      .border_1()
      .border_color(t.border)
      .bg(t.surface)
      .when(this.moving, (el) => el.opacity(0.6))
      .child(seg(`ph-mode-chat-${p.pane}`, "Chat", inChat, "chat"))
      .child(div().w(1).h(12).bg(t.border))
      .child(seg(`ph-mode-tui-${p.pane}`, "TUI", !inChat, "tui"));
  }

  button(t, id, icon, command, args) {
    return div()
      .id(id)
      .p(3)
      .rounded(0)
      .border_1()
      .border_color(t.surface)
      .text_color(t.dim)
      .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground))
      .on_click((_e, cx) => {
        cx.stop_propagation();
        if (command === "pane.close") requestClose(command, args);
        else run(command, args);
      })
      .child(svg(`mods/omarchy-pane/${icon}.svg`).size(14));
  }

  render(cx) {
    const t = theme();
    const inChat = Boolean(props()?.presentation);
    const p = this.me();
    if (!p) {
      if (!inChat) return div();
      return h_flex()
        .id("pane-head-fallback")
        .size_full()
        .px(10)
        .gap(8)
        .items_center()
        .bg(t.background)
        .border_b(1)
        .border_color(t.border)
        .text_size(12)
        .child(div().flex_1().truncate().text_color(t.dim).child("Chat"))
        .child(
          div()
            .id("ph-fallback-tui")
            .px(8)
            .h(20)
            .flex()
            .items_center()
            .rounded(0)
            .border_1()
            .border_color(t.border)
            .bg(t.surface)
            .text_size(11)
            .text_color(t.foreground)
            .cursor_pointer()
            .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40"))
            .on_click((_e, cx) => {
              cx.stop_propagation();
              run("layout.select", { stack: "conversation-view", child: "main" });
            })
            .child("TUI")
        );
    }
    // The icon names the program; the header says what it works on: its title, else the folder.
    const clean = (p.title ?? "").replace(/^[^\p{L}\p{N}]+/u, "").trim();
    // A shell's title is often just its terminal address ("t4c"), which says nothing either.
    const own = clean && clean !== p.program?.name && clean !== "Claude Code" && clean !== p.terminal ? clean : "";
    const name = own || folder(p.cwd).split("/").pop() || p.program?.name || "shell";
    const pic = icon(p.program, 14, t.dim);
    const st = p.status;
    const pane = p.pane;
    const term = p.terminal ? terminals().find((x) => x.address === p.terminal) ?? null : null;
    const forgeRun = forgeRunFor(term);
    const agent = isChatAgent(p, term);
    return h_flex()
      .id(`pane-head-${pane}${inChat ? "-chat" : ""}`)
      .size_full()
      .px(10)
      .gap(8)
      .items_center()
      .bg(t.background)
      .border_b(1)
      .border_color(t.border)
      .text_size(12)
      .on_hover((hovered, cx) => { this.hovered = hovered; cx.notify(); })
      .on_click(() => { if (!inChat) run("pane.focus", { pane }); })
      .when(Boolean(pic), (el) => el.child(pic))
      .child(div().flex_none().truncate().max_w(260).font_medium().text_color(t.foreground).child(name))
      .child(div().flex_1().truncate().text_color(t.dim).child(folder(p.cwd) !== name ? folder(p.cwd) : ""))
      .when(st === "working", el => el.child(svg("mods/omarchy-pane/spinner.svg").size(12).flex_none().text_color(t.working).spin(900)))
      .when(st === "blocked", el => el.child(div().flex_none().px(6).h(18).flex().items_center().rounded(0).bg(t.blocked + "26").text_size(10.5).font_semibold().text_color(t.blocked).child("Needs you")))
      .when(st === "done", el => el.child(div().size(7).flex_none().rounded(0).bg(t.done)))
      .when(Boolean(forgeRun), (el) => el
        .child(
          h_flex()
            .id(`ph-forge-${pane}`)
            .h(20)
            .px(6)
            .gap(4)
            .items_center()
            .rounded(0)
            .border_1()
            .border_color(t.border)
            .bg(t.surface)
            .text_size(11)
            .text_color(t.foreground)
            .cursor_pointer()
            .tooltip("Open Forge window")
            .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40"))
            .on_click((_e, cx) => {
              cx.stop_propagation();
              setShared("forge.open", { dir: forgeRun.dir, at: Date.now() });
            })
            .child(svg("mods/omarchy-chrome/forge.svg").size(12).flex_none().text_color(t.accent))
            .child("Forge")
        )
        .child(
          div()
            .id(`ph-forge-settings-${pane}`)
            .p(3)
            .rounded(0)
            .border_1()
            .border_color(t.surface)
            .text_color(t.dim)
            .cursor_pointer()
            .tooltip("Forge run settings")
            .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground))
            .on_click((_e, cx) => {
              cx.stop_propagation();
              openOverlay({ mod: "forge-models", kind: "dialog", width: 680, height: 640, props: { run: forgeRun.dir, title: forgeRun.title } });
            })
            .child(svg("mods/omarchy-chrome/settings.svg").size(14))
        ))
      .when(agent && inChat, (el) => el
        .child(
          div()
            .id(`ph-search-${pane}`)
            .p(3)
            .rounded(0)
            .border_1()
            .border_color(t.surface)
            .text_color(t.dim)
            .cursor_pointer()
            .tooltip("Search chat")
            .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground))
            .on_click((_e, cx) => {
              cx.stop_propagation();
              run("chat.search");
            })
            .child(svg("mods/chat/icons/search.svg").size(14))
        ))
      // A zoomed pane shows only its unzoom button, always.
      .when(!inChat && p.zoomed, el => el.child(this.button(t, `ph-z-${pane}`, "unzoom", "pane.zoom", { pane })))
      .when(!inChat && this.hovered && !p.zoomed, el => el
        .child(this.button(t, `ph-r-${pane}`, "split-right", "pane.split", { direction: "right", pane }))
        .child(this.button(t, `ph-d-${pane}`, "split-down", "pane.split", { direction: "down", pane }))
        .child(this.button(t, `ph-x-${pane}`, "close", "pane.close", { pane }))
        .when(!this.alone(p), (e) => e.child(this.button(t, `ph-z-${pane}`, "zoom", "pane.zoom", { pane }))))
      .when(agent, (el) => el.child(this.viewToggle(t, p, term, inChat)));
  }
}
