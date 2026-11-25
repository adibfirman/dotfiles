// forge-refs: the References tab of a forge run window (props.run, props.worktree). The top is the list of this run's
// references (one row each: number, title, kind, size, and a "cut" mark). No row is open at first and none opens on
// its own. A click on a row shows it below, in a detail panel with a draggable border: a text reference as markdown,
// a binary one with an Open button. A click on the open row closes it. The Add button is at the top right of the list
// panel (an old run has none; its bottom bar only says the run is read-only). Add opens one
// add row as the last row of the list: type or drop a URL, a Confluence page, JIRA-123, a file or image path, or plain
// text (saved as a note), one per line, then Save (or Cancel). A failed save keeps the row and the typed text.
// The list and the run are kept in shared "refs.cache" for this run: a reopened panel draws them at once.
// The pure rules (parsing, splitting, labels) live in ./model.js.
import { View, div, image } from "gpui-kit";
import { v_flex, h_flex, TextView, TextareaState, Textarea, v_resizable, resizable_panel } from "gpui-base";
import { theme, exec, readTextFile, home, shared, setShared, window, props as given } from "herdr";
import * as fs from "fs/promises";
import { DETAIL_DEFAULT, DETAIL_MIN, LIST_MIN, addLines, clampDetailHeight, cutNote, detailPrefsText, fitSize, imageSize, needsCopy, parseDetailHeight, parseRefs, pasteLine, pasteName, refAction, refPath, sizeLabel, splitLines, viewPath, viewTracker } from "./model.js";

