// forge-start: the dialog behind the projects "+". You pick a space, then its repo or workspace is read. You write the
// request, the branch, the repos (a workspace), and the explore mode. Start runs `forge start` in that folder.
// Settings show the explore default and the models, read-only.
// Opened as: openOverlay({ mod: "forge-start", kind: "dialog", props: { spaces: [{ id, name, folder }] } }).
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex, InputState, Input, TextareaState, Textarea, Popover } from "gpui-base";
import { props, closeOverlay, theme, exec, home, readTextFile, writeTextFile, notify, setShared, window } from "herdr";
import * as fs from "fs/promises";
import { PASTE_SCRIPT, pasteLine, pasteName, requestText, slugOf, canSaveDraft, draftFile, draftRows, saveDraftFile, deleteDraftFile, removeDraftAfterStart, startArgs, beginArgs, overrideSetArgs, startBlocked, parseRefs, branchText } from "./model.js";

// A Lucide icon from omarchy-chrome/; it takes the text color of its parent.
const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();

const forgeBin = () => `${home()}/.local/bin/forge`;
const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);
const forge = async (args, cwd) => {
  const r = await exec(forgeBin(), args, { cwd, timeout: 120_000 }).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) }));
  return { ok: r.code === 0, out: r.stdout, err: (r.stderr || r.stdout || "").trim() };
};
// Draft files: the model.js helpers take these calls. A command that fails, or rejects, throws its error text.
const runOk = (cmd, args) => exec(cmd, args).catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) }));
const throwIfFailed = (r) => {
  if (r.code !== 0) throw new Error((r.stderr || r.stdout || "command failed").trim());
};
const draftIo = {
  mkdir: (dir) => runOk("mkdir", ["-p", dir]).then(throwIfFailed),
  write: (file, text, expected) => writeTextFile(file, text, expected),
  rm: (file) => runOk("rm", ["-f", file]).then(throwIfFailed),
  read: (file) => readTextFile(file),
};
const capital = (s) => (s ? s[0].toUpperCase() + s.slice(1) : "");

export default class ForgeStart extends View {
  init(_props, cx) {
    const p = props() ?? {};
    // Nothing is picked at the start: the run goes to the space you pick, never to the active one on its own.
    Object.assign(this, { spaces: p.spaces ?? [], space: null, folder: null, overlay: p.overlay, repo: null, workspace: false, childRepos: [], picked: new Set(), runs: [], error: null, busy: null, settings: null, settingsError: null, settingsOpen: false, notRepo: false, explore: "auto", drafts: [], bound: null, boundText: null, reposOpen: false, runOverrides: {} });
    this.branchIn = InputState.new({ placeholder: "Branch name, like feat/ABC-123" });
    // The search box of the repos list (the select under "Repos to add now").
    this.repoSearch = InputState.new({ placeholder: "Search repos" });
    this.goal = TextareaState.new({ placeholder: "What to build, the rules, and the files it should touch", rows: 5 });
    // References: one per line. forge fetches each one at Start (--ref).
    this.refs = TextareaState.new({ placeholder: "INT-639, a Confluence or GitHub URL, any other URL, or a file path", rows: 3 });
    this.refs.on("paste_other", (_e, cx) => this.pasteImage(cx));
  }

  // A click on a space chip: forget what the last space loaded, then load this one.
  pick(cx, s) {
    if (this.busy || s.id === this.space) return;
    Object.assign(this, { space: s.id, folder: s.folder ?? null, repo: null, runs: [], error: null, settings: null, settingsError: null, notRepo: false, workspace: false, childRepos: [], picked: new Set(), explore: "auto", drafts: [], bound: null, boundText: null, reposOpen: false, runOverrides: {} });
    cx.notify();
    this.load(cx);
  }

  // Drafts live in <main>/.forge/drafts: one request file each, written by "Save draft" and listed in the dialog.
  draftDir() {
    return `${this.repo.main}/.forge/drafts`;
  }

