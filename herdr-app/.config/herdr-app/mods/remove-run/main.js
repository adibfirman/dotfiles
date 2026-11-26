import { View, div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { props, closeOverlay, theme, exec, home, notify, shared, setShared } from "herdr";
import { parsePlan, confirmLabel, confirmDanger, enterConfirms, messageLines, deleteRows, keepRows, removeArgs, successText } from "./plan.js";

const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);
const forgeBin = () => `${home()}/.local/bin/forge`;

export default class RemoveRun extends View {
  init(_props, cx) {
    const p = props() ?? {};
    Object.assign(this, { dir: p.dir, ticket: p.ticket ?? "", overlay: p.overlay, plan: null, error: null, busy: false });
    this.handle = cx.focus_handle();
    this.handle.focus();
    this.load(cx);
  }

  load(cx) {
    cx.spawn(async (cx) => {
      try {
        const r = await exec(forgeBin(), ["remove", "--run", this.dir, "--plan"], { timeout: 60000 });
        if (r.code === 0) this.plan = parsePlan(r.stdout);
        else this.error = String(r.stderr || r.stdout || "forge remove --plan failed").trim();
      } catch (e) {
        this.error = String(e?.message ?? e);
      }
      cx.notify();
    });
  }

  close() {
    closeOverlay(this.overlay);
  }

  // After a good remove: close the run's forge window and drop what points at the run (R29, R34, R35).
  cleanUp() {
    const dir = this.dir;
    const win = shared("forge.window");
    if (win?.run === dir) {
      try {
        if (win.id) closeOverlay(win.id);
      } catch {
        // already closed
      }
      setShared("forge.window", null);
      setShared("forge.closed", (shared("forge.closed") ?? 0) + 1);
    }
    if (shared("forge.lastWindow")?.run === dir) setShared("forge.lastWindow", null);
    const spaces = { ...(shared("forge.spaces") ?? {}) };
    if (dir in spaces) {
      delete spaces[dir];
      setShared("forge.spaces", spaces);
    }
    setShared("spaces.lookAgain", Date.now());
    setShared("forge.runsAgain", Date.now());
  }

  confirm(cx) {
    if (this.busy || !this.plan) return;
    this.busy = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      let done = false;
      try {
        const r = await exec(forgeBin(), removeArgs(this.dir, this.plan), { timeout: 120000 });
        if (r.code !== 0) {
          this.error = String(r.stderr || r.stdout || "remove failed").trim();
          return;
        }
        this.cleanUp();
        notify({ title: "Forge: run removed", body: successText(this.plan), level: "success" });
        done = true;
        this.close();
      } catch (e) {
        this.error = String(e?.message ?? e);
      } finally {
        this.busy = false;
        if (!done) cx.notify();
      }
    });
  }

  render(cx) {
    const t = theme();
    const plan = this.plan;
    const ready = plan !== null && !this.busy;
    const danger = plan ? confirmDanger(plan) : false;
    const del = plan ? deleteRows(plan) : [];
    const keep = plan ? keepRows(plan) : [];
    const button = (id, label, bg, fg, on, f) => h_flex().id(id).h(32).px(14).items_center().rounded(8).border_1().border_color(id === "rr-no" ? t.input : bg).bg(bg).text_color(fg)
      .when(on, (e) => e.cursor_pointer().hover((s) => s.opacity(0.88)).on_click((_e, cx) => f(cx)))
      .when(!on, (e) => e.opacity(0.4))
      .child(label);
    const title = plan ? messageLines(plan)[0] : this.ticket;
    return v_flex()
      .id("remove-run")
      .track_focus(this.handle)
      .on_key_down((e, cx) => {
        if (e.key === "escape") this.close();
        else if (e.key === "enter" && plan && enterConfirms(plan)) this.confirm(cx);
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
        .child(div().flex_1().min_w(0).truncate().text_size(15).font_semibold().text_color(t.foreground).child(`Remove run ${title}?`))
        .child(div().text_size(11).text_color(t.dim).child("Esc")))
      .when(Boolean(plan), (e) => e.children(messageLines(plan).slice(1).map((line) => div().text_color(t.muted).child(line))))
      .when(plan === null && !this.error, (e) => e.child(div().text_color(t.dim).child("Checking…")))
      .when(del.length > 0, (e) => e
        .child(div().text_color(t.blocked).child("Delete"))
        .child(v_flex().id("rr-delete").min_h(0).overflow_y_scrollbar().p(6).rounded(6).bg(t.raised).text_size(11.5)
          .children(del.map((r, i) => div().id(`rr-d-${i}`).truncate().text_color(t.foreground).child(r.text)))))
      .when(keep.length > 0, (e) => e
        .child(div().text_color(t.muted).child("Kept"))
        .child(v_flex().id("rr-keep").min_h(0).overflow_y_scrollbar().p(6).rounded(6).bg(t.raised).text_size(11.5)
          .children(keep.map((r, i) => div().id(`rr-k-${i}`).truncate().text_color(t.foreground).child(r.reason ? `${r.path} — ${r.reason}` : r.path)))))
      .when(Boolean(this.error), (e) => e.child(div().p(8).rounded(6).bg(alpha(t.blocked, 0.12)).text_color(t.blocked).child(this.error)))
      .child(div().flex_1())
      .child(h_flex().justify_end().gap(8).text_size(12)
        .child(button("rr-no", "Cancel", t.raised, t.foreground, true, () => this.close()))
        .child(button("rr-yes", plan ? confirmLabel(plan, this.busy) : "Remove", danger ? t.blocked : t.solid, t.solid_foreground, ready, (cx) => this.confirm(cx))));
  }
}
