// pr-review: the "reviews" section of the sidebar, and the two windows it opens. props.part picks the view:
//   "board":    the review board window (board-view.js), opened by a click on the header or on a row.
//   "settings": the settings dialog (settings-view.js), opened by the settings icon.
//   none:      the sidebar section. It also starts the engine (engine.js), so the fetch and check timers run while
//              herdr-app runs, with no window open.
// The sidebar and the window read one value, currentBoard().
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { theme, openOverlay, run, shared, setShared, layout, props } from "herdr";
import { BoardView } from "./board-view.js";
import { SettingsView } from "./settings-view.js";
import { startEngine } from "./engine.js";
import { groupCards, visibleGroups, groupTitle, cardLabel, headerText, EMPTY_TEXT, railCount } from "./groups.js";
import { currentBoard, loadBoard, sendCommand } from "./io.js";
import { cardKey } from "./board.js";

// A Lucide icon from omarchy-chrome/; it takes the text color of its parent.
const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();

const PARTS = { board: BoardView, settings: SettingsView };
// The board window writes a heartbeat to shared "pr-review.window" ({ id, at }). Herdr tells a mod nothing when a
// window closes, so a heartbeat older than this means the window is closed.
const BEAT_MS = 3000;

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

export default class PrReview extends View {
  init(_props, cx) {
    const part = props()?.part;
    const Part = PARTS[part];
    if (Part) {
      this.inner = new Part();
      this.inner.init(_props, cx);
      if (part === "board") this.beat(cx);
      return;
    }
    startEngine(cx);
    loadBoard();
    cx.timer.every(1000, (cx) => cx.notify());
  }

  // The board window: tell the sidebar that it is open.
  beat(cx) {
    const mark = () => {
      const id = props()?.overlay;
      if (id !== undefined && id !== null) setShared("pr-review.window", { id, at: Date.now() });
    };
    mark();
    cx.timer.every(1000, mark);
  }

  // Do nothing when the board window is open. Else open it: a fixed key makes Herdr replace a window with the same key.
  openBoard() {
    const win = shared("pr-review.window");
    if (win && Date.now() - win.at < BEAT_MS) return;
    const id = openOverlay({
      kind: "window",
      key: "pr-review",
      width: 0.8,
      height: 0.8,
      layout: { type: "block", content: { mod: "pr-review", props: { part: "board" } } },
    });
    setShared("pr-review.window", { id, at: Date.now() });
  }

  openSettings() {
    openOverlay({ mod: "pr-review", kind: "dialog", width: 520, height: 560, props: { part: "settings" } });
  }

  row(t, card) {
    const key = cardKey(card.pr);
    return v_flex().id(`reviews-card-${key}`).px(8).py(4).rounded(6).cursor_pointer().hover((s) => s.bg(t.foreground + "14"))
      .on_click(() => {
        this.openBoard();
        sendCommand("select", { key });
      })
      .child(div().text_size(12).truncate().text_color(t.foreground).child(cardLabel(card)))
      .child(div().text_size(11).truncate().text_color(t.dim).child(String(card.title ?? "")));
  }

  render() {
    if (this.inner) return this.inner.render();
    const t = theme();
    const collapsed = narrow();
    const cards = currentBoard().cards;
    const groups = visibleGroups(groupCards(cards));
    const st = shared("sidebar.folded") ?? {};
    const folded = !collapsed && st.reviews === true;
    const toggleFold = (_e, cx) => {
      const next = { ...st };
      if (folded) delete next.reviews;
      else next.reviews = true;
      setShared("sidebar.folded", next);
      // Resize the Reviews section at once, as omarchy-chrome/fold.js does for the other sections.
      run("layout.resize", next.reviews ? { id: "reviews", px: 50 } : { id: "reviews", weight: 1 });
      cx?.notify();
    };
    const review = h_flex().id("reviews-open").h(26).items_center().gap(6).cursor_pointer().text_size(11).text_color(t.dim)
      .hover((s) => s.text_color(t.foreground)).tooltip("Open the review board").on_click((_e, cx) => { cx.stop_propagation(); this.openBoard(); })
      .child(ico("git-pull-request", 14))
      .child(collapsed ? String(railCount(cards)) : headerText(cards.length));
    const settingsBtn = div().id("reviews-settings").size(22).flex_none().flex().items_center().justify_center().rounded(0)
      .border(1).border_color(t.foreground + "00")
      .hover((s) => s.bg(t.foreground + "14").border_color(t.foreground + "40").text_color(t.foreground))
      .tooltip("Review settings").on_click((_e, cx) => { cx.stop_propagation(); this.openSettings(); })
      .child(ico("settings", 14));
    return v_flex().size_full().min_h(0).bg(t.chrome).pt(10).text_size(12)
      .child(h_flex().id("reviews-head").h(26).flex_none().when(collapsed, (el) => el.justify_center()).when(!collapsed, (el) => el.pl(18).pr(10).justify_between().cursor_pointer().on_click(toggleFold)).items_center().text_size(11).text_color(t.dim)
        .child(h_flex().items_center().gap(6)
          .when(!collapsed, (el) => el.child(ico(`chevron-${folded ? "right" : "down"}`, 11)))
          .child(review))
        .when(!collapsed, (el) => el.child(settingsBtn)))
      .when(!collapsed && !folded, (el) => el.child(v_flex().id("reviews-list").flex_1().min_h(0).px(10).pt(6).pb(10).gap(2).overflow_y_scrollbar().mode("always")
        .when(!cards.length, (e) => e.child(div().px(8).text_size(12).text_color(t.dim).child(EMPTY_TEXT)))
        .children(groups.map((g) => v_flex().gap(2).mb(6)
          .child(div().px(8).py(2).text_size(11).font_semibold().text_color(t.muted).child(groupTitle(g)))
          .children(g.cards.map((c) => this.row(t, c)))))));
  }
}