  // The drafts to list, by file name. A missing folder means no drafts. A file that cannot be read is skipped.
  async loadDrafts() {
    const dir = this.draftDir();
    const names = await fs.readdir(dir).catch(() => []);
    const entries = [];
    for (const name of names.filter((x) => x.endsWith(".md")).sort()) {
      const file = `${dir}/${name}`;
      const text = await readTextFile(file).catch(() => null);
      if (text !== null) entries.push({ file, text });
    }
    return draftRows(entries);
  }

  // The picked space's folder: its repo (or workspace), its runs, its drafts, and the settings. Each pick makes the
  // loads before it stale, so a slow load never writes over a space picked after it.
  load(cx) {
    const token = (this.loadToken = (this.loadToken ?? 0) + 1);
    const stale = () => token !== this.loadToken;
    cx.spawn(async (cx) => {
      try {
        if (!this.folder) throw new Error("This space has no folder.");
        const common = await exec("git", ["rev-parse", "--path-format=absolute", "--git-common-dir"], { cwd: this.folder }).catch(() => ({ code: 1 }));
        if (stale()) return;
        if (common.code !== 0) {
          // Not a git repo: a workspace when it holds repos (each repo keeps its own git), else offer git init.
          const kids = await exec("sh", ["-c", 'for d in "$1"/*/; do [ -e "$d.git" ] && basename "$d"; done; true', "forge-start", this.folder]).catch(() => null);
          if (stale()) return;
          this.childRepos = (kids?.stdout ?? "").split("\n").filter((x) => x && x !== "worktrees");
          if (!this.childRepos.length) {
            this.notRepo = true;
            throw new Error(`${this.folder} is not a git repo and holds no repos. Forge needs git for commits, diffs, undo, and PRs.`);
          }
          this.workspace = true;
          this.repo = { main: this.folder, top: this.folder };
        } else {
          const top = await exec("git", ["rev-parse", "--show-toplevel"], { cwd: this.folder });
          if (stale()) return;
          this.repo = { main: common.stdout.trim().replace(/\/\.git\/?$/, ""), top: top.stdout.trim() };
        }
        const r = await forge(["runs", "--json"], this.repo.main);
        if (stale()) return;
        if (!r.ok) throw new Error(r.err);
        this.runs = JSON.parse(r.out).filter((x) => x.main === this.repo.main);
        const drafts = await this.loadDrafts();
        if (stale()) return;
        this.drafts = drafts;
        const st = await forge(["settings", "--main", this.repo.main, "--json"], this.repo.main);
        if (stale()) return;
        if (st.ok) {
          this.settings = JSON.parse(st.out);
          this.explore = this.settings.explore === "me" ? "me" : "auto";
        } else {
          this.settingsError = st.err;
        }
      } catch (e) {
        if (stale()) return;
        this.error = String(e?.message ?? e);
      }
      cx.notify();
    });
  }

  close() {
    closeOverlay(this.overlay);
  }

  // A plain folder (no repos inside): make it a git repo with a first commit of what is there.
  gitInit(cx) {
    this.task(cx, "git init", async () => {
      for (const args of [["init", "-q"], ["add", "-A"], ["commit", "-q", "--allow-empty", "-m", "chore: start forge"]]) {
        const r = await exec("git", args, { cwd: this.folder, timeout: 120_000 });
        if (r.code !== 0) throw new Error((r.stderr || r.stdout).trim() || `git ${args[0]} failed`);
      }
      return `${this.folder} is now a git repo. Press + again to start a run.`;
    });
  }

  // A workspace repo chip: add or remove the repo from the list this run changes now.
  togglePick(cx, name) {
    if (this.busy) return;
    if (this.picked.has(name)) this.picked.delete(name);
    else this.picked.add(name);
    cx.notify();
  }

  // The explore chip: Auto (agents decide) or With me (you answer in the run window). Only this run changes.
  setExplore(cx, mode) {
    if (this.busy) return;
    this.explore = mode;
    cx.notify();
  }

