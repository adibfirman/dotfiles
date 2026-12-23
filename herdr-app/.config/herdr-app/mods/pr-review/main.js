// pr-review: vendor-agnostic PR Review board mod for herdr-app.
// props.part:
//   "daemon":     0px background controller in layouts/omarchy.json
//   "peek-bar":   header bar of the live agent terminal modal
//   "editor-bar": titlebar of the floating nvim prompt editor window
//   "board":      full 4-group PR Review board (default, opens as a tab)
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex, InputState, Scrollbar } from "gpui-base";
import { props, theme, exec, hc, appHome, checking, openOverlay, closeOverlay, shared, setShared, knownAgents, readTextFile, writeTextFile, window as hostWin } from "herdr";
import DaemonView, { SHARED_STATE, sendCommand } from "./daemon.js";
import { STEPS, COLUMNS, needsYou, groupCards, ago } from "./model.js";
import { normalizeConfig, safeBriefFilename, pathsOf, DEFAULT_STAGE_REVIEW, DEFAULT_STAGE_SUBMIT, DEFAULT_STAGE_PUBLISH, DEFAULT_FETCH_SLACK_BRIEF } from "./config.js";
import Prs from "./prs/main.js";
import { renderCardHeader, pillButton } from "./detail.js";
import { renderAddPrForm, renderEditThreadForm, renderSettingsPanel } from "./settings-ui.js";

const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();
const GROUP_META = {
  needsYou: { label: "NEEDS YOU", empty: "all clear" },
  inbox: { label: "INBOX", empty: "nothing new" },
  reviewing: { label: "REVIEWING", empty: "no review running" },
  waiting: { label: "WAITING", empty: "none" },
};

