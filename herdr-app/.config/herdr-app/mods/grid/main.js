// grid: opens the tab of the grid of a herdr-app space. The grid is one chat that looks after every forge run of the space.
// The row "Open Grid" of the + menu (omarchy-new-menu) and the row of a live grid in the agents list (omarchy-agents)
// open it: tab.new { mod: "grid", props: { space } }.
// The tab shows only the chat. A mod cannot draw a terminal, so the chat comes in as a pane of this tab, and then this view
// closes itself. A grid that has its own tab already is shown there. With no live grid, this view is the "Start a chat"
// panel (`forge grid --space <id>`).
// A close of the tab keeps the grid alive: omarchy-close parks a terminal with the label forge=.../chat.
import { View, div } from "gpui-kit";
import { v_flex, h_flex, TextareaState, Textarea } from "gpui-base";
import { props, theme, spaces, panes, focused, exec, home, run, notify, readTextFile, checking } from "herdr";
import { chatPlace, startCwd, startArgs } from "./model.js";
// A copy of ../forge-window/chat.js: Herdr loads no file outside the mod folder. Edit the source, then copy (test/model.test.mjs).
import { chatAgentOptions, keptParams } from "./chat.js";

const READ_MS = 4000;
const CONFIRM_MS = 8000;

const said = (r) => String(r.stderr || r.stdout || "").trim().slice(0, 300);

function forge(args, timeout = 30_000) {
  return exec(`${home()}/.local/bin/forge`, args, { cwd: home(), timeout })
    .catch((e) => ({ code: 1, stdout: "", stderr: String(e?.message ?? e) }));
}

async function forgeJson(args) {
  const r = await forge(args);
  if (r.code !== 0) return { error: said(r) || `forge ${args[0]} failed` };
  try {
    return { data: JSON.parse(r.stdout) };
  } catch {
    return { error: `forge ${args[0]} printed no JSON` };
  }
}

export default class Grid extends View {
  init(given, cx) {
    this.space = String((given ?? props())?.space ?? "");
    Object.assign(this, {
      state: null, // `forge grid --json`, or null before the first read
      reading: false,
      busy: "", // "start" or "handoff" while that command runs
      error: null, // the error of the last read
      failed: "", // the error of the last button, or of the chat that did not come in
      confirm: false, // the Handoff button waits for its second click
      agents: [], defaultAgent: "", agent: "", agentTouched: false, paramsFor: null,
    });
    this.form = TextareaState.new({ placeholder: "--model <name> --effort <level>", rows: 1 });
    this.form.set_auto_grow(1, 3);
    this.form.on("submit", (_e, cx) => this.start(cx));
    if (checking() || !this.space) return;
    this.loadAgents(cx);
    this.read(cx);
    cx.timer.every(READ_MS, (cx) => { if (this.shown()) this.read(cx); });
  }

  // ---------------------------------------------------------------- where this tab is

  info() {
    return spaces().find((s) => s.id === this.space) ?? null;
  }

  // The pane of this view.
  me() {
    const tabs = this.info()?.tabs ?? [];
    return panes().find((p) => p.mod === "grid" && tabs.some((tb) => tb.id === p.tab)) ?? null;
  }

  shown() {
    const me = this.me();
    return Boolean(me) && focused()?.tab === me.tab;
  }

  place() {
    return chatPlace(this.state?.terminal, panes(), this.me()?.tab);
  }

  // ---------------------------------------------------------------- data

  read(cx) {
    if (this.reading) return;
    this.reading = true;
    cx.spawn(async (cx) => {
      const { data, error } = await forgeJson(["grid", "--space", this.space, "--json"]);
      const before = JSON.stringify([this.state, this.error]);
      if (data) this.state = data;
      this.error = error ?? null;
      await this.loadParams();
      if (JSON.stringify([this.state, this.error]) !== before) cx.notify();
      await this.showChat(cx);
      this.reading = false;
    });
  }

  // The panel first shows the agent and the parameters that the grid keeps. Text that you typed stays.
  async loadParams() {
    const st = this.state;
    const slot = `${st?.agent}:${st?.session}`;
    if (!st || st.terminal || slot === this.paramsFor) return;
    this.paramsFor = slot;
    const kept = keptParams(await readTextFile(st.chat).catch(() => null));
    if (kept && !this.form.value()) this.form.set_value(kept);
    if (!this.agentTouched) this.agent = st.agent ?? "";
  }

  loadAgents(cx) {
    cx.spawn(async (cx) => {
      const { data } = await forgeJson(["settings", "--json"]);
      if (!data) return; // the start still works with the default agent
      if (Array.isArray(data.agents)) this.agents = data.agents;
      this.defaultAgent = String(data.agentsFile?.roles?.chat || data.agentsFile?.default || "").trim();
      cx.notify();
    });
  }

  // ---------------------------------------------------------------- actions