  refList() {
    return this.refs.value().split("\n").map((x) => x.trim()).filter(Boolean);
  }

  // Files dropped anywhere on the dialog become references (absolute paths).
  dropped(paths, cx) {
    const have = this.refList();
    this.refs.set_value([...have, ...paths.filter((p) => !have.includes(p))].join("\n"));
    cx.notify();
  }

  // A paste with no text (a screenshot, say). Only macOS: osascript writes the clipboard PNG to a new file, and the
  // file's path goes into the references like a dropped file. The path is added only when osascript exits 0.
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

  // The typed lines stay in the references. Only the error text changes.
  pasteFailed(cx) {
    this.error = "Could not read an image from the clipboard. Save it as a file and drop it here.";
    cx.notify();
  }

  // The request as the form shows it now. Save draft keeps the references in the draft file (withRefs). Start does not:
  // the references go to forge only through --ref, so the request file has no refs list.
  formRequest(withRefs = true) {
    return requestText({
      branch: this.branchIn.value().trim(),
      repos: this.workspace ? [...this.picked] : [],
      refs: withRefs ? parseRefs(this.refs.value()) : [],
      goal: this.goal.value().trim(),
    });
  }

  // Save the form as a draft. A draft that Load picked is rewritten in place. Else a new file is made.
  saveDraft(cx) {
    if (!canSaveDraft({ space: this.space, repo: this.repo, goal: this.goal.value() })) return;
    this.task(cx, "save draft", () => {
      const dir = this.draftDir();
      const file = draftFile(dir, this.bound, this.goal.value().trim(), Date.now().toString(36).slice(-4));
      return saveDraftFile(draftIo, { dir, file, text: this.formRequest(), expected: this.bound ? this.boundText : null });
    });
  }

  // Load a draft into the form. It replaces what the form holds, with no confirm.
  loadDraft(cx, d) {
    this.branchIn.set_value(d.branch);
    this.goal.set_value(d.goal);
    this.refs.set_value(d.refs.join("\n"));
    this.picked = new Set(d.repos);
    Object.assign(this, { bound: d.file, boundText: d.text, error: null });
    cx.notify();
  }

  // Delete a draft file. When the form was bound to that draft, the form is unbound.
  deleteDraft(cx, d) {
    if (this.busy) return;
    cx.spawn(async (cx) => {
      try {
        await deleteDraftFile(draftIo, d.file);
        this.drafts = this.drafts.filter((x) => x.file !== d.file);
        if (this.bound === d.file) Object.assign(this, { bound: null, boundText: null });
        this.error = null;
      } catch (e) {
        // The file is still there: the row and the binding stay, so the draft can be found and deleted again.
        this.error = String(e?.message ?? e);
      }
      cx.notify();
    });
  }

