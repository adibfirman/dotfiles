// The layout's own switches (`options` in layouts/<name>.json) and how terminals read.
// Layout choices are saved in settings.json under layouts.<layout>, where Herdr looks for them.

import { div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { layout, layoutOptions, run, settings, shared } from "herdr";
import { heading, row, button, stepper, toggle } from "./controls.js";

// Every step that gives terminals more room; parts stay where they are.
export const ROOMY_TERMINALS = { spacing: "compact", bars: "compact", text_padding: "compact", borders: "thin", pane_titles: "hover" };

// Declared options by their group, in file order.
export function grouped(declared) {
  const out = new Map();
  for (const [key, option] of Object.entries(declared ?? {})) {
    const group = option.group ?? "Options";
    if (!out.has(group)) out.set(group, []);
    out.get(group).push([key, option]);
  }
  return [...out];
}

// Saves a choice in the person's settings; null goes back to the layout's default.
export function choose(person, name, values) {
  const own = { ...person.layouts?.[name] };
  for (const [key, value] of Object.entries(values)) {
    if (value === null) delete own[key];
    else own[key] = value;
  }
  person.layouts = { ...person.layouts, [name]: own };
}

// A number in settings.json moved one step and kept in its range.
export function stepped(now, by, min, max) {
  return Math.min(max, Math.max(min, Math.round((now + by) * 100) / 100));
}

function find(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const hit = find(child, id);
    if (hit) return hit;
  }
  return null;
}

function segments(t, id, choices, now, pick) {
  return h_flex().p(2).gap(2).border_1().border_color(t.border).bg(t.background)
    .children(choices.map(({ value, label }) => {
      const on = value === now;
      return div().id(`${id}-${value}`).role("button").px(10).py(4).text_size(12.5).cursor_pointer().whitespace_nowrap()
        .border_1().border_color(on ? t.accent : "#00000000").bg(on ? t.accent + "24" : "#00000000").text_color(on ? t.foreground : t.muted)
        .hover((s) => s.text_color(t.foreground))
        .on_click((_e, cx) => pick(value, cx))
        .child(label);
    }));
}

export function layoutPage(view, t) {
  const name = shared("layout") ?? "main";
  const tree = layout(), declared = tree?.options, now = layoutOptions();
  const set = (values, cx) => view.change((p) => choose(p, name, values), cx);
  const body = v_flex().w_full();
  if (!declared || !Object.keys(declared).length)
    return body.child(heading(t, "Layout")).child(div().pt(8).text_size(13).text_color(t.muted).child("This layout has no switches of its own."));
  const has = (values) => Object.entries(values).every(([key, value]) => declared[key]?.choices?.some((c) => c.value === value));
  const sidebar = find(tree, "sidebar");
  body.child(row(t, "Quick setup", "More room makes gaps, bars and frames smaller. Reset puts every switch on this page back.",
    h_flex().gap(8)
      .when(has(ROOMY_TERMINALS), (el) => el.child(button(t, "st-more-room", "More room", (_e, cx) => set(ROOMY_TERMINALS, cx))))
      .child(button(t, "st-options-reset", "Reset", (_e, cx) => set(Object.fromEntries(Object.keys(declared).map((key) => [key, null])), cx)))));
  for (const [group, options] of grouped(declared)) {
    body.child(div().h(18)).child(heading(t, group));
    // The sidebar's own switch is the one ctrl-shift-b works, so the two agree.
    if (group === "Show" && sidebar)
      body.child(row(t, "Sidebar", "Spaces, agents and the sidebar buttons together.",
        toggle(t, "st-o-sidebar", !sidebar.hidden, () => run("layout.toggle", { id: "sidebar" }))));
    for (const [key, option] of options)
      body.child(row(t, option.label, option.description,
        option.kind === "switch"
          ? toggle(t, `st-o-${key}`, now[key] === true, (_e, cx) => set({ [key]: now[key] !== true }, cx))
          : segments(t, `st-o-${key}`, option.choices, now[key], (value, cx) => set({ [key]: value }, cx))));
  }
  return body;
}

const STEPPERS = [
  ["terminal_line_height", "Line height", "Space between lines.", 0.05, 0.8, 2, 1],
  ["terminal_cell_width", "Letter spacing", "How wide each column is.", 0.05, 0.8, 2, 1],
  ["terminal_scroll_speed", "Scroll speed", "For the mouse wheel and the trackpad.", 0.25, 0.25, 5, 1],
  ["minimum_contrast", "Minimum contrast", "Raises hard-to-read text to near black or near white. 1.0 leaves colors as programs set them.", 0.2, 1, 7, 1],
];
const SWITCHES = [
  ["font_ligatures", "Ligatures", "Join signs like => and != in fonts that have them.", false],
  ["pane_scrollbars", "Scrollbar", "A thin bar at the right edge when there is something to scroll back to.", true],
  ["copy_on_select", "Copy on select", "Selecting text with the mouse copies it.", true],
  ["clipboard_write", "Programs may copy", "Let programs in a terminal put text on your clipboard.", true],
];

export function terminalPage(view, t) {
  const p = view.person, s = settings();
  return v_flex().w_full()
    .child(heading(t, "Text"))
    .children(STEPPERS.map(([key, title, about, by, min, max, def]) => {
      const now = p[key] ?? def;
      const move = (d) => (_e, cx) => view.change((q) => (q[key] = stepped(q[key] ?? def, d, min, max)), cx);
      // Where the layout sets its own value, that one wins.
      const fixed = typeof s[key] === "number" && key !== "minimum_contrast" && Math.abs(s[key] - now) > 0.001;
      return row(t, title, fixed ? `${about} This layout sets its own.` : about, stepper(t, `st-${key}`, now.toFixed(2).replace(/0$/, ""), move(-by), move(by)));
    }))
    .child(div().h(18))
    .child(heading(t, "Behavior"))
    .children(SWITCHES.map(([key, title, about, def]) => {
      const on = (p[key] ?? def) === true;
      return row(t, title, about, toggle(t, `st-${key}`, on, (_e, cx) => view.change((q) => (q[key] = (q[key] ?? def) !== true), cx)));
    }))
    .child(div().pt(12).text_size(12).text_color(t.dim).child("Fonts are under Look. The padding around terminal text is under Layout."));
}
