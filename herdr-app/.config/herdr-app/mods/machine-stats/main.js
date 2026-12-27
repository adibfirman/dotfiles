// Machine stats: reads this computer and every connected machine (CPU, GPU, RAM, disk,
// temperature, power) and publishes the numbers in shared state under "machine-stats", so any
// mod can draw them (spaces-sidebar puts a row under each machine header).
//
// Props:
//   headless: true   collect only, draw nothing (a 0 px block in a layout whose sidebar draws them)
//   interval: s      seconds between reads when there is no saved Stats refresh choice (default 10, at least 5)
//   compact: true    smaller type in the standalone panel
//
// Without `headless` it draws its own panel (one active machine, with a header picker when other
// machines are connected), for any layout.
//
// What it costs, and what keeps it small:
// - One copy collects, whichever started first (module scope is shared by every copy of the mod).
// - Nothing runs while the Machine stats switch is off, or while Herdr isn't the active window.
// - Each machine has its own schedule: a slow or unreachable one holds no other row back, and one
//   that keeps failing is asked less often (doubling, up to 5 minutes).
// - A machine's OS is decided once per enabled period; then it's asked with that OS's commands only (collect.js).
// - What only the hover card needs and takes long to ask (a Windows machine's extras) is asked in
//   a task of its own, after the row has its figures: no read waits for it.
// - Shared state is written only when a number as drawn changes (every write redraws every mod),
//   and once a minute besides: each machine's figures carry when they were published, and a row
//   drops figures older than three minutes (stats-row.js, currentStats). Shared state is saved with
//   Herdr's, so without that an old sample would show as current after the collector is gone.
//   The collector also clears its figures when it starts and when it closes.
import { View, div, svg } from "gpui-kit";
import { v_flex, h_flex, Popover } from "gpui-base";
import { machines, shared, setShared, theme, props, window, checking, layoutOptions } from "herdr";
import { detect, read, extras, EXTRA_RETRY_MS } from "./collect.js";
import { shownKey } from "./parse.js";
import { statsRow, statsSide, currentStats, STATS_KEY, HEARTBEAT_MS } from "./stats-row.js";
import * as alias from "./alias.js";

// This mod's folder, where the row's icons are (stat-*.svg).
const MOD = "machine-stats";
const DEFAULT_SEC = 10;
const MIN_SEC = 5;
const MAX_BACKOFF_MS = 5 * 60 * 1000;
// A Windows machine's card extras are begun within this of a good read's end (the tick after it):
// with the whole interval ahead of them, they have ended before the next read samples the
// machine, unless they take longer than the interval.
const EXTRAS_WITHIN_MS = 2000;

// The copy that collects, shared by every copy of this module.
let collector = null;

const SELECTED_KEY = "machine-stats.selected";
const namesHidden = () => shared("names.hidden") === true;
const fmtPct = (v) => (v == null ? "–" : `${Math.round(v)}%`);

// Highest alert level on a machine's current stats: "critical" | "warn" | null.
// Matches stats-row.js marks (load 70/85, disk 85/95, pressure warn/critical, or read error).
function machineAlert(s) {
  if (!s) return null;
  const loadMax = Math.max(s.cpu ?? -1, s.ram ?? -1, s.memPressure ?? -1);
  const disk = s.disk ?? -1;
  if (s.memPressureLevel === "critical" || Math.round(loadMax) >= 85 || Math.round(disk) >= 95) return "critical";
  if (s.error || s.memPressureLevel === "warn" || Math.round(loadMax) >= 70 || Math.round(disk) >= 85) return "warn";
  return null;
}

function pickerSummary(s) {
  if (!s || (s.cpu == null && s.ram == null && s.disk == null)) {
    return s?.error ? "stats unavailable" : "reading stats…";
  }
  const parts = [`CPU ${fmtPct(s.cpu)}`, `RAM ${fmtPct(s.ram)}`];
  if (s.disk != null) parts.push(`Disk ${fmtPct(s.disk)}`);
  return parts.join(" · ");
}

export default class MachineStats extends View {
  init(_p, cx) {
    this.machines = new Map(); // "" (this computer) or name -> { info, busy, next, fails, epoch, goodAt, extraBusy, extraNext }
    this.data = {};            // the same keys -> stats, as published
    this.shown = {};           // the same keys -> shownKey of what was published
    this.live = new Set();     // the keys the last tick asked for
    this.gen = 0;              // bumped when the switch turns off: reads begun before it are dropped
    this.publishedAt = 0;      // when the figures were last written
    this.pickerOpen = false;   // header machine-picker Popover open state
    // props() may answer for another copy after an await: keep what it says now.
    this.propSec = Number(props()?.interval) || 0;
    if (checking()) return;
    this.start(cx);
  }

  start(cx) {
    if (this.timer || !this.on()) return;
    this.timer = cx.timer.every(1000, cx => this.tick(cx));
    this.tick(cx);
  }

