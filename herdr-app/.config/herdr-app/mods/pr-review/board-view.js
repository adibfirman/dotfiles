// pr-review board window: a top bar (times, Fetch, Check, close), the four groups on the left, and the selected card
// with its detail rows and actions on the right. It reads currentBoard() on each render, the same value as the sidebar.
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { theme, props, closeOverlay, exec, window as host } from "herdr";
import { groupCards, groupTitle, cardLabel, EMPTY_TEXT } from "./groups.js";
import { detailRows, actionsFor, prUrl } from "./cardview.js";
import { currentBoard, status, sendCommand } from "./io.js";
import { cardKey } from "./board.js";

// A Lucide icon from omarchy-chrome/; it takes the text color of its parent.
const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();

// Copy of ago() in ../prs/model.js: Herdr loads no file outside the mod folder.
function ago(iso, now = Date.now()) {
  const ms = Date.parse(iso);
  if (!iso || Number.isNaN(ms)) return "never";
  const s = Math.max(0, Math.round((now - ms) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

// Action label -> board command name. "Open PR" is not a command: it opens the browser.
const COMMAND = { Review: "review", "Review again": "review", "Mark seen": "seen", "Go to agent": "goto", Remove: "remove" };

export class BoardView extends View {
  init(_p, cx) {
    this.sel = null;
    cx.timer.every(1000, () => cx.notify());
  }

  button(t, id, label, onClick) {
    return div().id(id).h(26).px(10).flex().flex_none().items_center().rounded(6).text_size(12)
      .bg(t.raised).text_color(t.foreground).cursor_pointer().hover((s) => s.bg(t.hover))
      .on_click(() => onClick()).child(label);
  }

  act(card, label) {
    if (label === "Open PR") {
      exec(host().platform === "linux" ? "xdg-open" : "open", [prUrl(card)]);
      return;
    }
    const name = COMMAND[label];
    if (name) sendCommand(name, { key: cardKey(card.pr) });
  }

  bar(t, board) {
    const st = status();
    return h_flex().id("pr-board-bar").h(38).flex_none().px(12).gap(10).items_center().bg(t.chrome).border_b(1).border_color(t.border)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(div().font_semibold().text_size(12.5).child("Reviews"))
      .child(div().text_size(11).text_color(t.dim).child(`Slack fetch ${ago(board.last_fetch)} · GitHub check ${ago(board.last_check)}`))
      .when(st.fetching, (e) => e.child(div().text_size(11).text_color(t.working).child("fetching…")))
      .when(st.checking, (e) => e.child(div().text_size(11).text_color(t.working).child("checking…")))
      .when(Boolean(st.fetchError), (e) => e.child(div().min_w(0).truncate().text_size(11).text_color(t.blocked).tooltip(st.fetchError).child(st.fetchError)))
      .when(Boolean(st.checkError), (e) => e.child(div().min_w(0).truncate().text_size(11).text_color(t.blocked).tooltip(st.checkError).child(st.checkError)))
      .child(div().flex_1())
      .child(this.button(t, "pr-board-fetch", "Fetch", () => sendCommand("fetch")))
      .child(this.button(t, "pr-board-check", "Check", () => sendCommand("check")))
      .child(div().id("pr-board-close").flex_none().w(26).h(26).flex().items_center().justify_center().rounded(6).text_color(t.muted).cursor_pointer()
        .hover((s) => s.bg(t.hover).text_color(t.foreground)).tooltip("Close this window")
        .on_click(() => closeOverlay(props().overlay)).child(ico("x", 14)));
  }

  list(t, groups) {
    const total = groups.reduce((n, g) => n + g.cards.length, 0);
    const col = v_flex().id("pr-board-list").w(300).flex_none().min_h(0).overflow_y_scrollbar().border_r(1).border_color(t.border).p(8).gap(10);
    if (total === 0) col.child(div().text_size(12).text_color(t.dim).child(EMPTY_TEXT));
    for (const g of groups) {
      col.child(v_flex().gap(2)
        .child(div().px(6).py(2).text_size(11).font_semibold().text_color(t.muted).child(groupTitle(g)))
        .children(g.cards.map((c) => {
          const on = cardKey(c.pr) === this.sel;
          return v_flex().id(`pr-board-card-${cardKey(c.pr)}`).px(8).py(5).rounded(6).cursor_pointer().bg(on ? t.hover : t.background)
            .hover((s) => s.bg(t.hover))
            .on_click((_e, cx) => {
              this.sel = cardKey(c.pr);
              sendCommand("select", { key: cardKey(c.pr) });
              cx.notify();
            })
            .child(div().text_size(12).font_semibold().truncate().child(cardLabel(c)))
            .child(div().text_size(11).text_color(t.dim).truncate().child(String(c.title ?? "")));
        })));
    }
    return col;
  }

  detail(t, card) {
    if (!card) return div().flex_1().flex().items_center().justify_center().text_size(12).text_color(t.dim).child("Select a card");
    return v_flex().id("pr-board-detail").flex_1().min_w(0).min_h(0).overflow_y_scrollbar().p(14).gap(10)
      .child(h_flex().gap(8).flex_wrap().children(actionsFor(card).map((label) => this.button(t, `pr-board-act-${label}`, label, () => this.act(card, label)))))
      .child(v_flex().gap(6).children(detailRows(card).map(([k, v]) =>
        h_flex().gap(10).items_start()
          .child(div().w(100).flex_none().text_size(11.5).text_color(t.dim).child(k))
          .child(div().flex_1().min_w(0).text_size(12).child(v)))));
  }

  render() {
    const t = theme();
    const board = currentBoard();
    const groups = groupCards(board.cards);
    const card = board.cards.find((c) => cardKey(c.pr) === this.sel);
    return v_flex().id("pr-board").size_full().min_h(0).bg(t.background).text_color(t.foreground)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(this.bar(t, board))
      .child(h_flex().flex_1().min_h(0)
        .child(this.list(t, groups))
        .child(this.detail(t, card)));
  }
}

export default BoardView;
