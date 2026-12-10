import { View, div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { props, closeOverlay, theme, exec, home, notify, shared, setShared } from "herdr";
import {
  parsePlan, confirmLabel, confirmDanger, enterConfirms, messageLines, deleteRows, keepRows, removeArgs, successText,
  changedRows, cleanCount, cleanMessageLines, cleanDeleteRows, cleanKeepRows, cleanArgs, cleanSuccessText,
} from "./plan.js";

const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);
const forgeBin = () => `${home()}/.local/bin/forge`;

// Two modes. "remove" (the default): forge remove deletes the whole run. "clean": forge pr clean deletes only the
// worktrees of the merged pull requests of the run, and the run stays.
export default class RemoveRun extends View {
  init(_props, cx) {
    const p = props() ?? {};
    Object.assign(this, { dir: p.dir, ticket: p.ticket ?? "", overlay: p.overlay, mode: p.mode === "clean" ? "clean" : "remove", plan: null, error: null, busy: false });
    this.handle = cx.focus_handle();
    this.handle.focus();
    this.load(cx);
  }

  load(cx) {
    const args = this.mode === "clean" ? ["pr", "clean", "--run", this.dir, "--plan"] : ["remove", "--run", this.dir, "--plan"];
    cx.spawn(async (cx) => {
      try {
        const r = await exec(forgeBin(), args, { timeout: 60000 });
        if (r.code === 0) this.plan = parsePlan(r.stdout);
        else this.error = String(r.stderr || r.stdout || `forge ${args.slice(0, -3).join(" ")} --plan failed`).trim();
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

  // force: the clean mode deletes the worktrees with uncommitted changes too (Delete anyway).
  confirm(cx, force = false) {
    if (this.busy || !this.plan) return;
    const clean = this.mode === "clean";
    if (clean && !force && cleanCount(this.plan) === 0) return;
    this.busy = true;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      let done = false;
      try {
        const r = await exec(forgeBin(), clean ? cleanArgs(this.dir, force) : removeArgs(this.dir, this.plan), { timeout: 120000 });
        // A clean up that failed half way changed the run too: the PR tab loads again in both cases.
        if (clean) {
          setShared("prs.cleaned", { run: this.dir, at: Date.now() });
          setShared("forge.runsAgain", Date.now());
        }
        if (r.code !== 0) {
          this.error = String(r.stderr || r.stdout || (clean ? "clean up failed" : "remove failed")).trim();
          return;
        }
        if (clean) {
          notify({ title: "Forge: worktrees cleaned", body: cleanSuccessText(this.plan, r.stdout), level: "success" });
        } else {
          this.cleanUp();
          notify({ title: "Forge: run removed", body: successText(this.plan), level: "success" });
        }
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
    const clean = this.mode === "clean";
    const ready = plan !== null && !this.busy;
    const danger = plan && !clean ? confirmDanger(plan) : false;
    const del = plan ? (clean ? cleanDeleteRows(plan) : deleteRows(plan)) : [];
    const keep = plan ? (clean ? cleanKeepRows(plan) : keepRows(plan)) : [];
    const changed = plan && clean ? changedRows(plan) : [];
    const lines = plan ? (clean ? cleanMessageLines(plan) : messageLines(plan)) : [];
    const canClean = plan !== null && cleanCount(plan) > 0;
    const button = (id, label, bg, fg, on, f) => h_flex().id(id).h(32).px(14).items_center().rounded(8).border_1().border_color(id === "rr-no" ? t.input : bg).bg(bg).text_color(fg)
      .when(on, (e) => e.cursor_pointer().hover((s) => s.opacity(0.88)).on_click((_e, cx) => f(cx)))
      .when(!on, (e) => e.opacity(0.4))
      .child(label);
    const title = plan ? lines[0] : this.ticket;
    return v_flex()
      .id("remove-run")
      .track_focus(this.handle)
      .on_key_down((e, cx) => {
        if (e.key === "escape") this.close();
        else if (e.key === "enter" && plan && enterConfirms(plan) && (!clean || canClean)) this.confirm(cx);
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
        .child(div().flex_1().min_w(0).truncate().text_size(15).font_semibold().text_color(t.foreground).child(clean ? `Clean up ${title}?` : `Remove run ${title}?`))
        .child(div().text_size(11).text_color(t.dim).child("Esc")))
      .when(Boolean(plan), (e) => e.children(lines.slice(1).map((line) => div().text_color(t.muted).child(line))))
      .when(plan === null && !this.error, (e) => e.child(div().text_color(t.dim).child("Checking…")))
      .when(clean && plan !== null && del.length === 0, (e) => e.child(div().text_color(t.dim).child("No merged pull request has a worktree to delete.")))
      .when(del.length > 0, (e) => e
        .child(div().text_color(t.blocked).child("Delete"))
        .child(v_flex().id("rr-delete").min_h(0).overflow_y_scrollbar().p(6).rounded(6).bg(t.raised).text_size(11.5)
          .children(del.map((r, i) => div().id(`rr-d-${i}`).truncate().text_color(t.foreground).child(r.text)))))
      .when(changed.length > 0, (e) => e
        .child(v_flex().id("rr-changed").gap(4).p(8).rounded(6).bg(alpha(t.blocked, 0.12)).text_size(11.5)
          .child(div().text_color(t.blocked).child("Uncommitted changes. Clean up keeps these worktrees. Delete anyway deletes them and their changes."))
          .children(changed.map((r, i) => div().id(`rr-c-${i}`).truncate().text_color(t.foreground).child(r.text)))))
      .when(keep.length > 0, (e) => e
        .child(div().text_color(t.muted).child("Kept"))
        .child(v_flex().id("rr-keep").min_h(0).overflow_y_scrollbar().p(6).rounded(6).bg(t.raised).text_size(11.5)
          .children(keep.map((r, i) => div().id(`rr-k-${i}`).truncate().text_color(t.foreground).child(r.reason ? `${r.path} — ${r.reason}` : r.path)))))
      .when(Boolean(this.error), (e) => e.child(div().p(8).rounded(6).bg(alpha(t.blocked, 0.12)).text_color(t.blocked).child(this.error)))
      .child(div().flex_1())
      .child(h_flex().justify_end().gap(8).text_size(12)
        .child(button("rr-no", "Cancel", t.raised, t.foreground, true, () => this.close()))
        .when(clean && changed.length > 0, (e) => e.child(button("rr-force", this.busy ? "Deleting…" : "Delete anyway", t.blocked, t.solid_foreground, ready, (cx) => this.confirm(cx, true))))
        .when(clean, (e) => e.child(button("rr-yes", this.busy ? "Cleaning…" : "Clean up", t.solid, t.solid_foreground, ready && canClean, (cx) => this.confirm(cx))))
        .when(!clean, (e) => e.child(button("rr-yes", plan ? confirmLabel(plan, this.busy) : "Remove", danger ? t.blocked : t.solid, t.solid_foreground, ready, (cx) => this.confirm(cx)))));
  }
}
