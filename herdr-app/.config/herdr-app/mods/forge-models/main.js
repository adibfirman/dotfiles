// forge-models: the dialog behind the gear of the forge runs header. It shows the model and the effort of each
// forge role, from `forge settings --json`, and it changes them with `forge models set`. The values live in one
// file, models.json in the forge home, and they hold for every run: a change applies from the next agent.
// A click on a cell steps to its next value. Save writes each changed row. Cancel and Escape write nothing.
// Below the roles it shows the loop limits of loops.json, from the same command, and it changes them with `forge loops set`.
import { View, div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { props, closeOverlay, theme, exec, home, notify } from "herdr";
import { rowsOf, runRowsOf, hasRunOverride, hasAnyRunOverride, groupRows, stepRow, stepRunRow, cellText, cellTextRun, changedRows, setArgs, setRunArgs, resetRunArgs, loopRowsOf, stepLoop, changedLoops, loopArgs, tabLabel } from "./model.js";

const COL = { role: 104, agent: 132, effort: 132 };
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
    // loopsLoaded and loops: the same pair for the loop limits of loops.json.
    Object.assign(this, { overlay: p.overlay, run: p.run || null, title: p.title || "", tab: "models", loaded: null, globalRows: [], rows: [], agents: [], agentModels: {}, efforts: [], file: "", agentsFile: "", loopsLoaded: [], loops: [], loopsFile: "", error: null, busy: false });
    this.handle = cx.focus_handle();
    this.handle.focus();
    this.load(cx);
  }

  load(cx) {
    cx.spawn(async (cx) => {
      const r = await forge(this.run ? ["settings", "--run", this.run, "--json"] : ["settings", "--json"]);
      if (!r.ok) {
        this.error = r.err || "forge settings failed";
      } else {
        try {
          const s = JSON.parse(r.out);
          if (this.run) {
            this.globalRows = rowsOf(s);
            this.loaded = runRowsOf(s);
            this.rows = this.loaded.map((row) => ({ ...row }));
            this.file = s.files?.overrides ?? "";
            this.agentsFile = "";
            this.loopsLoaded = [];
            this.loops = [];
            this.loopsFile = "";
          } else {
            this.loaded = rowsOf(s);
            this.rows = this.loaded.map((row) => ({ ...row }));
            this.file = s.files?.models ?? "";
            this.agentsFile = s.files?.agents ?? "";
            this.loopsLoaded = loopRowsOf(s);
            this.loops = this.loopsLoaded.map((row) => ({ ...row }));
            this.loopsFile = s.files?.loops ?? "";
          }
          this.agents = s.agents ?? [];
          this.agentModels = s.agentModels ?? {};
          this.efforts = s.efforts ?? [];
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
    if (this.run) {
      stepRunRow(row, field, was, { efforts: this.efforts, agents: this.agents, agentModels: this.agentModels, rows: this.rows, globalRows: this.globalRows });
    } else {
      stepRow(row, field, was, { efforts: this.efforts, agents: this.agents, agentModels: this.agentModels, rows: this.rows });
    }
    this.error = null;
    cx.notify();
  }

  // A click on minus or plus of a loop limit: the row gets the next number. Nothing is written until Save.
  stepLimit(cx, key, by) {
    if (this.busy) return;
    const row = this.loops.find((r) => r.key === key);
    if (!row) return;
    row.value = stepLoop(row.value, by, key);
    this.error = null;
    cx.notify();
  }

  // Save: one `forge models set` for each changed row, in order. It stops at the first row that forge refuses, shows
  // the reason, and loads the file again, so the dialog shows what is really saved.
  // The changed loop limits follow, one `forge loops set` each.
  save(cx) {
    const changed = this.loaded ? changedRows(this.loaded, this.rows) : [];
    const limits = this.run ? [] : changedLoops(this.loopsLoaded, this.loops);
    if (this.busy || !(changed.length + limits.length)) return;
    this.busy = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      let failed = null;
      for (const row of changed) {
        const r = await forge(this.run ? setRunArgs(this.run, row) : setArgs(row));
        if (!r.ok) {
          failed = `${row.role}: ${r.err || "forge models set failed"}`;
          break;
        }
      }
      // A model row that forge refused stops the save: the changed limits are not written, and the error says so.
      if (failed && limits.length) failed += " The loop limits were not saved.";
      for (const row of failed ? [] : limits) {
        const r = await forge(loopArgs(row));
        if (!r.ok) {
          failed = `${row.key}: ${r.err || "forge loops set failed"}`;
          break;
        }
      }
      this.busy = false;
      if (failed) {
        this.error = failed;
        this.load(cx);
        return;
      }
      if (this.run) {
        notify({ title: "Forge: run settings saved", body: `${changed.length} ${changed.length === 1 ? "row" : "rows"} updated for this run. Applies from the next agent.`, level: "success" });
      } else {
        const count = changed.length + limits.length;
        notify({ title: "Forge: settings saved", body: `${count} ${count === 1 ? "row" : "rows"} changed. A model applies from the next agent, and a limit from the next check of the driver, in every run.`, level: "success" });
      }
      this.close();
    });
  }

  resetAll(cx) {
    if (this.busy || !this.run) return;
    this.busy = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await forge(resetRunArgs(this.run));
      this.busy = false;
      if (!r.ok) {
        this.error = r.err || "forge models reset failed";
        cx.notify();
        return;
      }
      notify({ title: "Forge: run settings reset", body: "Cleared all overrides for this run. Using global settings.", level: "success" });
      this.load(cx);
    });
  }

  // One cell: the value, or what the row gets when it has none of its own. A value of its own is brighter.
  // A falsy width lets the cell flex to fill the remaining row width without overflowing the card.
  cell(t, row, field, width) {
    const own = Boolean(row[field]);
    const box = div().id(`fm-${row.role}-${field}`).h(24).px(8).flex().items_center().rounded(6).text_size(12);
    const sized = width ? box.w(width).flex_none() : box.flex_1().min_w(0);
    return sized
      .border_1().border_color(own ? alpha(t.accent, 0.6) : t.border).bg(own ? alpha(t.accent, 0.12) : t.raised)
      .text_color(own ? t.foreground : t.muted).cursor_pointer().hover((s) => s.bg(t.hover))
      .tooltip("Click for the next value")
      .on_click((_e, cx) => this.step(cx, row.role, field))
      .child(div().min_w(0).truncate().child(this.run ? cellTextRun(row, field, this.globalRows, this.rows) : cellText(row, field, this.rows)));
  }

  // One role row: its name, agent cell, flexible model cell, and effort cell. The default row is brighter.
  roleRow(t, row) {
    const isOverride = this.run && hasRunOverride(row);
    return h_flex().id(`fm-row-${row.role}`).gap(8).items_center()
      .child(div().w(COL.role).flex_none().truncate().text_size(12).text_color(isOverride ? t.accent : row.role === "default" ? t.foreground : t.muted)
        .when(isOverride || row.role === "default", (x) => x.font_semibold()).child(row.role))
      .child(this.cell(t, row, "agent", COL.agent))
      .child(this.cell(t, row, "model", 0))
      .child(this.cell(t, row, "effort", COL.effort));
  }

  // One loop limit: its key, minus, the number, plus. A changed number is brighter.
  limitRow(t, row) {
    const was = this.loopsLoaded.find((r) => r.key === row.key)?.value;
    const own = was !== row.value;
    const knob = (id, label, by) => div().id(id).w(24).h(24).flex_none().flex().items_center().justify_center().rounded(6).border_1().border_color(t.border).bg(t.raised)
      .text_color(t.muted).cursor_pointer().hover((s) => s.bg(t.hover).text_color(t.foreground))
      .on_click((_e, cx) => this.stepLimit(cx, row.key, by)).child(label);
    return h_flex().id(`fm-loop-${row.key}`).gap(8).items_center()
      .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(t.muted).child(row.key))
      .child(knob(`fm-loop-${row.key}-minus`, "−", -1))
      .child(div().w(68).h(24).flex_none().flex().items_center().justify_center().rounded(6).border_1().text_size(12)
        .border_color(own ? alpha(t.accent, 0.6) : t.border).bg(own ? alpha(t.accent, 0.12) : t.raised).text_color(own ? t.foreground : t.muted).child(String(row.value)))
      .child(knob(`fm-loop-${row.key}-plus`, "+", 1));
  }

  render(cx) {
    const t = theme();
    const changed = this.loaded ? changedRows(this.loaded, this.rows) : [];
    const limitsChanged = this.run ? [] : changedLoops(this.loopsLoaded, this.loops);
    const count = changed.length + limitsChanged.length;
    const ready = count > 0 && !this.busy;
    const button = (id, label, bg, fg, on, f) => h_flex().id(id).h(32).px(14).items_center().rounded(8).border_1().border_color(id === "fm-no" ? t.input : bg).bg(bg).text_color(fg)
      .when(on, (e) => e.cursor_pointer().hover((s) => s.opacity(0.88)).on_click((_e, cx) => f(cx)))
      .when(!on, (e) => e.opacity(0.4))
      .child(label);
    const tabBtn = (id, label) => {
      const active = this.tab === id;
      return h_flex().id(`fm-tab-${id}`).h(28).px(12).items_center().rounded(6).border_1().text_size(12).cursor_pointer()
        .border_color(active ? alpha(t.accent, 0.6) : t.border)
        .bg(active ? alpha(t.accent, 0.14) : t.raised)
        .text_color(active ? t.foreground : t.muted)
        .when(active, (e) => e.font_semibold())
        .hover((s) => s.bg(active ? alpha(t.accent, 0.18) : t.hover))
        .on_click((_e, cx) => {
          this.tab = id;
          cx.notify();
        })
        .child(label);
    };
    const head = (text, width) => (width ? div().w(width).flex_none() : div().flex_1().min_w(0)).text_size(11).text_color(t.dim).child(text);
    const subtitle = this.run
      ? "Sparse overrides for this run only. Empty cells inherit from global settings."
      : this.tab === "loops"
        ? "The repeat, timeout, and PBT limits of each forge round. A change applies from the next check of the driver."
        : "The agent, model, and effort of each forge role. They hold for every run, and a change applies from the next agent.";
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
        .child(div().flex_1().min_w(0).truncate().text_size(15).font_semibold().text_color(t.foreground).child(this.run ? `Run settings · ${this.title || "this run"}` : "Forge settings"))
        .child(div().text_size(11).text_color(t.dim).child("Esc")))
      .when(!this.run, (e) => e.child(h_flex().gap(8).items_center()
        .child(tabBtn("models", tabLabel("Models", changed.length)))
        .child(tabBtn("loops", tabLabel("Loop limits", limitsChanged.length)))))
      .child(div().text_color(t.muted).child(subtitle))
      .when(this.loaded === null && !this.error, (e) => e.child(div().text_color(t.dim).child("Loading…")))
      .when(this.loaded !== null && this.tab === "models", (e) => {
        const { defaultRow, groups } = groupRows(this.rows);
        return e
          .child(h_flex().gap(8).px(9).child(head("Role", COL.role)).child(head("Agent", COL.agent)).child(head("Model", 0)).child(head("Effort", COL.effort)))
          .when(Boolean(defaultRow), (x) => x.child(v_flex().id("fm-default-card").p(8).rounded(8).border_1().border_color(t.border).bg(t.surface)
            .child(this.roleRow(t, defaultRow))))
          .child(v_flex().id("fm-rows").flex_1().min_h(0).overflow_y_scrollbar().gap(8)
            .children(groups.map((group) => v_flex().id(`fm-group-${group.id}`).gap(6).p(8).rounded(8).border_1().border_color(t.border).bg(t.surface)
              .child(div().text_size(11).font_semibold().text_color(t.muted).child(group.title))
              .child(v_flex().gap(4).children(group.rows.map((row) => this.roleRow(t, row)))))))
          .when(this.run && Boolean(this.file), (x) => x.child(div().text_size(11).text_color(t.dim).truncate().child(`Override file: ${this.file}`)))
          .when(!this.run && Boolean(this.file || this.agentsFile), (x) => x.child(div().text_size(11).text_color(t.dim).truncate().child(`Files: ${[this.file, this.agentsFile].filter(Boolean).join(" · ")}`)));
      })
      .when(this.loaded !== null && this.tab === "loops", (e) => e
        .child(v_flex().id("fm-loops").flex_1().min_h(0).overflow_y_scrollbar().gap(6).p(8).rounded(6).bg(t.surface)
          .children(this.loops.map((row) => this.limitRow(t, row))))
        .when(Boolean(this.loopsFile), (x) => x.child(div().text_size(11).text_color(t.dim).truncate().child(`File: ${this.loopsFile}`))))
      .when(Boolean(this.error), (e) => e.child(div().p(8).rounded(6).bg(alpha(t.blocked, 0.12)).text_color(t.blocked).child(this.error)))
      .when(this.loaded === null, (e) => e.child(div().flex_1()))
      .child(h_flex().justify_end().gap(8).text_size(12)
        .when(this.run && (hasAnyRunOverride(this.loaded) || hasAnyRunOverride(this.rows)), (e) => e
          .child(button("fm-reset", "Reset to global", t.raised, t.foreground, !this.busy, (cx) => this.resetAll(cx)))
          .child(div().flex_1()))
        .child(button("fm-no", "Cancel", t.raised, t.foreground, !this.busy, () => this.close()))
        .child(button("fm-yes", this.busy ? "Saving…" : count ? `Save ${count} ${count === 1 ? "row" : "rows"}` : "Save", t.solid, t.solid_foreground, ready, (cx) => this.save(cx))));
  }
}
