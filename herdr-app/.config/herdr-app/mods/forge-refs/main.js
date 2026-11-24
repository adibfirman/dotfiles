// forge-refs: the References tab of a forge run window (props.run, props.worktree). The top is the list of this run's
// references (one row each: number, title, kind, size, and a "cut" mark). A click on a row shows it below: a text
// reference as markdown, a binary one with an Open button. The bottom is the add form: type or drop a URL, a
// Confluence page, JIRA-123, or a file or image path, one per line, then Add. A failed add keeps the typed text.
// The list, the selected row, and the run are kept in shared "refs.cache" for this run: a reopened panel draws them
// at once. The pure rules (parsing, splitting, labels) live in ./model.js.
import { View, div, image } from "gpui-kit";
import { v_flex, h_flex, TextView, TextareaState, Textarea, v_resizable, resizable_panel } from "gpui-base";
import { theme, exec, readTextFile, home, shared, setShared, window, props as given } from "herdr";
import * as fs from "fs/promises";
import { DETAIL_MIN, LIST_DEFAULT, LIST_MIN, addLines, clampListHeight, cutNote, firstNew, fitSize, imageSize, listPrefsText, needsCopy, parseListHeight, parseRefs, pasteLine, pasteName, refAction, refPath, sizeLabel, splitLines, viewPath, viewTracker } from "./model.js";

const LIST_MS = 8000;
const forgeBin = () => `${home()}/.local/bin/forge`;
// One prefs file for all runs: the height of the saved list.
const prefsFile = () => `${home()}/.config/herdr-app/data/forge-refs/prefs.json`;
// Writes the clipboard PNG to the file path in argv. The file is closed and removed again when the write fails.
const PASTE_SCRIPT = `on run argv
set f to open for access (POSIX file (item 1 of argv)) with write permission
try
set eof f to 0
write (the clipboard as «class PNGf») to f
close access f
on error errMsg number errNum
try
close access f
end try
error errMsg number errNum
end try
end run`;

export default class Refs extends View {
  init(_props, cx) {
    this.run = given()?.run ?? null;
    this.worktree = given()?.worktree ?? null;
    // An old run (from the earlier forge): its list shows, but it gets no add form and takes no dropped files.
    this.old = given()?.old === true;
    this.form =TextareaState.new({ placeholder: "A URL, a Confluence page, JIRA-123, or a file or image path (one per line)", rows: 4 });
    this.form.on("paste_other", (_e, cx) => this.pasteImage(cx));
    Object.assign(this, { items: [], sel: null, text: null, img: null, room: 0, wantH: LIST_DEFAULT, dragH: null, space: 0, seq: 0, detailError: null, error: null, adding: false, cacheKey: null });
    this.views = viewTracker();
    const c = shared("refs.cache");
    if (this.run && c?.run === this.run) {
      this.items = c.items ?? [];
      this.sel = c.sel ?? null;
    }
    // A new copy runs no add yet: a lock left by a closed copy goes.
    if (this.run && shared("refs.busy")?.run === this.run) setShared("refs.busy", null);
    // The saved list height. A missing or bad file gives the default. A drag made meanwhile wins.
    cx.spawn(async (cx) => {
      let text = null;
      try {
        const f = prefsFile();
        if (await fs.exists(f)) text = await fs.readFile(f, "utf8");
      } catch {
        text = null;
      }
      if (this.dragH == null) this.wantH = parseListHeight(text);
      cx.notify();
    });
    if (!this.run) return;
    cx.timer.every(LIST_MS, (cx) => this.load(cx));
    this.load(cx);
    if (this.sel != null) this.select(this.sel, cx);
  }

  // Keep the dragged height at once, then write it. It stays only in this panel when the write fails.
  saveListHeight(h, cx) {
    this.dragH = h;
    cx.spawn(async (cx) => {
      try {
        const f = prefsFile();
        await fs.mkdir(f.slice(0, f.lastIndexOf("/")), { recursive: true });
        await fs.writeFile(f, listPrefsText(h));
        this.wantH = h;
        this.dragH = null;
      } catch {
        this.dragH = h;
      }
      cx.notify();
    });
  }