  stop() {
    this.timer?.cancel();
    this.timer = null;
    this.gen++;
    this.live.clear();
    this.machines.clear();
    this.data = {};
    this.shown = {};
    this.pickerOpen = false;
    if (collector === this) {
      collector = null;
      if (shared(STATS_KEY) != null) setShared(STATS_KEY, null);
    }
  }

  async close() {
    this.stop();
  }

  on() {
    return (shared("powertools.features") ?? layoutOptions()).machine_stats !== false;
  }

  intervalMs() {
    const sec = Number((shared("powertools.features") ?? layoutOptions()).stats_interval) || this.propSec || DEFAULT_SEC;
    return Math.max(MIN_SEC, sec) * 1000;
  }

  publish() {
    const at = this.publishedAt = Date.now();
    const machines = {};
    for (const [k, s] of Object.entries(this.data)) machines[k] = { ...s, at };
    setShared(STATS_KEY, { machines });
  }

  // Reads may start: the switch is on and Herdr is the active window.
  allowed() {
    return this.on() && !!window()?.active;
  }

  // A Windows machine's extras for the card (collect.js, `extras`), in a task of their own: no
  // read waits for them, so the row has its figures as soon as its own commands answer. Begun
  // right after a good read (EXTRAS_WITHIN_MS): the row comes first, and PowerShell's start
  // stays out of the load and power the next read samples, as long as the call ends within the
  // interval; a slower one runs into that read, which starts anyway. A try that failed or timed
  // out is made again EXTRA_RETRY_MS later, until they come once; the card has them from the read
  // after that. Called from tick(), past its checks: never while the switch is off or Herdr
  // isn't in front.
  askExtras(cx, m, st, now) {
    if (st.info?.os !== "windows" || st.info.extra || st.extraBusy || now < st.extraNext) return;
    if (st.busy || st.fails || now - st.goodAt >= EXTRAS_WITHIN_MS) return;
    st.extraBusy = true;
    st.extraNext = now + EXTRA_RETRY_MS;
    cx.spawn(async () => {
      try { await extras(m, st.info); } finally { st.extraBusy = false; }
    });
  }

  tick(cx) {
    // A hidden block need not draw again. Stop the timer on its first wake while off.
    if (!this.on()) return this.stop();
    if (collector && collector !== this) return;
    if (!collector) {
      collector = this;
      // What's there is from before this collector (a sample saved before Herdr restarted):
      // nothing shows until its own first read.
      if (shared(STATS_KEY) != null) setShared(STATS_KEY, null);
    }
    // Before the active check: a machine that leaves while Herdr is in the background loses its
    // figures then, so they can't come back as current when it reconnects. Writes only on a change.
    const names = [null, ...machines().filter((m) => m.name && m.layout !== "unavailable").map((m) => m.name)];
    const live = this.live = new Set(names.map((m) => m ?? ""));
    // A read still running for a machine that left belongs to before it left: drop it even if
    // the machine comes back (its first read included, before it had figures).
    for (const [k, st] of this.machines) if (!live.has(k)) st.epoch += 1;
    const gone = Object.keys(this.data).filter((k) => !live.has(k));
    if (gone.length) {
      for (const k of gone) { delete this.data[k]; delete this.shown[k]; }
      this.publish();
    }

    const now = Date.now();
    // Also while Herdr is in the background: its figures stay current, only not read.
    if (Object.keys(this.data).length && now - this.publishedAt >= HEARTBEAT_MS) this.publish();

    if (!window()?.active) return;

    for (const m of names) {
      const k = m ?? "";
      if (!this.machines.has(k)) this.machines.set(k, { info: null, busy: false, next: 0, fails: 0, epoch: 0, goodAt: -Infinity, extraBusy: false, extraNext: 0 });
      const st = this.machines.get(k);
      this.askExtras(cx, m, st, now);
      if (st.busy || now < st.next) continue;
      st.busy = true;
      const gen = this.gen, epoch = st.epoch;
      // Dropped if the switch went off meanwhile, or the machine left the list (even if it is back).
      const stale = () => gen !== this.gen || epoch !== st.epoch || !this.on() || !this.live.has(k);
      // No command starts once its answer is no longer wanted, or while Herdr isn't in front.
      const wanted = () => !stale() && this.allowed();
      cx.spawn(async () => {
        let s;
        try {
          // detect() runs up to three commands in a row, and asks before each of the later ones.
          st.info ??= await detect(m, wanted);
          // It can take a while: don't start a read that is no longer wanted.
          if (!st.info || !wanted()) return;
          s = await read(m, st.info);
          if (stale()) return;
          st.fails = 0;
          st.goodAt = Date.now();
          st.next = st.goodAt + this.intervalMs();
        } catch (e) {
          if (stale()) return;
          st.fails += 1;
          st.next = Date.now() + Math.min(MAX_BACKOFF_MS, this.intervalMs() * 2 ** st.fails);
          // Keep the last numbers (they dim) and say why.
          s = { ...(this.data[k] ?? { os: st.info?.os ?? null }), error: String(e?.message ?? e).slice(0, 200) };
        } finally {
          st.busy = false;
        }
        if (stale()) return;
        this.data[k] = s;
        const key = shownKey(s);
        if (key !== this.shown[k]) {
          this.shown[k] = key;
          this.publish();
        }
      });
    }
  }

