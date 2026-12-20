// Every key binding Herdr has (keys()), grouped by where it works, then by type.
// Click a heading to fold it (remembered); typing a filter shows every match. Esc closes.
// Click a key to change it: press the new one, then Save. bind.js holds the rules.

import { surface, inputFrame, button, UI } from "./ui.js";
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex, InputState, Input } from "gpui-base";
import { keys, nextCommand, theme, shared, props, closeOverlay, window, appHome, readTextFile, writeTextFile } from "herdr";
import { GROUPS, describe, fold, unbound } from "./describe.js";
import { GUARD, OFF, bind, changes, chord, guarded, refuse, revert, unbind, unguarded, warnings } from "./bind.js";

const NONE = "unbound"; // the section of actions without a key
const UNDO_MAX = 50;

// The shown layout's own keys win over global ones, so they come first.
function title(section, layout) {
  if (section === `layout:${layout}`) return "This layout";
  if (section === "global") return "Everywhere";
  if (section === "terminal") return "In a terminal";
  if (section === NONE) return "Without a key";
  const [kind, name] = section.split(":");
  return kind === "layout" ? `Layout ${name}` : kind === "mod" ? `Mod ${name}` : section;
}

// "ctrl-shift-p" -> ["ctrl", "shift", "p"]; "ctrl--" -> ["ctrl", "-"].
const keyParts = (k) => (k.endsWith("--") ? [...k.slice(0, -2).split("-"), "-"] : k.split("-"));

export default class OmarchyKeys extends View {
  init(_props, cx) {
    this.query = "";
    this.edit = null; // { section, keys, action, pressed, notes, error } while a key is being changed
    this.expanded = new Set(); // runs like alt-1…9 opened into single rows
    this.undo = JSON.parse(localStorage.getItem("undo") ?? "[]");
    this.handle = cx.focus_handle();
    cx.spawn(async (cx) => {
      await this.guard(false); // one a crash left behind
      for (;;) {
        const command = await nextCommand();
        if (command.startsWith("press:")) this.pressed(command.slice(6), cx);
      }
    });
    this.folded = new Set(JSON.parse(localStorage.getItem("folded") ?? "[]"));
    this.input = InputState.new({ placeholder: "Filter keys or actions…" });
    this.input.on("change", (_e, cx) => { this.query = this.input.value().trim().toLowerCase(); cx.notify(); });
    this.input.focus();
    cx.timer.after(100, () => this.input.focus());
  }

  toggle(id, cx) {
    if (!this.folded.delete(id)) this.folded.add(id);
    localStorage.setItem("folded", JSON.stringify([...this.folded]));
    cx.notify();
  }

  close() {
    return this.guard(false);
  }

  // One write at a time: cancelling one key and clicking the next would otherwise cross.
  write(change) {
    const job = (this.writing ?? Promise.resolve()).then(() => this.writeNow(change));
    this.writing = job.catch(() => {});
    return job;
  }

  async writeNow(change) {
    const path = `${appHome()}/keys.json`;
    const raw = await readTextFile(path);
    const file = raw ? JSON.parse(raw) : {};
    const next = change(file);
    if (JSON.stringify(next) !== JSON.stringify(file)) await writeTextFile(path, JSON.stringify(next, null, 2) + "\n", raw);
  }

  // Sends every bound key here (see bind.js), or stops that. Fails only if someone else is writing.
  async guard(on) {
    for (let attempt = 0; attempt < 3; attempt++) {
      try {
        await this.write((file) => (on ? guarded(file) : GUARD in file ? unguarded(file) : file));
        return true;
      } catch {}
    }
    return false;
  }

  stop(cx) {
    this.edit = null;
    this.input.focus();
    cx.notify();
    cx.spawn(async () => {
      await this.guard(false);
    });
  }

  start(k, cx) {
    this.edit = { section: k.section, keys: k.keys, action: k.action, pressed: null, notes: [], error: null };
    const edit = this.edit;
    this.handle.focus();
    cx.notify();
    cx.spawn(async (cx) => {
      const ok = await this.guard(true);
      // Herdr picks the file up a moment later. Until then a taken key would still do its action.
      for (let i = 0; ok && i < 30 && !keys().some((b) => b.section === GUARD); i++) await cx.sleep(100);
      if (this.edit !== edit) return;
      if (ok && keys().some((b) => b.section === GUARD)) edit.ready = true;
      else edit.error = "Herdr did not free its keys for this. Cancel and try again.";
      cx.notify();
    });
  }

  // Reads keys.json, changes it and writes it back, unless someone else changed it meanwhile.
  save(change, cx, remember = true) {
    const edit = this.edit;
    cx.spawn(async (cx) => {
      try {
        let before, after;
        await this.write((file) => {
          before = unguarded(file);
          return (after = change(before));
        });
        if (remember) this.undo = [...this.undo, changes(before, after)].slice(-UNDO_MAX);
        else this.undo = this.undo.slice(0, -1);
        localStorage.setItem("undo", JSON.stringify(this.undo));
        if (this.edit === edit) this.stop(cx);
      } catch (e) {
        if (this.edit) this.edit.error = `Not saved: ${e?.message ?? e}`;
      }
      cx.notify();
    });
  }

