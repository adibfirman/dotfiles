// The parts of the 'Go to…' picker that do not depend on its rows.
// It names no mod folder, so a byte-identical copy works in another mod.

import { div, svg } from "gpui-kit";
import { v_flex, h_flex, Input } from "gpui-base";
import { LIST_MAX } from "./frame-math.js";

export * from "./frame-math.js";

export function placeRow(el, fixed, top, h, scroll, height) {
  return fixed ? el.absolute().left(0).right(0).top(top - scroll).bottom(height - (top + h - scroll)) : el;
}

export function shell(t, { handle, onKey, children }) {
  return v_flex()
    .id("picker")
    .track_focus(handle)
    .w_full()
    .min_h(0)
    .p(18)
    .gap(10)
    .bg(t.popover)
    .text_size(13)
    .on_key_down(onKey)
    .children(children);
}

export function titleRow(t, title, onClose) {
  return h_flex()
    .items_center()
    .child(div().flex_1().text_size(15).font_semibold().text_color(t.foreground).child(title))
    .child(div().id("picker-esc").px(6).py(2).rounded(0).text_size(11).text_color(t.dim).cursor_pointer().hover((s) => s.bg(t.hover).text_color(t.foreground)).on_click(onClose).child("Esc"));
}

export function searchBox(t, input, iconPath) {
  return h_flex().h(36).flex_none().px(10).gap(8).items_center().rounded(0).border_1().border_color(t.accent).bg(t.background)
    .child(svg(iconPath).size(15).text_color(t.dim))
    .child(Input.new(input).flex_1().h_full().text_size(12.8).text_color(t.foreground));
}

export function listBox(t, { total, fixed, onSize, onWheel, children }) {
  return v_flex()
    .id("pk-list")
    .on_size_change(onSize)
    .h(Math.min(LIST_MAX, total))
    .min_h(0)
    .mb(6)
    .when(fixed, (el) => el.overflow_hidden().on_scroll_wheel(onWheel))
    .children(children);
}