  // The panel goes (a tab switch reopens it): keep the list and the selection for the next panel of this run.
  close() {
    if (this.adding && shared("refs.busy")?.run === this.run) setShared("refs.busy", null);
    this.saveCache();
  }

  // shared "refs.cache": this run's list and selected row. The text of a row is read again on open, not kept.
  // Written only when it changed.
  saveCache() {
    if (!this.run) return;
    const c = { run: this.run, items: this.items, sel: this.sel };
    const key = JSON.stringify(c);
    if (key === this.cacheKey) return;
    this.cacheKey = key;
    setShared("refs.cache", c);
  }

  // The list from `forge refs list`, or null on any failure (the caller keeps its cached list).
  async fetchList() {
    const r = await exec(forgeBin(), ["refs", "list", "--run", this.run, "--json"], { timeout: 30_000 }).catch(() => null);
    if (!r || r.code !== 0) return null;
    return parseRefs(r.stdout);
  }

  // Reload the list on the timer and on open. Skipped while an add runs: the add reloads it itself.
  load(cx) {
    if (this.adding || !this.run) return;
    cx.spawn(async (cx) => {
      const list = await this.fetchList();
      if (list) {
        this.items = list;
        this.saveCache();
        cx.notify();
      }
    });
  }

  // Show one row. A text row is read from the run folder; a binary row has no text to show.
  async select(n, cx) {
    const seq = ++this.seq;
    this.sel = n;
    this.text = null;
    this.img = null;
    this.detailError = null;
    const ref = this.items.find((r) => r.n === n);
    if (!ref) this.sel = null;
    this.saveCache();
    cx.notify();
    if (!ref) return;
    if (refAction(ref) === "image") {
      await this.loadImage(ref, n, seq, cx);
      return;
    }
    if (ref.binary) return;
    const path = refPath(this.run, ref);
    let text = null;
    try {
      text = await readTextFile(path);
    } catch (e) {
      this.detailError = `Could not read ${path}: ${String(e?.message ?? e)}`;
    }
    // Only the newest select gets the text: a click while this read runs wins.
    if (this.seq !== seq) return;
    if (text == null && !this.detailError) this.detailError = `Could not read ${path}`;
    this.text = text;
    cx.notify();
  }

  // image() reads only inside ~/.config/herdr-app, so the image is copied there first.
  // The copy is written when it is missing or its bytes differ from the source (needsCopy). The image is
  // drawn only after the copy is current. Only the newest select (seq) changes the state.
  async loadImage(ref, n, seq, cx) {
    const src = refPath(this.run, ref);
    const rel = viewPath(this.run, ref);
    const abs = `${home()}/.config/herdr-app/${rel}`;
    try {
      const bytes = await fs.readFile(src);
      const size = imageSize(bytes);
      if (!size) {
        if (this.seq === seq) this.detailError = `Could not read the size of ${ref.file}`;
        return;
      }
      const had = await fs.exists(abs);
      const old = had ? await fs.readFile(abs).catch(() => null) : null;
      if (needsCopy(had, bytes, old)) {
        await fs.mkdir(abs.slice(0, abs.lastIndexOf("/")), { recursive: true });
        await fs.writeFile(abs, bytes);
      }
      this.views.markCopied(rel);
      if (this.seq === seq) this.img = { rel, w: size.w, h: size.h };
    } catch (e) {
      if (this.seq === seq) this.detailError = `Could not show ${src}: ${String(e?.message ?? e)}`;
    } finally {
      cx.notify();
    }
  }