  render(cx) {
    // Reading the preference here makes Herdr redraw the retained copy on re-enable.
    const on = this.on();
    if (!checking() && on !== Boolean(this.timer)) cx.spawn(async cx => {
      await cx.sleep(0);
      if (this.on()) this.start(cx);
      else this.stop();
    });
    if (!on) return div().size_0();
    const p = props() ?? {};
    if (p.headless) return div().id("machine-stats").size_0();
    const t = theme();
    const value = shared(STATS_KEY);
    const hidden = namesHidden();
    const remotes = machines().filter((m) => m.name && m.layout !== "unavailable").map((m) => m.name).sort();
    const keys = ["", ...remotes];
    const saved = shared(SELECTED_KEY);
    const active = keys.includes(saved) ? saved : "";
    const multi = remotes.length > 0;
    if (!multi) this.pickerOpen = false;

    const label = (k) => (k ? (hidden ? alias.machine(k) : k) : "This computer");
    const activeStats = currentStats(value, active);

    let otherAlert = null;
    for (const k of keys) {
      if (k === active) continue;
      const level = machineAlert(currentStats(value, k));
      if (level === "critical") { otherAlert = "critical"; break; }
      if (level === "warn") otherAlert = "warn";
    }
    const chevronColor = otherAlert === "critical" ? t.ansi13 : otherAlert === "warn" ? t.ansi5 : t.dim;

    const headerRow = h_flex().id("machine-stats-header").h(26).pl(18).pr(10).gap(6).items_center().text_size(11).text_color(t.dim)
      .when(multi, (el) => el.rounded(6).cursor_pointer().hover((st) => st.bg(t.hover)))
      .child(svg(`mods/omarchy-chrome/${active ? "server" : "monitor"}.svg`).size(13).flex_none())
      .child(div().flex_1().min_w(0).truncate().child(label(active)))
      .children([statsSide(activeStats, t, { mod: MOD, compact: !!p.compact })].filter(Boolean))
      .when(multi, (el) => el.child(svg("mods/omarchy-chrome/chevron-down.svg").size(12).flex_none().text_color(chevronColor)));

    const header = multi
      ? Popover.new("machine-stats-picker")
          .anchor("top_left")
          .open(Boolean(this.pickerOpen))
          .on_open_change((o, cx) => { this.pickerOpen = o; cx.notify(); })
          .flex_none()
          .trigger(headerRow)
          .content(
            v_flex().id("machine-stats-menu").w(240).max_h(320).overflow_y_scrollbar().p(4).gap(2)
              .rounded(8).bg(t.popover).border_1().border_color(t.border).shadow_md()
              .children(keys.map((k) => {
                const s = currentStats(value, k);
                const isActive = k === active;
                const alert = machineAlert(s);
                const summaryColor = alert === "critical" ? t.ansi13 : alert === "warn" ? t.ansi5 : t.dim;
                return v_flex().id(`machine-pick-${k || "local"}`).flex_none().gap(2).px(8).py(6).rounded(5).cursor_pointer()
                  .bg(isActive ? t.selected : t.popover).hover((st) => st.bg(t.hover))
                  .on_click((_e, cx) => { setShared(SELECTED_KEY, k); this.pickerOpen = false; cx.notify(); })
                  .child(h_flex().gap(6).items_center().text_size(11.5)
                    .child(svg(`mods/omarchy-chrome/${k ? "server" : "monitor"}.svg`).size(13).flex_none().text_color(isActive ? t.foreground : t.dim))
                    .child(div().flex_1().min_w(0).truncate().text_color(isActive ? t.foreground : t.muted).when(isActive, (el) => el.font_semibold()).child(label(k)))
                    .children([statsSide(s, t, { mod: MOD, compact: true })].filter(Boolean))
                    .when(isActive, (el) => el.child(svg("mods/omarchy-chrome/check.svg").size(12).flex_none().text_color(t.accent))))
                  .child(div().pl(19).text_size(10.5).text_color(summaryColor).child(pickerSummary(s)));
              }))
          )
      : headerRow;

    return v_flex().id("machine-stats").size_full().overflow_y_scrollbar().bg(t.chrome).pt(10).pb(4).gap(2)
      .child(v_flex().flex_none()
        .child(header)
        .child(statsRow(activeStats, t, { machine: active || null, id: active || "local", compact: !!p.compact, namesHidden: hidden, mod: MOD, px: 18 })));
  }
}