const LIST_MS = 8000;
const forgeBin = () => `${home()}/.local/bin/forge`;
// One prefs file for all runs: the height of the saved detail panel.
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
  // A tab click releases this view, and close() may not run for a nested view: load and the add flow call saveCache() themselves.
  init(props0, cx) {
    const given0 = props0 ?? given() ?? {};
    this.run = given0.run ?? null;
    this.worktree = given0.worktree ?? null;
    // An old run (from the earlier forge): its list shows, but it gets no add row and takes no dropped files.
    this.old = given0.old === true;
    this.form = TextareaState.new({ placeholder: "A URL, a Confluence page, JIRA-123, a file or image path, or plain text saved as a note (one per line)", rows: 1 });
    this.form.set_auto_grow(1, 20);
    this.form.on("paste_other", (_e, cx) => this.pasteImage(cx));
    Object.assign(this, { items: [], sel: null, text: null, img: null, room: 0, wantH: DETAIL_DEFAULT, dragH: null, space: 0, seq: 0, detailError: null, error: null, adding: false, foreign: false, addOpen: false, cacheKey: null });
    this.views = viewTracker();
    const c = shared("refs.cache");
    // Only the list is restored: no row is open in a new panel, and a "sel" in an old cache is ignored.
    if (this.run && c?.run === this.run) this.items = c.items ?? [];
    // An add of this run that a closed copy started still runs: this copy waits for it, for at most 180 s.
    const busy = shared("refs.busy");
    if (this.run && busy?.run === this.run && Date.now() - (busy.at ?? 0) < 180000) {
      this.adding = true;
      this.foreign = true;
    }
    // The saved detail height. A missing or bad file gives the default. A drag made meanwhile wins.
    cx.spawn(async (cx) => {
      let text = null;
      try {
        const f = prefsFile();
        if (await fs.exists(f)) text = await fs.readFile(f, "utf8");
      } catch {
        text = null;
      }
      if (this.dragH == null) this.wantH = parseDetailHeight(text);
      cx.notify();
    });
    if (!this.run) return;
    cx.timer.every(LIST_MS, (cx) => this.load(cx));
    this.load(cx);
  }

  // Keep the dragged height at once, then write it. It stays only in this panel when the write fails.
  saveDetailHeight(h, cx) {
    this.dragH = h;
    cx.spawn(async (cx) => {
      try {
        const f = prefsFile();
        await fs.mkdir(f.slice(0, f.lastIndexOf("/")), { recursive: true });
        await fs.writeFile(f, detailPrefsText(h));
        this.wantH = h;
        this.dragH = null;
      } catch {
        this.dragH = h;
      }
      cx.notify();
    });
  }

  // The panel goes: keep the list for the next panel of this run. A tab click releases this view and may skip close(), so load and the add flow also call saveCache().
  close() {
    this.saveCache();
  }

  // shared "refs.cache": this run's list. The text of a row is read again on open, not kept.
  // Written only when it changed.
  saveCache() {
    if (!this.run) return;
    const c = { run: this.run, items: this.items };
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

  // Reload the list on the timer and on open. Skipped while an add runs: the add reloads it itself. A lock that
  // a closed copy left is dropped when it is gone, for another run, or 180 s old.
  load(cx) {
    if (this.adding && this.foreign) {
      const b = shared("refs.busy");
      if (!b || b.run !== this.run || Date.now() - (b.at ?? 0) >= 180000) {
        this.adding = false;
        this.foreign = false;
        cx.notify();
      }
    }
    if (this.adding || !this.run) return;
    cx.spawn(async (cx) => {
      const list = await this.fetchList();
      if (list) {
        this.items = list;
        if (this.sel != null && !list.some((r) => r.n === this.sel)) this.close_row();
        this.saveCache();
        cx.notify();
      }
    });
  }

  // Close the open row: a read that still runs is dropped (seq), and the detail state clears.
  close_row() {
    ++this.seq;
    this.sel = null;
    this.text = null;
    this.img = null;
    this.detailError = null;
  }

  // A click on a row. The open row closes. Any other row opens: a text row is read from the run folder; a binary
  // row has no text to show.
  async toggle(n, cx) {
    if (n === this.sel) {
      this.close_row();
      cx.notify();
      return;
    }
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
    // Only the newest toggle gets the text: a click while this read runs wins.
    if (this.seq !== seq) return;
    if (text == null && !this.detailError) this.detailError = `Could not read ${path}`;
    this.text = text;
    cx.notify();
  }

  // image() reads only inside ~/.config/herdr-app, so the image is copied there first.
  // The copy is written when it is missing or its bytes differ from the source (needsCopy). The image is
  // drawn only after the copy is current. Only the newest toggle (seq) changes the state.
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

  // The Add button: one add row opens at the end of the list, empty, with the cursor in it.
  openAdd(cx) {
    if (this.old || this.addOpen) return;
    this.addOpen = true;
    this.error = null;
    this.form.set_value("");
    cx.notify();
    this.form.focus();
  }

  // The Cancel button: the row closes and the typed text goes. No command runs. Not while a save runs.
  cancelAdd(cx) {
    if (this.adding) return;
    this.addOpen = false;
    this.error = null;
    this.form.set_value("");
    cx.notify();
  }

  // Send the typed lines to `forge refs add`. On success the row closes and the list reloads. On failure the row
  // and the typed text stay, so no line the user typed is lost.
  save(cx) {
    // A line that is exactly "--" is dropped: it would end the flags of forge refs add.
    const lines = splitLines(this.form.value()).filter((l) => l !== "--");
    if (lines.length === 0 || this.adding || this.old) return;
    const sent = this.form.value();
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
          // Close the row only when the user has not typed since the save began.
          if (this.form.value() === sent) {
            this.addOpen = false;
            this.form.set_value("");
          }
          const list = await this.fetchList();
          if (list) this.items = list;
        }
      } finally {
        this.adding = false;
        if (shared("refs.busy")?.run === this.run) setShared("refs.busy", null);
        this.saveCache();
        cx.notify();
      }
    });
  }

  // Files dropped on the panel: the add row opens when it is closed, and the paths go into it, one per line,
  // without duplicates.
  dropped(paths, cx) {
    if (this.old) return;
    if (!this.addOpen) {
      this.addOpen = true;
      this.error = null;
    }
    this.form.set_value(addLines(this.form.value(), paths).join("\n"));
    cx.notify();
    this.form.focus();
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
      .when(this.old, (e) => e.child(this.readOnly(t)));
  }

  // With no open row the list fills the room, with no border. With an open row the list and the detail sit in a
  // column with a draggable border. The detail height is the saved one, kept between DETAIL_MIN and the room that
  // leaves LIST_MIN. The group id holds that height: a new height rebuilds the group.
  split(t) {
    const box = div().id("refs-split-box").flex_1().min_h(0)
      .on_size_change((s, cx) => {
        const v = Math.round(s.height);
        if (v !== this.space) {
          this.space = v;
          cx.notify();
        }
      });
    if (this.sel == null || !this.items.some((r) => r.n === this.sel)) return box.child(this.list(t, false));
    const h = clampDetailHeight(this.dragH ?? this.wantH, this.space);
    return box.child(v_resizable(`refs-split-${h}`).size_full()
      .on_resize((sizes, cx) => this.saveDetailHeight(Math.round(sizes[1]), cx))
      .child(resizable_panel().size_range(LIST_MIN).child(this.list(t, true)))
      .child(resizable_panel().size(h).size_range(DETAIL_MIN, Math.max(DETAIL_MIN, this.space - LIST_MIN)).child(this.detail(t))));
  }

  // The bottom of an old run's panel: no add button, one line that says why.
  readOnly(t) {
    return v_flex().id("refs-readonly").flex_none().p(12).border_t(1).border_color(t.border)
      .child(div().text_size(11.5).text_color(t.dim).child("This run is from the earlier forge. Its references are read-only."));
  }

  // The button look of prs/main.js.
  // A dim button is off: half faded, and it takes no click.
  button(t, id, label, f, primary = false, dim = false) {
    return div().id(id).h(26).px(10).flex().items_center().rounded(6).text_size(12).cursor_pointer()
      .bg(primary ? t.solid : t.raised).text_color(primary ? t.solid_foreground : t.foreground).hover((s) => s.bg(primary ? t.solid : t.hover))
      .on_click((_e, cx) => f(cx)).child(label)
      .when(dim, (e) => e.opacity(0.5).disabled(true));
  }

  list(t, border) {
    return v_flex().id("refs-list").size_full().when(border, (e) => e.border_b(1).border_color(t.border))
      .when(!this.old, (e) => e.child(h_flex().id("refs-head").flex_none().justify_end().px(12).py(6)
        .child(this.button(t, "refs-add", "Add", (cx) => this.openAdd(cx), true))))
      .child(v_flex().id("refs-rows").flex_1().min_h(0).overflow_y_scrollbar()
        .when(this.items.length === 0, (e) => e.child(div().p(12).text_color(t.dim).child("No references yet.")))
        .children(this.items.map((ref) => this.row(t, ref)))
        .when(this.addOpen && !this.old, (e) => e.child(this.addRow(t))));
  }

  // The add row: the last row of the list. The text box, Save and Cancel, and the error under them.
  addRow(t) {
    return v_flex().id("refs-add-row").gap(6).px(14).py(8).border_b(1).border_color(t.border)
      .child(h_flex().gap(8).items_start()
        .child(div().flex_1().min_w(0).px(10).py(8).rounded(6).border_1().border_color(t.input).bg(t.background).child(Textarea.new(this.form).text_size(12)))
        .child(this.button(t, "refs-save", "Save", (cx) => this.save(cx), true, this.adding))
        .child(this.button(t, "refs-cancel", "Cancel", (cx) => this.cancelAdd(cx), false, this.adding)))
      .when(Boolean(this.error), (e) => e.child(div().text_size(11).text_color(t.blocked).child(this.error)));
  }

  // One list row: number, title, kind, size, and a "cut" mark when the file was cut at 200 KB.
  row(t, ref) {
    const on = ref.n === this.sel;
    return h_flex().id(`refs-row-${ref.n}`).gap(10).px(14).py(7).items_center().border_b(1).border_color(t.border).cursor_pointer()
      .when(on, (e) => e.bg(t.raised)).hover((s) => s.bg(t.hover))
      .on_click((_e, cx) => this.toggle(ref.n, cx))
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
    if (!ref) return body;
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
}
