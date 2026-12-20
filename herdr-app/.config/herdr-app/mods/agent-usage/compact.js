// A compact view of the widget's current quota inputs. No dashboard state.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { closeOverlay, settings, theme } from "herdr";
import { dur, levelColor, shortWhen } from "./limits.js";
import { button } from "./settings-ui.js";
import { agentIcon } from "./usage-icon.js";

function limit(t, poll, row, now) {
  const title = row.weekly ? row.label + " week" : row.month ? row.label + " month" : row.label;
  const color = row.old ? t.muted : levelColor(row.level, t);
  const card = v_flex().flex_none().w_full().gap(8).p(13).rounded(9).bg(t.surface);
  card.child(h_flex().items_center().gap(8)
    .child(agentIcon(row.agent, 16))
    .child(div().flex_1().min_w(0).font_semibold().child(title))
    .child(div().flex_none().font_semibold().text_color(row.reset ? t.muted : t.foreground)
      .child(row.reset ? row.words : row.pct + "% used")));
  if (row.reset) return card;
  const reset = row.month ? "Resets in " + dur(row.resets - now) : "Resets " + shortWhen(row.resets, now);
  const words = row.old ? "Read " + dur(now - row.at) + " ago" : row.words;
  return card.child(poll.track(t, row, 5, 9))
    .child(h_flex().w_full().flex_wrap().justify_between().gap(4).text_size(12)
      .child(div().text_color(!row.old && row.level === "ok" ? t.foreground : color).child(words))
      .child(div().text_color(t.muted).child(reset)));
}

export function compactView(view, poll) {
  const t = theme(), now = Date.now(), rows = poll.compactRows(now);
  const height = (globalThis.window?.viewport_size?.().height ?? 900) / (settings()?.zoom || 1);
  const body = div().id("limits-body").flex_1().min_h(0).overflow_y_scrollbar();
  const list = v_flex().px(16).pb(16).gap(8);
  for (const row of rows) list.child(limit(t, poll, row, now));
  if (!rows.length) {
    list.child(v_flex().items_center().gap(10).p(18).rounded(9).bg(t.surface)
      .child(div().text_color(t.muted).child(poll.allHidden ? "Limits hidden" : "No reading yet"))
      .child(button(t, "manage-limits", "Manage subscriptions", () => view.openSettings())));
  }
  const close = () => closeOverlay(view.overlay);
  const refresh = cx => view.refreshLimits(cx);
  // Reserve the header and bottom inset, then one card and gap per
  // window. Long names and smaller viewports can scroll inside the list.
  const size = rows.length ? rows.reduce((h, row) => h + (row.reset ? 55 : 94), 65) : 180;
  return v_flex().id("usage-limits").w_full().h(Math.min(size, Math.max(1, height * 0.85 - 2))).min_h(0)
    .bg(t.popover).text_color(t.foreground).text_size(13).track_focus(view.handle).tab_index(0).tab_stop(false)
    .on_key_down((e, cx) => {
      if (e.key === "escape") { cx.stop_propagation(); close(); }
      if (e.key === "r") { cx.stop_propagation(); refresh(cx); }
      if (e.key === "h") { cx.stop_propagation(); view.flipNames(); }
    })
    .child(h_flex().flex_none().px(16).py(14).gap(6).items_center().flex_wrap()
      .child(div().flex_1().min_w(100).font_semibold().text_size(17).child("Agent limits"))
      .child(button(t, "limits-settings", "Settings", () => view.openSettings()))
      .child(button(t, "limits-refresh", poll.refreshing ? "Refreshing…" : "Refresh", refresh))
      .child(button(t, "limits-close", "Close Agent Usage", close, "x")))
    .child(body.child(list));
}