  // Start: forge doctor first (its output is shown when it fails), then the request file, then forge start.
  // forge leaves nothing half-made when it fails, so nothing is removed here. The dialog stays open on an error.
  start(cx) {
    const goal = this.goal.value().trim();
    const branch = this.branchIn.value().trim();
    if (!goal || !this.repo || !this.space || startBlocked({ workspace: this.workspace, branch })) return;
    this.task(cx, "new run", async () => {
      const doc = await forge(["doctor"], this.repo.top);
      if (!doc.ok) throw new Error(doc.err || "forge doctor failed");
      const inbox = `${this.repo.main}/.forge/inbox`;
      // The request file is named after the goal's first words, plus a short suffix.
      const file = `${inbox}/${slugOf(goal)}-${Date.now().toString(36).slice(-4)}.md`;
      await runOk("mkdir", ["-p", inbox]).then(throwIfFailed);
      await writeTextFile(file, this.formRequest(false), null);
      const ovArgs = overrideSetArgs("x", this.runOverrides);
      let dir = "";
      if (ovArgs.length === 0) {
        const args = startArgs({ file, workspace: this.workspace, branch, repos: this.workspace ? [...this.picked] : [], explore: this.explore, space: this.space, refs: parseRefs(this.refs.value()) });
        const r = await forge(args, this.repo.top);
        if (!r.ok) {
          // The request file of this failed start is not used: remove it. A failed delete does not hide the error.
          await draftIo.rm(file).catch(() => {});
          throw new Error(r.err);
        }
        // The last line of the output is the run folder.
        dir = r.out.trim().split("\n").filter(Boolean).pop() ?? "";
      } else {
        const co = await forge(["start", "--chat-only", "--space", this.space, "--json"], this.repo.top);
        if (!co.ok) {
          await draftIo.rm(file).catch(() => {});
          throw new Error(co.err || "forge start --chat-only failed");
        }
        try {
          dir = JSON.parse(co.out)?.run ?? "";
        } catch {
          dir = "";
        }
        if (!dir) {
          await draftIo.rm(file).catch(() => {});
          throw new Error("forge start --chat-only returned no run dir");
        }
        for (const args of overrideSetArgs(dir, this.runOverrides)) {
          const sr = await forge(args, this.repo.top);
          if (!sr.ok) {
            await draftIo.rm(file).catch(() => {});
            throw new Error(sr.err || "forge models set failed");
          }
        }
        const bArgs = beginArgs({ run: dir, file, workspace: this.workspace, branch, repos: this.workspace ? [...this.picked] : [], explore: this.explore, refs: parseRefs(this.refs.value()) });
        const br = await forge(bArgs, this.repo.top);
        if (!br.ok) {
          await draftIo.rm(file).catch(() => {});
          throw new Error(br.err || "forge begin failed");
        }
      }
      // A bound draft is used up now that Start worked. This never throws.
      await removeDraftAfterStart(draftIo, this.bound, true);
      // "With me": the run window opens now, so the first round shows up in front of you.
      if (this.explore === "me") {
        setShared("forge.open", { dir, at: Date.now() });
        return "The run started. Answer its questions in the run window.";
      }
      return "The run started. Click the run in projects to watch it.";
    });
  }

  // The task of a button: one at a time. The dialog closes when the task works, and stays open with the error.
  task(cx, label, work) {
    if (this.busy) return;
    this.busy = label;
    this.error = null;
    cx.notify();
    cx.spawn(async (cx) => {
      try {
        const msg = await work();
        notify({ title: `Forge: ${label}`, body: msg, level: "success" });
        this.close();
      } catch (e) {
        this.error = String(e?.message ?? e);
      }
      this.busy = null;
      cx.notify();
    });
  }

  // The run's floating window: the runs list (forge-runs) opens it on shared "forge.open", the same as a click
  // on its row, so one place builds the window.
  openPanel(r) {
    setShared("forge.open", { dir: r.dir, at: Date.now() });
  }

  // Text and colour of a run row: the step while it runs, else Done, Stopped, or Old.
  runState(r, t) {
    if (r.old) return ["Old", t.dim];
    if (r.status === "done") return ["Done", t.done];
    if (r.status === "stopped") return ["Stopped", t.blocked];
    return [capital(r.step) || "Running", t.working];
  }

  // Cycle a per-run override (agent, model, or effort) for a role or "default".
  stepOverride(cx, role, field) {
    if (this.busy || !this.settings) return;
    const s = this.settings;
    const cur = this.runOverrides[role]?.[field] ?? "";
    const baseAgent = role === "default" ? (s.agentsFile?.default ?? "") : (s.models?.[role]?.agent ?? s.agentsFile?.default ?? "");
    const effAgent = field === "model" ? (this.runOverrides[role]?.agent || (role !== "default" ? this.runOverrides.default?.agent : "") || baseAgent) : "";
    let list = [];
    if (field === "agent") list = s.agents ?? [];
    else if (field === "model") list = s.agentModels?.[effAgent] ?? ["fable", "opus", "sonnet", "haiku"];
    else list = s.efforts ?? [];
    const opts = ["", ...list];
    const next = opts[(opts.indexOf(cur) + 1) % opts.length];
    const prev = { ...(this.runOverrides[role] ?? {}) };
    if (next) prev[field] = next;
    else delete prev[field];
    if (field === "agent" && next !== cur && prev.model) {
      const nextEff = next || (role !== "default" ? this.runOverrides.default?.agent : "") || baseAgent;
      const valid = s.agentModels?.[nextEff] ?? ["fable", "opus", "sonnet", "haiku"];
      if (!valid.includes(prev.model)) delete prev.model;
    }
    if (prev.agent || prev.model || prev.effort) this.runOverrides[role] = prev;
    else delete this.runOverrides[role];
    cx.notify();
  }