  // Send the typed lines to `forge refs add`. On success the form clears and the new row opens. On failure the
  // typed text stays, so no line the user typed is lost.
  add(cx) {
    // A line that is exactly "--" is dropped: it would end the flags of forge refs add.
    const lines = splitLines(this.form.value()).filter((l) => l !== "--");
    if (lines.length === 0 || this.adding || this.old) return;
    const sent = this.form.value();
    const before = this.items;
    this.adding = true;
    this.error = null;
    setShared("refs.busy", { run: this.run, label: "Add reference", at: Date.now() });
    cx.notify();
    cx.spawn(async (cx) => {
      let r;
      try {
        // "--" ends the flags, so a line that starts with "-" is a reference, not a flag.
        r = await exec(forgeBin(), ["refs", "add", "--run", this.run, "--", ...lines], { cwd: this.worktree, timeout: 120_000 });
      } catch (e) {
        r = { code: 1, stderr: String(e?.message ?? e), stdout: "" };
      }
      try {
        if (r.code !== 0) {
          this.error = (r.stderr || r.stdout || "").trim() || "forge refs add failed";
        } else {
          this.error = null;
          // Clear only when the user has not typed since the add began.
          if (this.form.value() === sent) this.form.set_value("");
          const list = await this.fetchList();
          if (list) this.items = list;
          const fresh = firstNew(before, this.items);
          if (fresh) await this.select(fresh.n, cx);
        }
      } finally {
        this.adding = false;
        if (shared("refs.busy")?.run === this.run) setShared("refs.busy", null);
        this.saveCache();
        cx.notify();
      }
    });
  }

  // Files dropped on the panel: their paths go into the form, one per line, without duplicates.
  dropped(paths, cx) {
    if (this.old) return;
    this.form.set_value(addLines(this.form.value(), paths).join("\n"));
    cx.notify();
  }

  // A paste with no text (a screenshot, say). Only macOS: osascript writes the clipboard PNG to a new file, and the
  // file's path goes into the form like a dropped file. The path is added only when osascript exits 0.
  pasteImage(cx) {
    if (window()?.platform !== "macos") {
      this.pasteFailed(cx);
      return;
    }
    cx.spawn(async (cx) => {
      const dir = `${home()}/.config/herdr-app/data/forge-refs/paste`;
      const file = `${dir}/${pasteName(new Date())}`;
      let r;
      try {
        await fs.mkdir(dir, { recursive: true });
        r = await exec("osascript", ["-e", PASTE_SCRIPT, file], { timeout: 30_000 });
      } catch {
        r = { code: 1 };
      }
      const line = pasteLine(r.code, file);
      if (line) {
        this.error = null;
        this.dropped([line], cx);
      } else {
        await fs.unlink(file).catch(() => {});
        this.pasteFailed(cx);
      }
    });
  }

  // The typed lines stay in the form. Only the error text changes.
  pasteFailed(cx) {
    this.error = "Could not read an image from the clipboard. Save it as a file and drop it here.";
    cx.notify();
  }

  // ---------------------------------------------------------------- render

  render(cx) {
    const t = theme();
    return v_flex().id("forge-refs").size_full().min_h(0).bg(t.background).text_color(t.foreground).text_size(13).overflow_hidden()
      .on_size_change((size, cx) => {
        if (Math.round(size.width) !== this.room) {
          this.room = Math.round(size.width);
          cx.notify();
        }
      })
      // In a run window, a press that reaches the window drags it: stop presses here, so the window stays where it is.
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .on_drop((e, cx) => this.dropped(e.paths ?? [], cx))
      .child(this.split(t))
      .child(this.old ? this.readOnly(t) : this.addForm(t));
  }

  // The list and the detail in a column with a draggable border. The list height is the saved one, kept between
  // LIST_MIN and the room that leaves DETAIL_MIN. The group id holds that height: a new height rebuilds the group.
  split(t) {
    const want = this.dragH ?? this.wantH;
    const h = clampListHeight(want, this.space);
    return div().id("refs-split-box").flex_1().min_h(0)
      .on_size_change((s, cx) => {
        const v = Math.round(s.height);
        if (v !== this.space) {
          this.space = v;
          cx.notify();
        }
      })
      .child(v_resizable(`refs-split-${h}`).size_full()
        .on_resize((sizes, cx) => this.saveListHeight(Math.round(sizes[0]), cx))
        .child(resizable_panel().size(h).size_range(LIST_MIN, Math.max(LIST_MIN, this.space - DETAIL_MIN)).child(this.list(t)))
        .child(resizable_panel().size_range(DETAIL_MIN).child(this.detail(t))));
  }

