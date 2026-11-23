// forge-window: the parts of a forge run window.
//   part "bar":   the title bar: run title, the cycle (and why a later cycle exists) and its step, the Coordinator | Chat switch
//                 (only while a coordinator runs), close.
//   part "tabs":  the Graph | Pull request tabs above the right side. A click writes shared "forge.window".tab;
//                 the sidebar (forge-runs) then reopens the window with that tab's mod on the right.
//   part "agent": the left side when it has no live terminal to show (no coordinator runs, or the Chat view
//                 has no chat yet): a centered "Start a chat" button (`forge chat --open`). The sidebar then
//                 shows the chat's terminal here.
// Both parts show a coordinator's "blocked: <role> needs <tool>: <command>" (forge status → needs) with what fixes
// it: "Lift for this repo" when the deny floor blocks it, "Remove this repo's deny" when the repo's own SOURCES.md
// does, and "Restart coordinator". Agents run in bypass mode, so any other block is the environment.
// The left side's view lives in shared "forge.window".view ("coord" or "chat"); the sidebar (forge-runs) reopens
// the window when it changes. The window does not move: every part stops presses (a press that reaches a window
// drags it).
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { props, theme, closeOverlay, exec, home, shared, setShared, notify, terminals, focused } from "herdr";
import { cycleNote, cycleStep } from "./cycle.js";
import { pickSelected, nextLast, commandOf, COMMAND_KEY } from "./spaces-bar.js";

// A Lucide icon from omarchy-chrome/; it takes the text color of its parent.
const ico = (name, size) => svg(`mods/omarchy-chrome/${name}.svg`).size(size).flex_none();

const forgeBin = () => `${home()}/.local/bin/forge`;
const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);

// Change the left side's view: the sidebar sees it on its next render and reopens the window in place.
function setView(view) {
  const win = shared("forge.window");
  if (win && win.view !== view) setShared("forge.window", { ...win, view });
}

// Change the right side's tab ("graph" or "pr"): the sidebar reopens the window with that tab's mod.
function setTab(tab) {
  const win = shared("forge.window");
  if (win && win.tab !== tab) setShared("forge.window", { ...win, tab });
}

// The repo or workspace root of a run folder (<main>/.forge/tickets/<ticket>), for forge config --main.
const mainOf = (run) => String(run ?? "").replace(/\/\.forge\/tickets\/[^/]+\/?$/, "");

export default class ForgeWindow extends View {
  init(_p, cx) {
    this.chat = null; // null | "opening" | "error: …"
    this.needs = null; // forge status → needs: a coordinator blocked on a tool
    this.fix = null; // null | "working" | {ok, text}: the last Allow / Restart result
    this.cycle = null; // forge status → { n, source, text }: the current cycle, and why a later cycle exists
    const p0 = props() ?? {};
    // The Spaces bar: a click on a bar button moves focus to the bar, so remember the last focused tree terminal here.
    if (p0.part === "spacesbar") {
      cx.timer.every(400, (cx) => { this.last = nextLast({ addrs: p0.addrs ?? [], focus: focused()?.terminal ?? null, last: this.last ?? null }); });
      return;
    }
    if (!p0.run || p0.part === "tabs") return;
    this.loadNeeds(cx);
    cx.timer.every(5000, (cx) => this.loadNeeds(cx));
  }

  loadNeeds(cx) {
    const p = props() ?? {};
    if (this.loading) return;
    this.loading = true;
    cx.spawn(async (cx) => {
      try {
        const r = await exec(forgeBin(), ["status", "--run", p.run], { timeout: 20_000 }).catch(() => null);
        if (r?.code !== 0) return;
        const st = JSON.parse(r.stdout);
        const nd = st.needs ?? null;
        const coord = st.coordinator?.terminal ?? null;
        const note = cycleNote(st);
        const cycle = st.cycle ? { n: st.cycle, source: note?.source ?? null, text: note?.text ?? "", step: cycleStep(st) } : null;
        if (JSON.stringify(nd) !== JSON.stringify(this.needs) || coord !== this.coordTerm || JSON.stringify(cycle) !== JSON.stringify(this.cycle)) {
          this.needs = nd;
          this.coordTerm = coord;
          this.cycle = cycle;
          cx.notify();
        }
      } finally {
        this.loading = false;
      }
    });
  }