  accept(cx) {
    const { section, keys: from, action, pressed } = this.edit;
    if (!pressed) return;
    const layout = shared("layout");
    // The file's own value: an action with arguments is an object there.
    if (section === NONE) this.save((file) => bind(file, layout, `layout:${layout}`, action, pressed), cx);
    else this.save((file) => {
      if (file[section]?.[from] === undefined) throw new Error("this key changed meanwhile");
      return bind(file, layout, section, file[section][from], pressed, from);
    }, cx);
  }

  press(e, cx) {
    cx.stop_propagation();
    const keysNow = chord(e, window()?.platform);
    if (!keysNow || e.is_held) return;
    if (keysNow === "escape") return this.stop(cx);
    if (keysNow === "enter") return this.accept(cx);
    this.pressed(keysNow, cx);
  }

  // From on_key_down for a free key, from the guard for a taken one.
  pressed(keysNow, cx) {
    const edit = this.edit;
    if (!edit?.ready) return;
    edit.error = refuse(keysNow);
    edit.pressed = edit.error ? null : keysNow;
    edit.notes = [];
    cx.notify();
    if (!edit.pressed) return;
    cx.spawn(async (cx) => {
      const file = unguarded(JSON.parse((await readTextFile(`${appHome()}/keys.json`)) ?? "{}"));
      if (this.edit !== edit || edit.pressed !== keysNow) return;
      const label = (a) => (typeof a === "string" ? describe(a).label : a?.command ?? "another action");
      if (keysNow !== edit.keys) edit.notes = warnings(file, shared("layout"), keysNow, label);
      cx.notify();
    });
  }