  // The bottom of an old run's panel: no add form, one line that says why.
  readOnly(t) {
    return v_flex().id("refs-readonly").flex_none().p(12).border_t(1).border_color(t.border)
      .child(div().text_size(11.5).text_color(t.dim).child("This run is from the earlier forge. Its references are read-only."));
  }

  // The button look of prs/main.js.
  button(t, id, label, f, primary = false) {
    return div().id(id).h(26).px(10).flex().items_center().rounded(6).text_size(12).cursor_pointer()
      .bg(primary ? t.solid : t.raised).text_color(primary ? t.solid_foreground : t.foreground).hover((s) => s.bg(primary ? t.solid : t.hover))
      .on_click((_e, cx) => f(cx)).child(label);
  }

  list(t) {
    return v_flex().id("refs-list").size_full().overflow_y_scrollbar().border_b(1).border_color(t.border)
      .when(this.items.length === 0, (e) => e.child(div().p(12).text_color(t.dim).child("No references yet.")))
      .children(this.items.map((ref) => this.row(t, ref)));
  }

  // One list row: number, title, kind, size, and a "cut" mark when the file was cut at 200 KB.
  row(t, ref) {
    const on = ref.n === this.sel;
    return h_flex().id(`refs-row-${ref.n}`).gap(10).px(14).py(7).items_center().border_b(1).border_color(t.border).cursor_pointer()
      .when(on, (e) => e.bg(t.raised)).hover((s) => s.bg(t.hover))
      .on_click((_e, cx) => this.select(ref.n, cx))
      .child(div().w(24).flex_none().text_color(t.dim).child(String(ref.n)))
      .child(div().flex_1().min_w(0).truncate().child(ref.title))
      .child(div().flex_none().text_size(11.5).text_color(t.dim).child(ref.kind))
      .child(div().flex_none().text_size(11.5).text_color(t.dim).child(sizeLabel(ref.bytes)))
      .when(Boolean(cutNote(ref)), (e) => e.child(div().flex_none().px(6).rounded(9).bg(t.raised).text_size(10.5).text_color(t.muted).child("cut")));
  }

  // The selected row: a text row as markdown (selectable), a binary row with an Open button.
  detail(t) {
    const ref = this.items.find((r) => r.n === this.sel);
    const body = div().id("refs-detail").size_full().min_h(0).overflow_y_scrollbar().p(14);
    if (!ref) return body.when(this.items.length > 0, (e) => e.child(div().text_color(t.dim).child("Select a reference to see it.")));
    body.child(div().font_semibold().child(ref.title));
    const cut = cutNote(ref);
    if (cut) body.child(div().pt(2).text_size(11).text_color(t.dim).child(cut));
    if (refAction(ref) === "image" && this.img && this.views.ready(this.img.rel)) {
      const f = fitSize(this.img.w, this.img.h, Math.max(80, this.room - 28));
      body.child(div().pt(10).child(image(this.img.rel).flex_none().w(f.w).h(f.h).rounded(4)));
    }
    if (ref.binary) {
      body.child(div().pt(10).child(this.button(t, "refs-open", "Open", () => exec("open", [refPath(this.run, ref)]).catch(() => {}))));
    } else if (this.text != null) {
      body.child(div().pt(10).min_w(0).text_size(12).child(TextView.markdown("fr-md", this.text).selectable()));
    }
    if (this.detailError) body.child(div().pt(10).text_size(11).text_color(t.blocked).child(this.detailError));
    return body;
  }

  // The add form: the text box, the Add button, and the error under it.
  addForm(t) {
    return v_flex().id("refs-form").flex_none().gap(8).p(12).border_t(1).border_color(t.border)
      .child(div().px(10).py(8).rounded(6).border_1().border_color(t.input).bg(t.background).child(Textarea.new(this.form).text_size(12)))
      .child(h_flex().gap(8).items_center()
        .child(this.button(t, "refs-add", this.adding ? "Adding…" : "Add", (cx) => this.add(cx), true).disabled(this.adding)))
      .when(Boolean(this.error), (e) => e.child(div().text_size(11).text_color(t.blocked).child(this.error)));
  }
}
