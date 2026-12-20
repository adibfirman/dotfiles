// The same controls for all tabs of Agent Usage.
import { div, svg } from "gpui-kit";
import { h_flex, v_flex, Input } from "gpui-base";
import { agentIcon } from "./usage-icon.js";

export function button(t, id, label, action, glyph = null, primary = false) {
  const b = h_flex().id(id).h(28).flex_none().items_center().justify_center().rounded(6)
    .text_size(12.5).font_semibold().text_color(primary ? t.solid_foreground : t.foreground)
    .tab_index(0).role("button").accessibility_label(label).focus(s => s.border_1().border_color(t.accent))
    .cursor_pointer().hover(s => s.bg(primary ? t.accent : t.hover)).on_click((_e, cx) => action(cx));
  return glyph ? b.w(28).tooltip(label).child(svg(`mods/omarchy-chrome/${glyph}.svg`).size(14))
    : b.px(10).border_1().border_color(t.border).bg(primary ? t.solid : t.raised).child(label);
}

export function toggle(t, id, label, on, action) {
  return h_flex().id(id).w(32).h(18).rounded(9).p(2).flex_none().items_center().cursor_pointer()
    .bg(on ? t.accent : t.input).when(on, el => el.justify_end()).tooltip(label)
    .tab_index(0).role("switch").accessibility_label(label + (on ? ", on" : ", off"))
    .focus(s => s.border_1().border_color(t.foreground)).on_click((_e, cx) => action(cx))
    .child(div().size(14).rounded(7).bg(on ? t.accent_foreground : t.foreground));
}

export function segmented(t, id, items, selected, choose) {
  return h_flex().flex_none().p(2).gap(2).rounded(8).bg(t.background).border_1().border_color(t.border)
    .children(items.map(([key, label]) => {
      const current = key === selected;
      return div().id(`${id}-${key}`).px(10).py(4).rounded(6).text_size(13)
        .bg(current ? t.raised : "#00000000").text_color(current ? t.foreground : t.muted)
        .when(current, el => el.font_semibold())
        .when(!current, el => el.tab_index(0).role("button").accessibility_label(label).focus(s => s.border_1().border_color(t.accent))
          .cursor_pointer().hover(s => s.text_color(t.foreground))
          .on_click((_e, cx) => choose(key, cx))).child(label);
    }));
}

export function section(t, title, description, action = null) {
  const name = div().font_semibold().text_size(15).child(title);
  return v_flex().w_full().flex_none().gap(4)
    .child(action ? h_flex().items_center().flex_wrap().gap(8).child(name.flex_grow(1)).child(action) : name)
    .child(caption(t, description).pb(6));
}

export function caption(t, text, color = t.muted) {
  return div().text_size(12.5).line_height("17px").text_color(color).child(text);
}

export function row(t, name, detail, controls, agent) {
  const title = h_flex().flex_grow(1).flex_basis(160).min_w(0).gap(10).items_center();
  if (agent) title.child(agentIcon(agent, 17));
  title.child(v_flex().flex_1().min_w(0).gap(3)
    .child(div().text_size(13.5).font_semibold().child(name))
    .when(Boolean(detail), el => el.child(caption(t, detail))));
  return h_flex().w_full().flex_none().items_center().flex_wrap().gap(10).px(14).py(10).rounded(8).bg(t.surface)
    .child(title).child(div().flex_none().max_w_full().child(controls));
}

// Give paths the width of the card. They must stay readable without a hover
// and never be truncated to make room for a copy button.
export function pathRow(t, name, path, actions) {
  // Allow the whole filename to move to the next line, including its dashes.
  const split = Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\")) + 1;
  const part = text => caption(t, text, t.foreground).flex_none().max_w_full().font_family("Geist Mono").text_size(12);
  return v_flex().w_full().flex_none().px(14).py(10).gap(5).rounded(8).bg(t.surface)
    .child(h_flex().items_center().flex_wrap().gap(8)
      .child(div().flex_grow(1).text_size(13.5).font_semibold().child(name))
      .child(actions))
    .child(h_flex().w_full().flex_wrap().child(part(path.slice(0, split))).child(part(path.slice(split))));
}

export function input(t, state) {
  return Input.new(state).h(30).w_full().px(8).rounded(6).bg(t.background).border_1()
    .border_color(t.input).text_size(13).text_color(t.foreground);
}