  // Shows the live chat in place of this view. terminal.keep splits the focused pane, so this runs only while you look at
  // the tab, and it focuses this view first.
  async showChat(cx) {
    const place = this.place();
    if (place === "none" || !this.shown()) return;
    const pane = this.me().pane;
    const terminal = this.state.terminal;
    try {
      if (place === "elsewhere") run("pane.focus", { terminal });
      if (place === "parked") {
        run("pane.focus", { pane });
        run("terminal.keep", { terminal, place: "right" });
        for (let i = 0; i < 30 && this.place() !== "here"; i++) await cx.sleep(100);
        if (this.place() !== "here") throw new Error("The chat did not come into this tab.");
      }
      run("pane.close", { pane });
    } catch (e) {
      this.failed = String(e?.message ?? e);
      cx.notify();
    }
  }

  start(cx) {
    if (this.busy || !this.state || this.state.terminal) return;
    const args = startArgs(this.space, {
      cwd: startCwd(this.info(), panes()), agent: this.agent, session: this.state.session, text: this.form.value(),
    });
    this.command(cx, "start", args, 60_000);
  }

  // The first click asks, and the second one runs `forge handoff`. It saves the session, so the next chat can use another agent.
  handoff(cx) {
    if (this.busy) return;
    if (!this.confirm) {
      this.confirm = true;
      cx.timer.after(CONFIRM_MS, (cx) => { this.confirm = false; cx.notify(); });
      cx.notify();
      return;
    }
    this.confirm = false;
    this.agentTouched = false;
    this.command(cx, "handoff", ["handoff", "--space", this.space], 300_000);
  }

  // Runs one forge command for a button, then reads the grid again.
  command(cx, name, args, timeout) {
    this.busy = name;
    this.failed = "";
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await forge(args, timeout);
      this.busy = "";
      if (r.code !== 0) this.failed = said(r) || `The ${name} failed.`;
      else if (name === "handoff") notify({ title: "Grid: handoff saved", body: said(r), level: "success" });
      cx.notify();
      this.read(cx);
    });
  }

  // ---------------------------------------------------------------- view

  render() {
    const t = theme();
    const name = this.info()?.name;
    const box = v_flex().id("grid").size_full().min_h(0).items_center().justify_center().gap(14).px(24)
      .bg(t.background).text_color(t.foreground).text_size(12.5);
    const problem = this.failed || this.error;
    const failed = (e) => e.when(Boolean(problem), (x) => x.child(div().w_full().max_w(460).text_size(11).text_color(t.blocked).text_center().child(problem)));
    if (!this.state || this.state.terminal) return failed(box.child(div().text_color(t.dim).child("Opening the grid…")));
    const session = this.state.session;
    const options = session || !this.agents.length ? [] : chatAgentOptions(this.agents, this.defaultAgent, this.agent);
    const busy = Boolean(this.busy);
    return failed(box
      .child(v_flex().items_center().gap(4)
        .child(div().text_size(14).font_semibold().child(name ? `Grid · ${name}` : "Grid"))
        .child(div().text_size(11.5).text_color(t.dim).text_center().child("One chat with every forge run of this space as context.")))
      .when(options.length > 0, (e) => e.child(h_flex().gap(6).items_center().justify_center()
        .child(div().text_size(11).text_color(t.dim).child("Agent"))
        .children(options.map((o) => this.pill(t, o)))))
      .when(Boolean(session), (e) => e.child(h_flex().gap(8).items_center().justify_center()
        .child(div().text_size(11.5).text_color(t.muted).child(`Resume ${this.state.agent || "saved"} session`))
        .child(this.handoffButton(t))))
      .child(h_flex().w_full().max_w(460).gap(8).items_center()
        .child(div().id("grid-params").flex_1().min_w(0).px(10).py(6).border_1().border_color(t.input).bg(t.background)
          .child(Textarea.new(this.form).text_size(12)))
        .child(div().id("grid-start").h(32).px(16).flex().flex_none().items_center().bg(t.solid).text_color(t.solid_foreground)
          .when(busy, (e) => e.opacity(0.5))
          .when(!busy, (e) => e.cursor_pointer().hover((s) => s.opacity(0.9)).on_click((_e, cx) => this.start(cx)))
          .child(this.busy === "start" ? "Starting…" : "Start a chat")))
      .child(div().text_size(11).text_color(t.dim).child("agent parameters · kept for the next start")));
  }

  pill(t, o) {
    const on = o.value === this.agent || (o.value === "" && this.agent === this.defaultAgent);
    return div().id(`grid-agent-${o.value || "default"}`).h(24).px(10).flex().flex_none().items_center().border_1().text_size(11.5).cursor_pointer()
      .border_color(on ? t.accent : t.border).bg(on ? t.raised : t.background).text_color(on ? t.foreground : t.muted)
      .on_click((_e, cx) => { this.agentTouched = true; this.agent = o.value; cx.notify(); })
      .child(o.label);
  }

  handoffButton(t) {
    const color = this.confirm ? t.blocked : t.muted;
    return div().id("grid-handoff").h(24).px(9).flex().flex_none().items_center().border_1().border_color(this.confirm ? t.blocked : t.border).bg(t.raised)
      .text_size(11.5).text_color(color).cursor_pointer().hover((s) => s.bg(t.hover))
      .tooltip("Save this session, so the next chat can use another agent")
      .on_click((_e, cx) => this.handoff(cx))
      .child(this.busy === "handoff" ? "Handing off…" : this.confirm ? "Confirm handoff?" : "Handoff");
  }
}
