// Find a forge run. Type to filter, ↑/↓ and Enter to open its window, Esc to leave.
// The list is `forge runs --json`, the same command and order as the projects list.
// Enter asks `forge-runs` to open the run window through the shared value "forge.open".
// An unread run has a bright title and a read run a dim one: the same rule and colors as the `forge-runs` sidebar row.

import { View, div } from "gpui-kit";
import { h_flex, InputState } from "gpui-base";
import { shell, titleRow, searchBox, listBox, moveAt, layoutStrip, followWheel, placeRow, rowVisible } from "./frame.js";
import { parseRuns, filterRuns, runTitle, statusWord, isUnread, EMPTY_TEXT } from "./runs.js";
import { exec, home, theme, settings, props, closeOverlay, setShared, shared } from "herdr";

const ROW_H = 32;

export default class ForgePicker extends View {
  init(_props, cx) {
    this.closed = false;
    this.filter = "";
    this.runs = [];
    this.loaded = false;
    this.at = 0;
    this.scroll = 0;
    this.handle = cx.focus_handle();
    this.input = InputState.new({ placeholder: "Find a forge run…" });
    this.input.on("change", (_e, cx) => {
      this.filter = this.input.value();
      this.at = 0;
      cx.notify();
    });
    this.input.on("submit", (_e, cx) => this.go(this.shown()[this.at], cx));
    this.input.focus();
    cx.timer.after(600, () => { if (!this.closed) this.input.focus(); });
    cx.spawn(async (cx) => {
      const r = await exec(`${home()}/.local/bin/forge`, ["runs", "--json"], { timeout: 20000 }).catch(() => null);
      if (r?.code === 0) this.runs = parseRuns(r.stdout);
      this.loaded = true;
      cx.notify();
    });
  }

  shown() {
    return filterRuns(this.runs, this.filter);
  }

  close() {
    closeOverlay(props().overlay);
  }

  go(f, _cx) {
    if (!f || this.closed) return;
    this.closed = true;
    // Write before close: closing the popup can cancel the code after it.
    setShared("forge.open", { dir: f.dir, at: Date.now() });
    this.close();
  }

  render() {
    const t = theme();
    // Read once per draw: the picker does not draw again when these change.
    const unread = shared("forge.unread");
    const openRun = shared("forge.window")?.run;
    const rows = this.shown();
    this.at = Math.min(this.at, Math.max(0, rows.length - 1));
    const s = layoutStrip(rows.map(() => ROW_H), this.at, this.scroll, this.listHeight);
    this.scroll = s.scroll;

    const row = (f, i) =>
      h_flex()
        .id(`fp-${f.dir}`)
        .mx(4)
        .px(10)
        .h(ROW_H)
        .rounded(0)
        .gap(10)
        .items_center()
        .cursor_pointer()
        .when(i === this.at, (el) => el.bg(t.hover))
        .hover((st) => st.bg(t.hover))
        .on_click((_e, cx) => this.go(f, cx))
        .child(div().flex_1().truncate().text_color(isUnread(f, unread, openRun) ? t.foreground : t.muted).child(runTitle(f)))
        .child(div().text_size(11).text_color(t.dim).child(statusWord(f)));

    const children = rows
      .map((f, i) => (rowVisible(s.fixed, s.tops[i], ROW_H, this.scroll, s.height) ? placeRow(row(f, i), s.fixed, s.tops[i], ROW_H, this.scroll, s.height) : null))
      .filter(Boolean);
    if (rows.length === 0 && this.loaded) {
      children.push(div().px(10).h(ROW_H).text_color(t.dim).child(EMPTY_TEXT));
    }

    const onKey = (e, cx) => {
      if (e.key === "escape") return this.close();
      if (e.key === "enter") {
        cx.stop_propagation();
        return this.go(rows[this.at], cx);
      }
      const next = moveAt(e.key, this.at, rows.length);
      if (next === null) return;
      this.at = next;
      cx.stop_propagation();
      cx.notify();
    };

    return shell(t, {
      handle: this.handle,
      onKey,
      children: [
        titleRow(t, "Forge runs", () => this.close()),
        searchBox(t, this.input, "mods/forge-picker/search.svg"),
        listBox(t, {
          total: Math.max(ROW_H, s.total),
          fixed: s.fixed,
          onSize: (size, cx) => {
            this.listHeight = size.height / settings().zoom;
            cx.notify();
          },
          onWheel: (e, cx) => {
            this.scroll = Math.max(0, Math.min(this.scroll - e.delta.y, s.maxScroll));
            this.at = followWheel(this.at, this.scroll, s.height, rows.map((_f, i) => ({ top: s.tops[i], h: ROW_H })));
            cx.notify();
          },
          children,
        }),
      ],
    });
  }
}