  // The settings panel: the explore default, and per-run model/agent/effort overrides for default and each role.
  settingsView(t) {
    const s = this.settings;
    if (!s) return div().text_size(11.5).text_color(this.settingsError ? t.blocked : t.dim).child(this.settingsError ? `Settings: ${this.settingsError}` : this.space ? "Loading settings…" : "Pick a space to see its settings.");
    const heading = (text) => div().pt(6).text_size(11.5).font_semibold().text_color(t.muted).child(text);
    const hasOverrides = Object.keys(this.runOverrides).length > 0;
    const rows = [
      ["default", { agent: s.agentsFile?.default ?? "", model: s.modelsFile?.default?.model ?? "", effort: s.modelsFile?.default?.effort ?? "" }],
      ...Object.entries(s.models ?? {}),
    ];
    const pill = (role, field, baseVal, w) => {
      const own = this.runOverrides[role]?.[field] ?? "";
      const defOv = role !== "default" ? (this.runOverrides.default?.[field] ?? "") : "";
      const text = own || defOv || baseVal || "none";
      const isOv = Boolean(own);
      const box = div().id(`fs-ov-${role}-${field}`).h(22).px(8).flex().items_center().rounded(5).text_size(11.5)
        .border_1().border_color(isOv ? alpha(t.accent, 0.6) : t.border)
        .bg(isOv ? alpha(t.accent, 0.12) : t.raised)
        .text_color(isOv ? t.accent : t.muted)
        .tooltip("Click to override for this run")
        .when(!this.busy, (e) => e.cursor_pointer().hover((x) => x.bg(t.hover)).on_click((_e, cx) => this.stepOverride(cx, role, field)));
      return (w ? box.w(w).flex_none() : box.flex_1().min_w(0)).child(div().min_w(0).truncate().child(text));
    };
    return v_flex().gap(8).p(12).rounded(8).bg(t.surface).border_1().border_color(t.border)
      .child(heading("Explore default"))
      .child(div().id("fs-explore-default").text_size(12).child(s.explore === "me" ? "With me" : "Auto"))
      .child(h_flex().justify_between().items_center()
        .child(heading("Models (click to override for this run)"))
        .when(hasOverrides, (e) => e.child(div().id("fs-reset-overrides").h(22).px(8).flex().items_center().rounded(5).text_size(11.5)
          .bg(t.raised).border_1().border_color(t.border).text_color(t.accent)
          .when(!this.busy, (x) => x.cursor_pointer().hover((y) => y.bg(t.hover)).on_click((_e, cx) => { this.runOverrides = {}; cx.notify(); }))
          .child("Reset overrides"))))
      .children(rows.map(([role, base]) => {
        const rowOv = this.runOverrides[role];
        const hasRowOv = Boolean(rowOv?.agent || rowOv?.model || rowOv?.effort);
        return h_flex().id(`fs-model-${role}`).gap(6).items_center().text_size(12)
          .child(div().w(96).flex_none().truncate().text_color(hasRowOv ? t.accent : role === "default" ? t.foreground : t.muted)
            .when(hasRowOv || role === "default", (x) => x.font_semibold()).child(role))
          .child(pill(role, "agent", base?.agent, 84))
          .child(pill(role, "model", base?.model, 0))
          .child(pill(role, "effort", base?.effort, 72));
      }))
      .child(div().id("fs-settings-where").text_size(11.5).text_color(t.dim)
        .child(`The models hold for every run. Change them with the gear next to the plus of the forge list (file: ${s.files.models}). The explore default is in ${s.files.config}.`));
  }

