// forge-models: the dialog behind the gear of the forge runs header. It shows the model and the effort of each
// forge role, from `forge settings --json`, and it changes them with `forge models set`. The values live in one
// file, models.json in the forge home, and they hold for every run: a change applies from the next agent.
// A click on a cell steps to its next value. Save writes each changed row. Cancel and Escape write nothing.
import { View, div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { props, closeOverlay, theme, exec, home, notify } from "herdr";
import { rowsOf, optionsOf, nextOption, cellText, changedRows, setArgs } from "./model.js";

const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);
const forgeBin = () => `${home()}/.local/bin/forge`;

// One forge command, run in the home folder: the models file belongs to no project.
async function forge(args) {
  const r = await exec(forgeBin(), args, { cwd: home(), timeout: 30_000 }).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) }));
  return { ok: r.code === 0, out: r.stdout ?? "", err: (r.stderr || r.stdout || "").trim().slice(0, 400) };
}

export default class ForgeModels extends View {
  init(_props, cx) {
    const p = props() ?? {};
    // loaded: the rows as the file has them. rows: the rows as the dialog shows them, with the edits.
    Object.assign(this, { overlay: p.overlay, loaded: null, rows: [], efforts: [], file: "", error: null, busy: false });
    this.handle = cx.focus_handle();
    this.handle.focus();
    this.load(cx);
  }

  load(cx) {
    cx.spawn(async (cx) => {
      const r = await forge(["settings", "--json"]);
      if (!r.ok) {
        this.error = r.err || "forge settings failed";
      } else {
        try {
          const s = JSON.parse(r.out);
          this.loaded = rowsOf(s);
          this.rows = this.loaded.map((row) => ({ ...row }));
          this.efforts = s.efforts ?? [];
          this.file = s.files?.models ?? "";
        } catch {
          this.error = "forge settings printed no JSON";
        }
      }
      cx.notify();
    });
  }

  close() {
    closeOverlay(this.overlay);
  }

  // A click on a cell: the row gets the next value of that field. Nothing is written until Save.
  step(cx, role, field) {
    if (this.busy) return;
    const row = this.rows.find((r) => r.role === role);
    const was = this.loaded?.find((r) => r.role === role);
    if (!row) return;
    row[field] = nextOption(optionsOf(row, field, this.efforts, was?.[field]), row[field]);
    this.error = null;
    cx.notify();
  }

  // Save: one `forge models set` for each changed row, in order. It stops at the first row that forge refuses, shows
  // the reason, and loads the file again, so the dialog shows what is really saved.
  save(cx) {
    const changed = this.loaded ? changedRows(this.loaded, this.rows) : [];
    if (this.busy || !changed.length) return;
    this.busy = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      let failed = null;
      for (const row of changed) {
        const r = await forge(setArgs(row));
        if (!r.ok) {
          failed = `${row.role}: ${r.err || "forge models set failed"}`;
          break;
        }
      }
      this.busy = false;
      if (failed) {
        this.error = failed;
        this.load(cx);
        return;
      }
      notify({ title: "Forge: models saved", body: `${changed.length} ${changed.length === 1 ? "row" : "rows"} changed. They apply from the next agent, in every run.`, level: "success" });
      this.close();
    });
  }

  // One cell: the value, or what the row gets when it has none of its own. A value of its own is brighter.
  cell(t, row, field, width) {
    const own = Boolean(row[field]);
    return div().id(`fm-${row.role}-${field}`).w(width).h(24).px(8).flex_none().flex().items_center().rounded(6).text_size(12)
      .border_1().border_color(own ? alpha(t.accent, 0.6) : t.border).bg(own ? alpha(t.accent, 0.12) : t.raised)
      .text_color(own ? t.foreground : t.muted).cursor_pointer().hover((s) => s.bg(t.hover))
      .tooltip("Click for the next value")
      .on_click((_e, cx) => this.step(cx, row.role, field))
      .child(div().truncate().child(cellText(row, field, this.rows)));
  }

  render(cx) {
    const t = theme();
    const changed = this.loaded ? changedRows(this.loaded, this.rows) : [];
    const ready = changed.length > 0 && !this.busy;
    const button = (id, label, bg, fg, on, f) => h_flex().id(id).h(32).px(14).items_center().rounded(8).border_1().border_color(id === "fm-no" ? t.input : bg).bg(bg).text_color(fg)
      .when(on, (e) => e.cursor_pointer().hover((s) => s.opacity(0.88)).on_click((_e, cx) => f(cx)))
      .when(!on, (e) => e.opacity(0.4))
      .child(label);
    const head = (text, width) => div().w(width).flex_none().text_size(11).text_color(t.dim).child(text);
    return v_flex()
      .id("forge-models")
      .track_focus(this.handle)
      .on_key_down((e, cx) => {
        if (e.key === "escape") this.close();
        else return;
        cx.stop_propagation();
      })
      .size_full()
      .min_h(0)
      .p(18)
      .gap(10)
      .rounded(8)
      .bg(t.popover)
      .text_size(13)
      .child(h_flex().items_center()
        .child(div().flex_1().min_w(0).truncate().text_size(15).font_semibold().text_color(t.foreground).child("Forge models"))
        .child(div().text_size(11).text_color(t.dim).child("Esc")))
      .child(div().text_color(t.muted).child("The model and the effort of each forge role. They hold for every run, and a change applies from the next agent."))
      .when(this.loaded === null && !this.error, (e) => e.child(div().text_color(t.dim).child("Loading…")))
      .when(this.loaded !== null, (e) => e
        .child(h_flex().gap(8).px(6).child(head("Role", 120)).child(head("Model", 190)).child(head("Effort", 170)))
        .child(v_flex().id("fm-rows").flex_1().min_h(0).overflow_y_scrollbar().gap(4).p(6).rounded(6).bg(t.surface)
          .children(this.rows.map((row) => h_flex().id(`fm-row-${row.role}`).gap(8).items_center()
            .child(div().w(120).flex_none().truncate().text_size(12).text_color(row.role === "default" ? t.foreground : t.muted)
              .when(row.role === "default", (x) => x.font_semibold()).child(row.role))
            .child(this.cell(t, row, "model", 190))
            .child(this.cell(t, row, "effort", 170))))))
      .when(Boolean(this.file), (e) => e.child(div().text_size(11).text_color(t.dim).truncate().child(`File: ${this.file}`)))
      .when(Boolean(this.error), (e) => e.child(div().p(8).rounded(6).bg(alpha(t.blocked, 0.12)).text_color(t.blocked).child(this.error)))
      .when(this.loaded === null, (e) => e.child(div().flex_1()))
      .child(h_flex().justify_end().gap(8).text_size(12)
        .child(button("fm-no", "Cancel", t.raised, t.foreground, !this.busy, () => this.close()))
        .child(button("fm-yes", this.busy ? "Saving…" : changed.length ? `Save ${changed.length} ${changed.length === 1 ? "row" : "rows"}` : "Save", t.solid, t.solid_foreground, ready, (cx) => this.save(cx))));
  }
}