  // Lift the floor rule (or remove the repo's own deny) for the blocked command, then start the coordinator again;
  // or only restart.
  unblock(cx, how) {
    const p = props() ?? {};
    const nd = this.needs;
    if (this.fix === "working" || !p.run) return;
    this.fix = "working";
    cx.notify();
    cx.spawn(async (cx) => {
      const run = async (args) => exec(forgeBin(), args, { timeout: 60_000 }).catch((e) => ({ code: 1, stderr: String(e) }));
      const said = (r) => (r.stderr || r.stdout || "").trim().split("\n").pop()?.slice(0, 200) ?? "";
      let done = null;
      if (how !== "restart" && nd?.prefix) {
        // The phase whose agent is blocked (a lift in another phase does nothing for it).
        const own = /^Bash\((.*?):\*\)$/.exec(nd.deniedBy ?? "")?.[1] ?? nd.deniedBy;
        // key: "tools" for an MCP tool or a tool rule, "bash" for a command (a needs object from an older CLI has none).
        const args = how === "undeny" ? ["config", "undeny", nd.phase ?? "exec", own] : ["config", "force", nd.phase ?? "exec", nd.key ?? "bash", nd.prefix];
        const r = await run([...args, "--main", mainOf(p.run)]);
        if (r.code !== 0) done = { ok: false, text: `Could not allow ${nd.prefix}: ${said(r)}` };
      }
      if (!done) {
        const c = await run(["coord", "--run", p.run]);
        done = c.code === 0
          ? { ok: true, text: how === "restart" ? "Coordinator restarted." : `Allowed ${nd?.prefix} for this repo; coordinator restarted.` }
          : { ok: false, text: `Restart failed: ${said(c)}` };
      }
      this.fix = done;
      // The strip goes away once the new coordinator starts, so the result is a toast too.
      notify({ title: done.ok ? "Forge: unblocked" : "Forge: still blocked", body: done.text, level: done.ok ? "success" : "error" });
      cx.notify();
      this.loadNeeds(cx);
    });
  }

  // The red strip: what blocks the run, and the buttons that fix it. compact: one line, for the bar.
  needsStrip(t, compact) {
    const nd = this.needs;
    const working = this.fix === "working";
    const btn = (id, label, how, primary) => div().id(id).h(compact ? 24 : 26).px(10).flex().flex_none().items_center().rounded(6).text_size(11.5)
      .bg(primary ? t.blocked : t.raised).text_color(primary ? t.background : t.foreground)
      .when(!working, (e) => e.cursor_pointer().hover((s) => s.opacity(0.85)).on_click((_e, cx) => { cx.stop_propagation(); this.unblock(cx, how); }))
      .child(label);
    const floor = nd.floor ?? "env";
    const allow = floor === "lift" ? btn("fw-lift", `Lift "${nd.prefix}" for this repo`, "lift", true)
      : floor === "project" ? btn("fw-undeny", "Remove this repo's deny", "undeny", true)
      : floor === "never" ? div().flex_none().text_size(11).text_color(t.dim).tooltip("The deny floor never lifts this command.").child("never allowed")
      : div().flex_none().text_size(11).text_color(t.dim).tooltip("No rule denies it: a program is missing, a login ran out, or the agent needs an answer. Fix that (forge doctor), then restart.").child("fix it, then restart");
    const what = `blocked: ${nd.role ?? "an agent"} needs ${nd.tool ?? "a tool"}${nd.command ? `: ${nd.command}` : ""}`;
    const result = this.fix && this.fix !== "working" ? this.fix : null;
    const row = h_flex().id(compact ? "fw-needs-bar" : "fw-needs").gap(8).items_center().min_w(0)
      .child(div().flex_none().flex().items_center().text_color(t.blocked).child(ico("circle-alert", 13)))
      .child(div().flex_1().min_w(0).truncate().text_size(11.5).text_color(t.blocked).tooltip(nd.text ?? what).child(working ? "Working…" : compact && result && !result.ok ? result.text : what))
      .child(allow)
      .child(btn(compact ? "fw-restart-bar" : "fw-restart", "Restart coordinator", "restart", false));
    if (compact) return row;
    return v_flex().flex_none().gap(4).px(12).py(8).bg(alpha(t.blocked, 0.12)).border_b(1).border_color(alpha(t.blocked, 0.4))
      .child(row)
      .when(Boolean(result), (e) => e.child(div().text_size(11).text_color(result.ok ? t.done : t.blocked).child(result.text)));
  }

  // Start (or reuse) the run chat in its own terminal, and switch the left side to it.
  openChat(cx) {
    const p = props() ?? {};
    if (this.chat === "opening" || !p.run) return;
    this.chat = "opening";
    cx.notify();
    cx.spawn(async (cx) => {
      const r = await exec(forgeBin(), ["chat", "--open", "--run", p.run], { timeout: 60_000 }).catch((e) => ({ code: 1, stderr: String(e) }));
      this.chat = r.code === 0 ? null : `error: ${(r.stderr || r.stdout || "").trim().slice(0, 200)}`;
      if (r.code === 0) setView("chat");
      cx.notify();
    });
  }