  render(cx) {
    const t = theme();
    const name = (this.repo ? this.repo.top.split("/").pop() : String(this.folder ?? "").split("/").pop()) || "pick a space";
    const branch = this.branchIn.value().trim();
    const blocked = startBlocked({ workspace: this.workspace, branch });
    const canStart = Boolean(this.goal.value().trim()) && Boolean(this.repo) && Boolean(this.space) && !blocked;
    const inputField = (state) => div().h(32).px(10).flex().items_center().rounded(6).border_1().border_color(t.input).bg(t.background)
      .child(Input.new(state).h_full().text_size(12));
    const areaField = (state) => div().px(10).py(8).rounded(6).border_1().border_color(t.input).bg(t.background)
      .child(Textarea.new(state).text_size(12));
    const label = (text, hint) => h_flex().gap(8).justify_between().items_end().text_size(11.5)
      .child(div().flex_none().font_semibold().text_color(t.muted).child(text))
      .when(Boolean(hint), (e) => e.child(div().min_w(0).truncate().text_color(t.dim).child(hint)));
    const button = (id, text, f, primary = false, enabled = true) => div().id(id).h(28).px(12).flex().flex_none().items_center().rounded(6).text_size(12)
      .bg(primary ? t.solid : t.raised).text_color(primary ? t.solid_foreground : t.foreground)
      .when(!this.busy && enabled, (e) => e.cursor_pointer().hover((x) => x.bg(primary ? t.solid : t.hover)).on_click((_e, cx) => f(cx)))
      .when(!enabled, (e) => e.opacity(0.5))
      .child(text);
    const chip = (id, text, on, tip, f) => div().id(id).h(24).px(10).flex().items_center().rounded(5).text_size(12)
      .bg(on ? t.selected : t.raised).text_color(on ? t.foreground : t.muted).tooltip(tip)
      .when(!this.busy, (e) => e.cursor_pointer().hover((x) => x.bg(t.hover)).on_click((_e, cx) => f(cx)))
      .child(text);
    const where = this.workspace ? "workspace" : "repo";
    // The repos select: a trigger with the picked names, and a Popover with a search box and the repo rows.
    // The Popover is controlled: a press on the trigger reports through on_open_change, and nothing opens while busy.
    const names = this.childRepos.filter((n) => this.picked.has(n));
    const q = this.repoSearch.value().trim().toLowerCase();
    const repoRows = this.childRepos.map((name, i) => ({ name, i })).filter((x) => !q || x.name.toLowerCase().includes(q));
    const repoSelect = () => Popover.new("fs-repos").anchor("top_left").open(Boolean(this.reposOpen))
      .on_open_change((o, cx) => {
        this.reposOpen = o && !this.busy;
        if (!this.reposOpen) this.repoSearch.set_value("");
        cx.notify();
      })
      .trigger(h_flex().id("fs-repos-trigger").h(32).w_full().px(10).gap(6).items_center().rounded(6).border_1().border_color(t.input).bg(t.background)
        .cursor_pointer().hover((x) => x.bg(t.hover)).tooltip("Pick the repos to add to the run now")
        .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(names.length ? t.foreground : t.dim).child(names.length ? names.join(", ") : "none"))
        .child(div().flex_none().flex().items_center().text_color(t.dim).child(ico("chevron-down", 12))))
      .content(v_flex().id("fs-repos-menu").w(360).max_h(280).p(4).gap(4).rounded(8).bg(t.popover).border_1().border_color(t.border).shadow_md()
        .child(inputField(this.repoSearch))
        .child(v_flex().id("fs-repos-list").flex_1().min_h(0).overflow_y_scrollbar().gap(2)
          .children(repoRows.length
            ? repoRows.map(({ name, i }) => h_flex().id(`fs-repo-${i}`).h(28).px(8).gap(8).items_center().rounded(5).text_size(12).cursor_pointer().hover((x) => x.bg(t.hover))
              .on_click((_e, cx) => this.togglePick(cx, name))
              .child(div().flex_1().min_w(0).truncate().child(name))
              .when(this.picked.has(name), (x) => x.child(div().flex_none().flex().items_center().text_color(t.accent).child(ico("check", 12)))))
            : [div().px(8).py(6).text_size(12).text_color(t.dim).child("No repo matches.")])));
    return v_flex().id("forge-start").size_full().min_h(0).bg(t.popover).text_color(t.foreground).text_size(13)
      .on_drop((e, cx) => this.dropped(e.paths ?? [], cx))
      .child(h_flex().h(44).flex_none().px(16).items_center().justify_between().border_b(1).border_color(t.border)
        .child(div().font_semibold().child(`Forge · ${name}`))
        .child(div().id("fs-close").text_color(t.muted).cursor_pointer().hover((x) => x.text_color(t.foreground)).on_click(() => this.close()).child(ico("x", 14))))
      .child(v_flex().id("fs-body").flex_1().min_h(0).overflow_y_scrollbar().p(16).gap(14)
          .child(v_flex().gap(6)
            .child(label("Space", this.space ? null : "pick one to start"))
            .child(h_flex().flex_wrap().gap(6)
              .children(this.spaces.map((s, i) => div().id(`fs-space-${i}`).h(24).px(10).flex().items_center().rounded(5).text_size(12)
                .bg(s.id === this.space ? t.selected : t.raised).text_color(s.id === this.space ? t.foreground : t.muted)
                .tooltip(s.folder || "This space has no folder.")
                .when(!this.busy, (e) => e.cursor_pointer().hover((x) => x.bg(t.hover)).on_click((_e, cx) => this.pick(cx, s)))
                .child(s.name || s.id)))
              .when(!this.spaces.length, (x) => x.child(div().text_size(12).text_color(t.dim).child("No spaces yet. Make a space first.")))))
          .when(Boolean(this.error), (e) => e.child(div().p(8).rounded(6).bg(alpha(t.blocked, 0.12)).text_size(12).text_color(t.blocked).child(this.error)))
          .when(Boolean(this.busy), (e) => e.child(div().text_size(12).text_color(t.working).child(`${this.busy}…`)))
          .when(Boolean(this.notRepo), (e) => e.child(h_flex().justify_end().child(button("fs-git-init", "Make this a git repo", (cx) => this.gitInit(cx), true))))
          .when(Boolean(this.workspace), (e) => e.child(div().p(8).rounded(6).bg(alpha(t.accent, 0.10)).text_size(11.5).text_color(t.accent)
            .child(`Workspace with ${this.childRepos.length} repos. A run can change several of them, each in its own worktree under worktrees/<ticket>/<repo>.`)))
          .when(Boolean(this.space) && !this.notRepo, (e) => e
            .child(v_flex().gap(8)
              .child(h_flex().gap(6).items_center()
                .child(div().text_size(12).font_semibold().child(`Runs in this ${where}`))
                .child(div().px(6).rounded(5).bg(t.raised).text_size(11).text_color(t.muted).child(String(this.runs.length))))
              .children(this.runs.map((r, i) => {
                const [state, color] = this.runState(r, t);
                return v_flex().id(`fs-run-${i}`).gap(8).p(10).rounded(8).bg(t.surface).border_1().border_color(t.border)
                  .child(h_flex().gap(8).items_center()
                    .child(v_flex().flex_1().min_w(0)
                      .child(div().font_semibold().truncate().child(r.title || r.ticket))
                      .child(div().text_size(11.5).text_color(t.dim).truncate().child(`${r.ticket} · ${branchText(r, "this branch")}`)))
                    .child(h_flex().flex_none().gap(4).items_center().text_size(11.5).text_color(color)
                      .when(Boolean(r.needsUser), (x) => x.child(ico("circle-dot", 12)))
                      .child(state)))
                  .child(h_flex().gap(8).justify_end().items_center()
                    .child(button(`fs-open-${i}`, "Open", () => { this.openPanel(r); this.close(); })));
              }))
              .when(!this.runs.length && !this.error, (x) => x.child(div().text_size(12).text_color(t.dim).child(`No forge run in this ${where} yet.`))))
            .when(this.drafts.length > 0, (x) => x.child(v_flex().gap(8)
              .child(h_flex().gap(6).items_center()
                .child(div().text_size(12).font_semibold().child("Drafts"))
                .child(div().px(6).rounded(5).bg(t.raised).text_size(11).text_color(t.muted).child(String(this.drafts.length))))
              .children(this.drafts.map((d, i) => v_flex().id(`fs-draft-${i}`).gap(8).p(10).rounded(8).bg(t.surface).border_1().border_color(t.border)
                .child(v_flex().min_w(0)
                  .child(div().font_semibold().truncate().child(d.title))
                  .child(div().text_size(11.5).text_color(t.dim).truncate().child(d.branch || "this branch")))
                .child(h_flex().gap(8).justify_end().items_center()
                  .when(this.bound === d.file, (y) => y.child(div().flex_1().text_size(11.5).text_color(t.done).child("Loaded")))
                  .child(button(`fs-draft-load-${i}`, "Load", (cx) => this.loadDraft(cx, d)))
                  .child(button(`fs-draft-del-${i}`, "Delete", (cx) => this.deleteDraft(cx, d))))))))
            .child(v_flex().gap(8).p(12).rounded(8).bg(t.surface).border_1().border_color(t.border)
              .child(h_flex().justify_between().items_center()
                .child(div().text_size(12).font_semibold().child("New run"))
                .child(div().text_size(11).text_color(t.dim).truncate().child(this.repo?.top ?? this.folder ?? "")))
              .child(label("Branch", this.workspace ? "required in a workspace" : "optional · empty: this branch"))
              .child(inputField(this.branchIn))
              .when(Boolean(this.workspace), (y) => y.child(label("Repos to add now")).child(repoSelect()))
              .child(label("What to build"))
              .child(areaField(this.goal))
              .child(label("References", "one per line"))
              .child(areaField(this.refs))
              .when(Boolean(blocked), (y) => y.child(div().p(8).rounded(6).bg(alpha(t.blocked, 0.10)).text_size(11.5).text_color(t.blocked).id("fs-start-why").child(blocked)))
              .child(h_flex().gap(12).items_center().pt(2)
                .child(h_flex().flex_none().gap(6).items_center()
                  .child(div().flex_none().text_size(11.5).font_semibold().text_color(t.muted).child("Explore"))
                  .child(chip("fs-explore-auto", "Auto", this.explore === "auto", "Agents ask and decide. The recap lists every decision they made.", (cx) => this.setExplore(cx, "auto")))
                  .child(chip("fs-explore-me", "With me", this.explore === "me", "You answer the questions in the run window.", (cx) => this.setExplore(cx, "me"))))
                .child(div().flex_1().min_w(0))
                .child(h_flex().flex_none().gap(8)
                  .child(button("fs-save-draft", "Save draft", (cx) => this.saveDraft(cx), false, Boolean(this.space && this.repo)))
                  .child(button("fs-start", "Start", (cx) => this.start(cx), true, canStart))))))
          .child(h_flex().id("fs-settings-toggle").gap(4).items_center().text_size(12).font_semibold().text_color(t.muted).cursor_pointer().hover((x) => x.text_color(t.foreground))
            .on_click((_e, cx) => { this.settingsOpen = !this.settingsOpen; cx.notify(); })
            .child(ico(this.settingsOpen ? "chevron-down" : "chevron-right", 12)).child("Settings"))
          .when(this.settingsOpen, (e) => e.child(this.settingsView(t))));
  }
}