function openExternalUrl(url) {
  if (!/^https?:\/\//i.test(String(url ?? ""))) return;
  const cmd = hostWin()?.platform === "macos" ? "open" : "xdg-open";
  exec(cmd, [url]).catch(() => {});
}

function openAgentPeek(card) {
  if (!card?.terminal) return;
  const old = shared("pr-review.peek");
  if (old?.id) {
    try { closeOverlay(old.id); } catch {}
  }
  const id = openOverlay({
    kind: "dialog",
    modal: true,
    width: 0.78,
    height: 0.82,
    layout: {
      type: "column",
      background: "chrome",
      children: [
        { type: "block", size: { px: 36 }, content: { mod: "pr-review", props: { part: "peek-bar", cardId: card.id, title: `${card.repo} #${card.number} · ${card.title}`, step: card.step, terminal: card.terminal } } },
        { type: "block", size: { weight: 1 }, content: { terminal: card.terminal } },
      ],
    },
  });
  setShared("pr-review.peek", { id, cardId: card.id, terminal: card.terminal });
}

function closeAgentPeek() {
  const old = shared("pr-review.peek");
  if (old?.id) {
    try { closeOverlay(old.id); } catch {}
  }
  setShared("pr-review.peek", null);
}

function closeBriefEditor(killTerm = false) {
  const old = shared("pr-review.editor");
  if (killTerm && old?.terminal) {
    hc(["kill", old.terminal]).catch(() => {});
  }
  if (old?.id) {
    try { closeOverlay(old.id); } catch {}
  }
  setShared("pr-review.editor", null);
}

// Concise status line for sidebar cards (never overflows or truncates).
function cardSubLine(t, c) {
  if (c.step === STEPS.CLONING) return { icon: "spinner", color: t.working, text: "cloning…", spin: true };
  if (c.step === STEPS.REVIEWING) return { icon: "spinner", color: t.working, text: "reviewing…", spin: true };
  if (c.step === STEPS.DRAFT) {
    const label = c.draft?.stage === "publish"
      ? "draft · channel reply"
      : c.draft?.verdict
        ? `draft · ${c.draft.verdict.replace("_", " ")}`
        : "draft ready";
    return { icon: "circle-alert", color: t.accent, text: label, textColor: t.foreground };
  }
  if (c.step === STEPS.ASKS) return { icon: "circle-alert", color: t.working, text: c.question || "needs input" };
  if (c.step === STEPS.FAILED) return { icon: "circle-x", color: t.blocked, text: "failed" };
  if (c.step === STEPS.WAITING) {
    let icon = "message-square", color = t.muted, word = "reviewed", shortWord = "reviewed";
    if (c.verdict === "approve") { icon = "circle-check"; color = t.done; word = "approved"; shortWord = "approved"; }
    else if (c.verdict === "request_changes") { icon = "circle-x"; color = t.blocked; word = "changes requested"; shortWord = "changes"; }
    else if (c.verdict === "comment") { icon = "message-square"; color = t.muted; word = "commented"; shortWord = "commented"; }

    if (c.dismissed) {
      return { icon, color, text: `${shortWord} · dismissed`, textColor: t.foreground };
    }
    if ((c.newCommits ?? 0) > 0) {
      const n = c.newCommits;
      return { icon, color, text: `${n} new commit${n > 1 ? "s" : ""}`, textColor: t.foreground };
    }
    return { icon, color, text: word, textColor: t.muted };
  }
  return { icon: "git-pull-request", color: t.dim, text: c.title, textColor: t.muted };
}

export default class PrReview extends View {
  init(props0, cx) {
    this.own = props0 ?? props() ?? {};
    if (this.own.part === "daemon") {
      this.daemon = new DaemonView();
      this.daemon.init(this.own, cx);
      return;
    }
    if (this.own.part === "peek-bar" || this.own.part === "editor-bar") return;

    this.handle = cx.focus_handle();
    if (!checking()) this.handle.focus();
    this.selectedId = null;
    this.mode = "board";
    this.settingsTab = "general";
    this.formError = null;
    this.agents = [];
    this.draft = null;
    this.setInputs = null;
    this.localPaths = pathsOf(appHome());
    this.briefPreviews = {};
    this.editingTerminal = null;
    this.editorPolling = false;
    this.prEntity = null;
    this.prEntityFor = null;
    this.mountingFor = null;

    this.prIn = InputState.new({ placeholder: "https://github.com/owner/repo/pull/123" });
    this.threadIn = InputState.new({ placeholder: "https://workspace.slack.com/archives/..." });

    if (checking()) return;
    const initGroups = groupCards(this.state().cards);
    const first = COLUMNS.flatMap((k) => initGroups[k])[0] ?? null;
    if (first) {
      this.selectedId = first.id;
      this.mountPrEntity(cx, first);
    }
    cx.spawn(async (cx) => {
      this.agents = await knownAgents().catch(() => []);
      cx.notify();
    });
    cx.timer.every(1000, (cx) => this.pollEditor(cx));
  }

  close() {
    if (this.prEntity) {
      try { this.prEntity.release(); } catch {}
      this.prEntity = null;
      this.prEntityFor = null;
      this.mountingFor = null;
    }
  }

  state() {
    return shared(SHARED_STATE) ?? { cards: [], config: null, busy: null, error: null, lastFetchAt: null, lastCheckAt: null, fetchRunning: false, paths: null };
  }

  mountPrEntity(cx, card) {
    if (!card || checking()) return;
    if (this.prEntityFor === card.id && this.prEntity) return;
    if (this.prEntity) {
      try { this.prEntity.release(); } catch {}
    }
    this.prEntityFor = card.id;
    this.mountingFor = card.id;
    this.prEntity = cx.new(Prs, {
      pr: { repo: card.repoFull, number: card.number, url: card.url, title: card.title },
    });
  }

  scheduleMount(cx, card) {
    if (!card || checking()) return;
    if (this.prEntityFor === card.id || this.mountingFor === card.id) return;
    this.mountingFor = card.id;
    cx.spawn(async (cx) => {
      if (this.selectedId !== card.id) return;
      this.mountPrEntity(cx, card);
      cx.notify();
    });
  }

  selectCard(cx, card) {
    if (!card) return;
    this.selectedId = card.id;
    this.mode = "board";
    this.mountPrEntity(cx, card);
    cx.notify();
  }

  openSettings(cx) {
    const st = this.state();
    const cfg = st.config;
    if (!cfg) return;
    this.draft = normalizeConfig(cfg);
    this.formError = null;
    this.rebuildSettingsInputs();
    this.mode = "settings";
    cx.notify();
    this.loadBriefPreviews(cx);
  }

  loadBriefPreviews(cx) {
    const dir = this.localPaths?.briefsDir;
    const wf = this.draft?.workflow;
    if (!dir || !wf) return;
    const fallbacks = {
      [wf.reviewBrief]: DEFAULT_STAGE_REVIEW,
      [wf.submitBrief]: DEFAULT_STAGE_SUBMIT,
      [wf.publishBrief]: DEFAULT_STAGE_PUBLISH,
    };
    for (const s of this.draft.sources) {
      if (s.type === "agent-fetch" && s.brief && !fallbacks[s.brief]) {
        fallbacks[s.brief] = DEFAULT_FETCH_SLACK_BRIEF;
      }
    }
    const names = Object.keys(fallbacks);
    cx.spawn(async (cx) => {
      const loaded = {};
      await Promise.all(names.map(async (name) => {
        if (!name) return;
        const txt = await readTextFile(`${dir}/${name}`).catch(() => null);
        loaded[name] = txt ?? fallbacks[name] ?? "";
      }));
      if (this.mode !== "settings" || !this.draft) return;
      this.briefPreviews = { ...this.briefPreviews, ...loaded };
      cx.notify();
    });
  }

  pollEditor(cx) {
    const term = this.editingTerminal;
    if (!term || this.editorPolling) return;
    this.editorPolling = true;
    cx.spawn(async (cx) => {
      try {
        const res = await hc(["get", "--json", term]).catch(() => ({ code: 1, stdout: "" }));
        let live = false;
        if (res.code === 0 && res.stdout) {
          try { live = JSON.parse(res.stdout)?.state === "live"; } catch {}
        }
        if (!live && this.editingTerminal === term) {
          this.editingTerminal = null;
          setShared("pr-review.editor", null);
          if (this.mode === "settings") this.loadBriefPreviews(cx);
        }
      } finally {
        this.editorPolling = false;
      }
    });
  }

  openBriefEditor(cx, rawName, kind) {
    const name = safeBriefFilename(rawName, "");
    const dir = this.localPaths?.briefsDir;
    if (!name || !name.endsWith(".md") || !dir) return;
    const filePath = `${dir}/${name}`;
    const fallback = kind === "review" ? DEFAULT_STAGE_REVIEW
      : kind === "submit" ? DEFAULT_STAGE_SUBMIT
      : kind === "publish" ? DEFAULT_STAGE_PUBLISH
      : DEFAULT_FETCH_SLACK_BRIEF;

    cx.spawn(async (cx) => {
      const existing = await readTextFile(filePath).catch(() => null);
      if (existing === null) {
        await writeTextFile(filePath, fallback, null).catch(() => {});
      }
      closeBriefEditor(true);
      const slug = name.replace(/[^a-z0-9_-]/gi, "-").slice(0, 18);
      const r = await hc([
        "run", "--bg", "--json", "--no-parent",
        "--name", `edit-${slug}`, "--cwd", dir,
        "--", "/bin/zsh", "-lic", 'exec nvim "$1"', "_", filePath,
      ]).catch((e) => ({ code: 1, stderr: String(e?.message ?? e) }));
      if (r.code !== 0 || !r.stdout) {
        this.formError = (r.stderr || r.stdout || "Failed to launch nvim").trim().slice(0, 200);
        cx.notify();
        return;
      }
      let addr = "";
      try {
        const data = JSON.parse(r.stdout);
        addr = data.address || data.id || "";
      } catch {}
      if (!addr) {
        this.formError = "Failed to open nvim terminal";
        cx.notify();
        return;
      }
      this.formError = null;
      this.editingTerminal = addr;
      const id = openOverlay({
        kind: "window",
        key: "pr-review-editor",
        width: 0.78,
        height: 0.82,
        layout: {
          type: "column",
          background: "chrome",
          children: [
            { type: "block", size: { px: 34 }, content: { mod: "pr-review", props: { part: "editor-bar", title: name, terminal: addr } } },
            { type: "block", size: { weight: 1 }, content: { terminal: addr } },
          ],
        },
      });
      setShared("pr-review.editor", { id, terminal: addr, file: name });
      cx.notify();
    });
  }

  rebuildSettingsInputs() {
    const d = this.draft;
    const mk = (val, placeholder = "") => {
      const st = InputState.new({ placeholder });
      st.set_value(String(val ?? ""));
      return st;
    };
    this.setInputs = {
      agentCmd: mk(d.agent.command, "claude"),
      agentArgs: mk((d.agent.args ?? []).join(" "), "--setting-sources user"),
      maxParallel: mk(d.workflow?.maxParallel ?? 2, "2"),
      fetchMin: mk(d.intervals.fetchMinutes, "30"),
      checkMin: mk(d.intervals.checkMinutes, "3"),
      sources: d.sources.map((s) => (
        s.type === "github-search"
          ? { query: mk(s.query, "review-requested:@me is:open") }
          : {
              channels: mk((s.channels ?? []).join(", "), "#review-pr"),
              brief: mk(s.brief, "fetch-slack.md"),
              lookBackDays: mk(s.lookBackDays, "3"),
            }
      )),
    };
  }

  saveSettings(cx) {
    const d = this.draft;
    const inp = this.setInputs;
    const sources = d.sources.map((s, i) => (
      s.type === "github-search"
        ? { ...s, query: inp.sources[i].query.value().trim() }
        : {
            ...s,
            channels: inp.sources[i].channels.value().split(",").map((x) => x.trim()).filter(Boolean),
            brief: inp.sources[i].brief.value().trim() || "fetch-slack.md",
            lookBackDays: Number(inp.sources[i].lookBackDays.value()) || 3,
          }
    ));
    const workflow = {
      ...d.workflow,
      maxParallel: Number(inp.maxParallel.value()) || 2,
    };
    const next = {
      ...d,
      agent: {
        command: inp.agentCmd.value().trim() || "claude",
        args: inp.agentArgs.value().trim().split(/\s+/).filter(Boolean),
      },
      workflow,
      intervals: {
        ...d.intervals,
        fetchMinutes: Number(inp.fetchMin.value()) || 30,
        checkMinutes: Number(inp.checkMin.value()) || 3,
      },
      sources,
    };
    sendCommand("save-config", { config: next });
    this.mode = "board";
    cx.notify();
  }

  handleAction(cx, action, target) {
    if (action === "open-url") return openExternalUrl(target);
    if (action === "peek") return openAgentPeek(target);
    if (action === "start-review") return sendCommand("start-review", { id: target.id });
    if (action === "approve-draft") {
      if (shared("pr-review.peek")?.cardId === target.id) closeAgentPeek();
      return sendCommand("approve-draft", { id: target.id });
    }
    if (action === "cancel-review") {
      if (shared("pr-review.peek")?.cardId === target.id) closeAgentPeek();
      return sendCommand("cancel-review", { id: target.id });
    }
    if (action === "mark-seen") return sendCommand("mark-seen", { id: target.id });
    if (action === "drop") {
      if (shared("pr-review.peek")?.cardId === target.id) closeAgentPeek();
      sendCommand("drop", { id: target.id });
      if (this.selectedId === target.id) {
        this.selectedId = null;
        if (this.prEntity) {
          try { this.prEntity.release(); } catch {}
          this.prEntity = null;
          this.prEntityFor = null;
          this.mountingFor = null;
        }
      }
      cx.notify();
      return;
    }
    if (action === "edit-thread") {
      this.threadIn.set_value(target.threadUrl || "");
      this.mode = "edit-thread";
      cx.notify();
    }
  }

  closeSelf() {
    if (this.own?.overlay) closeOverlay(this.own.overlay);
  }

  renderPeekBar(t) {
    const p = this.own;
    return h_flex().id("pr-peek-bar").size_full().px(12).gap(10).items_center().bg(t.chrome).border_b(1).border_color(t.border)
      .child(ico("terminal", 14))
      .child(div().flex_1().min_w(0).truncate().text_size(12.5).font_semibold().text_color(t.foreground).child(p.title || "Agent"))
      .when(p.step === STEPS.DRAFT, (e) => e.child(pillButton(t, "peek-approve-draft", "Approve & Post", () => {
        sendCommand("approve-draft", { id: p.cardId });
        closeAgentPeek();
      }, "primary")))
      .when(p.step === STEPS.ASKS, (e) => e.child(pillButton(t, "peek-answered", "Mark answered", () => {
        sendCommand("answered", { id: p.cardId });
        closeAgentPeek();
      }, "primary")))
      .child(pillButton(t, "peek-close", "Close", closeAgentPeek));
  }

  renderEditorBar(t) {
    const p = this.own;
    return h_flex().id("pr-editor-bar").size_full().px(12).gap(10).items_center().bg(t.chrome).border_b(1).border_color(t.border)
      .child(ico("terminal", 14))
      .child(div().flex_1().min_w(0).truncate().text_size(12.5).font_semibold().text_color(t.foreground).child(`nvim · ${p.title || "brief.md"}`))
      .child(div().text_size(11).text_color(t.dim).child(":wq to save & close"))
      .child(pillButton(t, "editor-close", "Close", () => closeBriefEditor(true)).on_mouse_down((_e, cx) => cx.stop_propagation()));
  }

  renderSidebar(t, cx, groups, selected) {
    const listContent = v_flex().w_full().min_w(0).pl(8).pr(16).py(10).gap(14)
      .children(COLUMNS.map((col) => {
        const list = groups[col];
        const meta = GROUP_META[col];
        return v_flex().id(`grp-${col}`).w_full().gap(2)
          .child(h_flex().px(6).py(3).gap(6).items_center().text_size(11).font_semibold()
            .text_color(col === "needsYou" && list.length > 0 ? t.blocked : t.dim)
            .child(`${meta.label} · ${list.length}`))
          .when(list.length === 0, (e) => e.child(div().px(16).py(2).text_size(11.5).text_color(t.dim).child(meta.empty)))
          .children(list.map((c) => {
            const on = selected?.id === c.id && this.mode === "board";
            const sub = cardSubLine(t, c);
            return v_flex().id(`card-${c.owner}-${c.repo}-${c.number}`).w_full().px(8).py(6).gap(2)
              .border_l(3).border_color(on ? t.accent : "#00000000")
              .bg(on ? t.selected : "#00000000")
              .cursor_pointer().hover((s) => s.bg(on ? t.selected : t.hover))
              .on_click((_e, cx) => this.selectCard(cx, c))
              .child(h_flex().w_full().gap(6).items_center().min_w(0)
                .when(needsYou(c), (e) => e.child(div().size(7).rounded_full().flex_none().bg(t.blocked)))
                .child(div().flex_1().min_w(0).truncate().text_size(12.5).font_semibold().text_color(t.foreground).child(`${c.repo} #${c.number}`))
                .child(div().flex_none().text_size(11).text_color(t.dim).child(ago(c.reviewedAt || c.mentionedAt || c.changedAt))))
              .child(h_flex().w_full().pl(needsYou(c) ? 13 : 2).gap(6).items_center().min_w(0)
                .child(div().flex_none().text_color(sub.color).child(ico(sub.icon, 12).when(Boolean(sub.spin), (el) => el.spin(900))))
                .child(div().flex_1().min_w(0).truncate().text_size(11.5).text_color(sub.textColor || sub.color).child(sub.text)));
          }));
      }));

    return div().id("pr-sidebar").w(340).h_full().min_h(0).flex_none().relative().border_r(1).border_color(t.border).bg(t.chrome).overflow_hidden()
      .child(div().id("pr-list-scroll").size_full().overflow_y_scroll().child(listContent))
      .child(Scrollbar.vertical("pr-list-scroll").mode("always").absolute().inset_0());
  }

  render(cx) {
    if (this.own.part === "daemon") return this.daemon.render(cx);
    const t = theme();
    if (this.own.part === "peek-bar") return this.renderPeekBar(t);
    if (this.own.part === "editor-bar") return this.renderEditorBar(t);

    const st = this.state();
    const groups = groupCards(st.cards);
    const ordered = COLUMNS.flatMap((k) => groups[k]);
    let selected = ordered.find((c) => c.id === this.selectedId) ?? ordered[0] ?? null;
    if (selected) {
      this.selectedId = selected.id;
      this.scheduleMount(cx, selected);
    }

    const headerBtn = (id, label, onClick, active = false) => div().id(id).h(26).px(9).flex().flex_none().items_center().gap(5)
      .border_1().border_color(active ? t.accent : t.border).bg(active ? t.selected : t.raised)
      .text_size(11.5).text_color(active ? t.foreground : t.muted)
      .cursor_pointer().hover((s) => s.bg(t.hover).text_color(t.foreground)).on_click(onClick).child(label);

    const sidebar = this.renderSidebar(t, cx, groups, selected);

    let right;
    if (this.mode === "add") {
      right = renderAddPrForm({
        t, prIn: this.prIn, threadIn: this.threadIn, error: this.formError, busy: false,
        onSubmit: (_e, cx) => {
          const prUrl = this.prIn.value().trim();
          if (!prUrl) { this.formError = "Paste a GitHub PR URL."; cx.notify(); return; }
          this.formError = null;
          sendCommand("add-pr", { prUrl, threadUrl: this.threadIn.value().trim() });
          this.mode = "board";
          cx.notify();
        },
        onCancel: (_e, cx) => { this.mode = "board"; cx.notify(); },
      });
    } else if (this.mode === "edit-thread" && selected) {
      right = renderEditThreadForm({
        t, card: selected, threadIn: this.threadIn,
        onSubmit: (_e, cx) => { sendCommand("edit-thread", { id: selected.id, threadUrl: this.threadIn.value().trim() }); this.mode = "board"; cx.notify(); },
        onCancel: (_e, cx) => { this.mode = "board"; cx.notify(); },
      });
    } else if (this.mode === "settings" && this.draft && this.setInputs) {
      right = renderSettingsPanel({
        t, tab: this.settingsTab, draft: this.draft, agents: this.agents, paths: this.localPaths,
        inputs: this.setInputs, briefPreviews: this.briefPreviews, error: this.formError,
        onSwitchTab: (tab, clickCx) => { this.settingsTab = tab; if (tab === "workflow") this.loadBriefPreviews(clickCx); clickCx.notify(); },
        onToggleSource: (i, clickCx) => { this.draft.sources[i].enabled = !this.draft.sources[i].enabled; clickCx.notify(); },
        onAddAgentSource: (clickCx) => {
          const n = this.draft.sources.length + 1;
          this.draft.sources.push({ id: `chat-${n}`, type: "agent-fetch", label: `Chat ${n}`, enabled: true, channels: ["#review"], lookBackDays: 3, brief: `fetch-chat-${n}.md` });
          this.rebuildSettingsInputs();
          clickCx.notify();
        },
        onRemoveSource: (i, clickCx) => {
          this.draft.sources.splice(i, 1);
          this.rebuildSettingsInputs();
          clickCx.notify();
        },
        onPickAgent: (cmd, clickCx) => { this.draft.agent.command = cmd; this.setInputs.agentCmd.set_value(cmd); clickCx.notify(); },
        onToggleInterval: (k, clickCx) => { this.draft.intervals[k] = !this.draft.intervals[k]; clickCx.notify(); },
        onToggleNotify: (k, clickCx) => { this.draft.notifications[k] = !this.draft.notifications[k]; clickCx.notify(); },
        onSetWorkflow: (k, v, clickCx) => { this.draft.workflow[k] = v; clickCx.notify(); },
        onEditBrief: (clickCx, name, kind) => this.openBriefEditor(clickCx, name, kind),
        onSave: (_e, cx) => this.saveSettings(cx),
        onCancel: (_e, cx) => { this.mode = "board"; cx.notify(); },
      });
    } else if (!selected) {
      right = v_flex().flex_1().min_w(0).h_full().items_center().justify_center().gap(8).p(24).bg(t.background)
        .child(div().text_size(14).text_color(t.muted).child("Select a pull request"))
        .child(div().text_size(12).text_color(t.dim).child("Pick a card on the left, fetch from your sources, or add a PR URL."));
    } else {
      right = v_flex().flex_1().min_w(0).h_full().min_h(0).overflow_hidden().bg(t.background)
        .child(renderCardHeader({ t, card: selected, onAction: (act, target) => this.handleAction(cx, act, target), onOpenUrl: openExternalUrl }))
        .child(div().id("pr-shared-panel").flex_1().min_h(0).w_full().overflow_hidden().when(Boolean(this.prEntity), (e) => e.child(this.prEntity)));
    }

    const isOverlay = Boolean(this.own?.overlay);

    return v_flex().id("pr-review-board").size_full().overflow_hidden().when(isOverlay, (e) => e.border_2().border_color(t.accent)).bg(t.background).text_color(t.foreground)
      .track_focus(this.handle)
      .on_key_down((e, cx) => {
        if (e.key === "escape") {
          if (this.mode !== "board") { this.mode = "board"; cx.notify(); }
          else if (isOverlay) this.closeSelf();
          return;
        }
        if (this.mode !== "board" || !ordered.length) return;
        const idx = ordered.findIndex((c) => c.id === selected?.id);
        if (e.key === "down" || e.key === "j") {
          const next = ordered[Math.min(ordered.length - 1, Math.max(0, idx) + 1)];
          if (next) this.selectCard(cx, next);
        } else if (e.key === "up" || e.key === "k") {
          const prev = ordered[Math.max(0, idx - 1)];
          if (prev) this.selectCard(cx, prev);
        }
      })
      .child(h_flex().h(40).w_full().flex_none().px(12).gap(8).items_center().border_b(1).border_color(t.border).bg(t.chrome)
        .child(ico("git-pull-request", 15))
        .child(div().text_size(13).font_semibold().child("PR Review"))
        .when(Boolean(st.busy || st.fetchRunning), (e) => e.child(div().text_size(11.5).text_color(t.working).child(st.busy || "Fetching sources…")))
        .child(div().flex_1())
        .child(headerBtn("btn-fetch", st.lastFetchAt ? `Fetch (${ago(st.lastFetchAt)})` : "Fetch", () => sendCommand("fetch")))
        .child(headerBtn("btn-check", st.lastCheckAt ? `Check (${ago(st.lastCheckAt)})` : "Check", () => sendCommand("check")))
        .child(headerBtn("btn-add", "+ Add PR", (_e, cx) => { this.prIn.set_value(""); this.threadIn.set_value(""); this.formError = null; this.mode = "add"; cx.notify(); }, this.mode === "add"))
        .child(headerBtn("btn-settings", "Settings", (_e, cx) => this.openSettings(cx), this.mode === "settings"))
        .when(isOverlay, (e) => e.child(headerBtn("btn-close", "Esc", () => this.closeSelf()))))
      .when(Boolean(st.error), (e) => e.child(h_flex().w_full().flex_none().px(12).py(6).bg(t.surface).border_b(1).border_color(t.blocked)
        .child(div().flex_1().text_size(11.5).text_color(t.blocked).child(st.error))))
      .child(h_flex().flex_1().min_h(0).w_full().items_stretch().overflow_hidden().child(sidebar).child(right));
  }
}