  render() {
    const t = theme(), layout = shared("layout"), q = this.query;
    const bound = keys().filter((k) => k.section !== GUARD);
    const all = [...bound, ...unbound(bound).map((action) => ({ section: NONE, keys: "", action }))]
      .map((k) => ({ ...k, ...describe(k.action) }))
      .filter((k) => !q || [k.keys, k.action, k.label, k.group].some((v) => v.toLowerCase().includes(q)));
    const own = new Set(bound.filter((k) => k.section === `layout:${layout}`).map((k) => k.keys));
    const inTerminal = new Set(bound.filter((k) => k.section === "terminal").map((k) => k.keys));
    const sections = [...new Set(all.map((k) => k.section))]
      .sort((a, b) => (a === `layout:${layout}` ? -1 : b === `layout:${layout}` ? 1 : 0));
    const mine = `layout:${layout}`;
    const open = (id) => Boolean(q) || !this.folded.has(id);
    const chevron = (id) => svg(`mods/omarchy-chrome/chevron-${open(id) ? "down" : "right"}.svg`).size(11).flex_none();
    const count = (n) => div().text_size(11).text_color(t.dim).child(`${n}`);
    const chip = (p, on) => div().h(20).px(5).flex().items_center().border_1().border_color(on ? t.accent : t.border).bg(on ? t.accent + "1f" : t.raised).text_size(11)
      .text_color(on ? t.accent : t.foreground).child(p);
    // Pinned above the list, so it shows wherever the row is.
    const editor = () => {
      const e = this.edit, k = { ...e, ...describe(e.action) };
      return v_flex().id("key-editor").flex_none().px(10).py(8).gap(8).border_l(2).border_color(t.accent).bg(t.accent + "14")
        .child(h_flex().gap(8).items_center()
          .child(div().flex_1().min_w(0).truncate().text_size(12.5).text_color(t.foreground).child(k.label))
          .children(e.pressed ? keyParts(e.pressed).map((p) => chip(p, true))
            : [div().text_size(12.5).text_color(t.accent).child(e.ready ? "Press the new keys…" : "One moment…")]))
        .children([...(e.error ? [e.error] : []), ...e.notes].map((note) => div().text_size(12).text_color(e.error ? t.ansi1 : t.ansi3).child(note)))
        .child(h_flex().gap(8).justify_end()
          .when(Boolean(k.keys), (el) => el.child(button(t, "key-off", "Switch off", (_e, cx) => this.save((file) => {
            if (file[k.section]?.[k.keys] === undefined) throw new Error("this key changed meanwhile");
            return unbind(file, k.section, k.keys);
          }, cx))))
          .child(button(t, "key-cancel", "Cancel · Esc", (_e, cx) => this.stop(cx)))
          .when(Boolean(e.pressed), (el) => el.child(button(t, "key-save", "Save · Enter", (_e, cx) => this.accept(cx), "primary"))));
    };
    const row = (section, k) => {
      const editing = !k.run && this.edit?.section === section && this.edit.keys === k.keys && this.edit.action === k.action;
      // A global key this layout binds too does the layout's action here.
      const shadowed = (section === "global" && (own.has(k.keys) || (k.run && own.has(`${k.keyBase}${k.from}`)))) || ((section === mine || section === "global") && inTerminal.has(k.keys)), on = section === mine;
      return h_flex().id(`k-${section}-${k.keys || k.action}`).h(28).flex_none().pl(44).pr(10).gap(12).items_center().hover((s) => s.bg(t.hover)).when(editing, (el) => el.bg(t.accent + "24"))
        .when(k.action !== OFF, (el) => el.cursor_pointer().on_click((_e, cx) => {
          if (!k.run) return this.start(k, cx);
          this.expanded.add(`${section}/${k.keyBase}`);
          cx.notify();
        }))
        .child(h_flex().w(200).flex_none().gap(3).items_center().children(k.keys ? keyParts(k.keys).map((p) => chip(p, on)) : [div().text_size(11.5).text_color(t.dim).child("Add a key")]))
        .child(div().flex_1().min_w(0).truncate().text_size(12.5).text_color(on ? t.foreground : shadowed ? t.dim : t.muted).child(describe(k.action).label))
        .child(div().flex_none().max_w(200).truncate().text_size(11).text_color(t.dim).child(shadowed ? "overridden here" : k.action));
    };
    const rows = (section) => {
      const list = all.filter((k) => k.section === section);
      return GROUPS.flatMap((g) => {
        const group = fold(list.filter((k) => k.group === g), (k, base) => this.expanded.has(`${k.section}/${base}`));
        if (!group.length) return [];
        const id = `${section}/${g}`;
        const heading = h_flex().id(`kg-${id}`).h(28).flex_none().pl(27).pr(10).gap(6).items_center().text_size(10.5).text_color(t.dim)
          .cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click((_e, cx) => this.toggle(id, cx))
          .child(chevron(id)).child(g).child(count(group.length));
        return [heading, ...(open(id) ? group.map((k) => row(section, k)) : [])];
      });
    };
    const size = (section) => all.filter((k) => k.section === section).length;
    const head = (section) => h_flex().id(`ks-${section}`).h(30).flex_none().px(10).gap(6).items_center().text_size(11).font_semibold()
      .text_color(t.dim).cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click((_e, cx) => this.toggle(section, cx))
      .child(chevron(section)).child(title(section, layout).toUpperCase()).child(count(size(section)));
    // The keys that came with this layout stand apart: an accent block with its own heading.
    const block = (section) => v_flex().id(`kb-${section}`).flex_none().mb(10).border_l(2).border_color(t.accent).bg(t.accent + "0d")
      .child(h_flex().id(`ks-${section}`).h(30).flex_none().px(10).gap(6).items_center().text_color(t.accent)
        .cursor_pointer().on_click((_e, cx) => this.toggle(section, cx))
        .child(chevron(section))
        .child(div().text_size(11).font_semibold().child(`${title(section, layout).toUpperCase()} · CAME WITH ${layout.toUpperCase()}`))
        .child(div().text_size(11).text_color(t.dim).child(`${size(section)} keys`)))
      .children(open(section) ? rows(section) : []);
    return surface(t, v_flex()).id("omarchy-keys").size_full().min_h(0).p(UI.padding).gap(10).text_color(t.foreground)
      .track_focus(this.handle)
      .on_key_down((e, cx) => { if (this.edit) return this.press(e, cx); if (e.key === "escape") { closeOverlay(props().overlay); cx.stop_propagation(); } })
      .child(inputFrame(t, h_flex(), true).flex_none().gap(UI.gap).items_center()
        .child(svg("mods/omarchy-keys/keyboard.svg").size(15).text_color(t.dim))
        .child(Input.new(this.input).flex_1().h_full().text_size(12.8).text_color(t.foreground))
        .child(div().text_size(11).text_color(t.dim).child(`${all.filter((k) => k.keys).length} keys · Esc`)))
      .child(h_flex().flex_none().gap(UI.gap).items_center()
        .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(t.muted).child("Click a shortcut to change it or switch it off."))
        .when(this.undo.length > 0, (e) => e.child(button(t, "keys-undo", "Undo last change", (_e, cx) => this.save((file) => revert(file, this.undo[this.undo.length - 1]), cx, false)).h(24).text_size(11.5))))
      .when(Boolean(this.edit), (e) => e.child(editor()))
      .child(v_flex().id("omarchy-keys-list").flex_1().min_h(0).overflow_y_scrollbar()
        .when(!all.length, (e) => e.child(div().p(10).text_size(12.5).text_color(t.dim).child(`No key matches "${this.query}"`)))
        .children(sections.flatMap((section) => (section === mine ? [block(section)] : [head(section), ...(open(section) ? rows(section) : [])]))));
  }
}