  render() {
    const t = theme();
    const p = props() ?? {};
    if (p.part === "tabs") {
      const win = shared("forge.window");
      const tab = win?.run === p.run && (win?.tab === "pr" || win?.tab === "refs" || win?.tab === "spaces") ? win.tab : "graph";
      // A Push or Create PR (shared "prs.busy") or an Add reference (shared "refs.busy") locks the switch: a switch
      // would close it mid-way. Only a busy job of this run counts.
      const busy = [shared("prs.busy"), shared("refs.busy")].find((x) => x?.run === p.run);
      const locked = busy ? busy.label : null;
      const item = (id, label, v) => {
        const on = tab === v;
        const open = !on && !locked;
        return div().id(id).h_full().px(12).flex().items_center().text_size(12.5).border_b(2)
          .border_color(on ? t.accent : t.chrome).text_color(on ? t.foreground : locked ? t.dim : t.muted)
          .when(on, (e) => e.font_semibold())
          .when(!on && Boolean(locked), (e) => e.tooltip(`Wait: ${locked} is running`))
          .when(open, (e) => e.cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click((_e, cx) => { setTab(v); cx.notify(); }))
          .child(label);
      };
      return h_flex().id("fw-tabs").size_full().px(2).gap(2).items_center().bg(t.chrome)
        .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
        .child(item("fw-tab-graph", "Graph", "graph"))
        .child(item("fw-tab-pr", "Pull request", "pr"))
        .child(item("fw-tab-refs", "References", "refs"))
        .child(item("fw-tab-spaces", "Spaces", "spaces"));
    }
    // The Spaces bar: New, Split right, Split down, Close for the selected Spaces terminal, and one chip per folder
    // when the run has more than one. A click writes a command under COMMAND_KEY; forge-runs runs it.
    if (p.part === "spacesbar") {
      const addrs = p.addrs ?? [];
      const none = addrs.length === 0;
      const send = (action) => setShared(COMMAND_KEY, commandOf({
        run: p.run, folder: p.folder, action,
        selected: pickSelected({ addrs, focus: focused()?.terminal ?? null, last: this.last ?? null }),
        at: Date.now(),
      }));
      const folders = p.folders ?? [];
      const bbtn = (id, label, action, tip, needsTerminal) => {
        const off = needsTerminal && none;
        return div().id(id).h(24).px(10).flex().flex_none().items_center().rounded(6).text_size(11.5)
          .bg(t.raised).text_color(off ? t.dim : t.foreground).tooltip(off ? "No terminal yet" : tip)
          .when(!off, (e) => e.cursor_pointer().hover((s) => s.opacity(0.85)).on_click((_e, cx) => { cx.stop_propagation(); send(action); }))
          .child(label);
      };
      return h_flex().id("fw-spaces-bar").h_full().px(8).gap(6).items_center().bg(t.chrome)
        .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
        .when(folders.length > 1, (e) => e.children(folders.map((f, i) => {
          const on = f === p.folder;
          return div().id(`fw-space-folder-${i}`).h(24).px(10).flex().flex_none().items_center().rounded(6).text_size(11.5)
            .bg(on ? t.selected : t.raised).text_color(on ? t.foreground : t.muted).tooltip(f)
            .cursor_pointer().hover((s) => s.opacity(0.85))
            .on_click((_e, cx) => {
              const win = shared("forge.window");
              if (win?.run === p.run && win.folder !== f) setShared("forge.window", { ...win, folder: f });
              cx.notify();
            })
            .child(String(f).split("/").filter(Boolean).pop() ?? f);
        })))
        .child(bbtn("fw-spaces-new", "New", "new", "A new shell in this folder", false))
        .child(bbtn("fw-spaces-right", "Split right", "right", "Split the selected terminal to the right", true))
        .child(bbtn("fw-spaces-down", "Split down", "down", "Split the selected terminal down", true))
        .child(bbtn("fw-spaces-close", "Close", "close", "Close the selected terminal", true));
    }
    // The Spaces tab's note, shown in place of the terminals (for example "No terminal yet").
    if (p.part === "spacesnote") {
      return v_flex().id("fw-spaces-note").size_full().items_center().justify_center().bg(t.background).text_size(12).text_color(t.dim)
        .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
        .child(p.text ?? "");
    }
    if (p.part === "agent") {
      const opening = this.chat === "opening";
      const failed = String(this.chat ?? "").startsWith("error");
      return v_flex().id("fw-agent").size_full().min_h(0).bg(t.background).text_color(t.foreground)
        .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
        .child(h_flex().h(30).flex_none().px(12).gap(8).items_center().bg(t.surface).border_b(1).border_color(t.border).text_size(11.5).text_color(t.muted)
          .child(div().w(7).h(7).flex_none().rounded_full().bg(t.dim))
          .child(div().flex_1().min_w(0).truncate().child("No coordinator or chat is running here")))
        .when(Boolean(this.needs), (e) => e.child(this.needsStrip(t, false)))
        .child(v_flex().flex_1().min_h(0).items_center().justify_center().gap(10).px(24)
          .child(div().id("fw-chat").h(32).px(16).flex().items_center().rounded(6).text_size(12.5)
            .bg(t.solid).text_color(t.solid_foreground).when(!opening, (e) => e.cursor_pointer().hover((s) => s.opacity(0.9)).on_click((_e, cx) => this.openChat(cx)))
            .child(opening ? "Starting…" : "Start a chat"))
          .child(div().max_w(420).text_size(11.5).text_color(failed ? t.blocked : t.dim).text_center()
            .child(failed ? this.chat : "Your own Claude, with this run as context. Ask about it, change code, or send a follow-up.")));
    }
    const win = shared("forge.window");
    const view = win?.run === p.run && win?.view === "chat" ? "chat" : "coord";
    const seg = (id, label, on, tip, v) => div().id(id).h(24).px(10).flex().items_center().text_size(11.5)
      .bg(on ? t.selected : t.raised).text_color(on ? t.foreground : t.muted).tooltip(tip)
      .when(!on, (e) => e.cursor_pointer().hover((s) => s.bg(t.hover).text_color(t.foreground)).on_click((_e, cx) => { setView(v); cx.notify(); }))
      .child(label);
    return h_flex().id("fw-bar").size_full().px(14).gap(10).items_center().bg(t.chrome).border_b(1).border_color(t.border).text_size(12.5)
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .child(div().flex().items_center().text_color(t.accent).child(ico("forge", 15)))
      .child(div().font_semibold().child("Forge"))
      .child(this.needs
        ? h_flex().flex_1().min_w(0).px(8).py(4).rounded(6).bg(alpha(t.blocked, 0.12)).child(this.needsStrip(t, true))
        : div().flex_1().min_w(0).truncate().text_color(t.muted).child(p.title ?? ""))
      // The run's cycle, and for a later cycle the pill that says why it exists (the full reason on hover).
      .when(Boolean(this.cycle), (e) => e.child(h_flex().id("fw-cycle").flex_none().gap(6).items_center().text_size(11.5)
        .when(Boolean(this.cycle.text), (x) => x.tooltip(this.cycle.text.slice(0, 2000)))
        .child(div().font_semibold().text_color(t.accent).child(`Cycle ${this.cycle.n}`))
        .when(Boolean(this.cycle.source), (x) => x.child(div().px(7).py(1).rounded(10).text_size(11).bg(alpha(t.accent, 0.16)).text_color(t.accent).child(this.cycle.source)))
        // The step the run is on, in words (forge status → step).
        .when(Boolean(this.cycle.step), (x) => x.child(div().id("fw-step").text_color(t.muted).child(this.cycle.step)))))
      // Only while a coordinator runs: without one, the Coordinator side shows the chat anyway, so both would match.
      .when(Boolean(p.run) && terminals().some((x) => x.address === this.coordTerm && x.state === "live"), (e) => e.child(h_flex().flex_none().rounded(6).overflow_hidden().border_1().border_color(t.border)
        .child(seg("fw-view-coord", "Coordinator", view === "coord", "Left side: the coordinator while one runs", "coord"))
        .child(seg("fw-view-chat", "Chat", view === "chat", "Left side: your chat about this run", "chat"))))
      .child(div().id("fw-close").w(26).h(26).flex().items_center().justify_center().rounded(6).text_color(t.muted).cursor_pointer()
        .hover((s) => s.bg(t.hover).text_color(t.foreground)).tooltip("Close the window (ctrl-s esc)")
        // Closed by you: the sidebar stops reopening it at the next handoff. cmd-escape can bring it back.
        .on_click(() => {
          const w = shared("forge.window");
          if (w?.run) setShared("forge.lastWindow", { run: w.run, view: w.view ?? "coord" });
          setShared("forge.window", null);
          closeOverlay(p.overlay);
        }).child(ico("x", 14)));
  }
}
