// Usage: will the agents' limits last, and what is eating them; then where the usage went over
// 24 hours, 7 days, 30 days or everything on record; then the year. Opened as a dialog
// (`mod.open {name: "agent-usage"}`, the palette's "Usage", Cmd+Shift+U). The same mod is the sidebar
// widget (props `{ role: "side" }`, glance.js) and its limits dialog in Simple mode (compact.js).
// Tokens are the unit; dollars
// are a side figure (Codex's an estimate, marked "≈").
//
//   collect()   runs collect.mjs here and on every other machine that is connected, then
//               reduces what they said (reduce.js) in steps, and keeps the result as the
//               snapshot shown at the next open (SNAPSHOT)
//   ensure()    the figures of a range for a project filter, worked out once and kept
//   relink()    which projects are open spaces: by the live folders of their panes only
//   palette()   one color a project, the same everywhere on the page
//   reading()   the verdict, the rulers (one per limit) and the limit in focus
//   headline()  one forecast per agent: its week, or Copilot's month
//   rulers(), ruler(): one budget ruler a limit, all alike
//   fit()       the layout for the dialog's size: charts side by side or tabbed, three lower
//               columns or two, the year in one row or two, and the heights
//   charts()    one column per limit (Claude, Codex, then Copilot's month), or one with a switch
//               when narrow (below WIDE_CHARTS, or WIDE_THREE with three): week() is the time
//               chart, chartShapes() makes its shapes once per data version, agent and size;
//               side() is that agent's Burning now and what 1% costs (Copilot's: credits or requests)
//   toolbar()   the range tabs and the range's figures
//   projects(), middle() (bars, biggest sessions), models() and machines(): the model groups
//               and a machine with containers or plugin evals fold (folds); the Machines heading
//               does not
//   year()      the calendar, its records, the earlier weeks and Copilot's earlier months
//
// The agents are usage-agents.js's, each read only while its switch in Agent Usage settings is on.
//   name(), machineName(): every name drawn, made up while shared `names.hidden` is on (alias.js)
//
// render() only reads what those made: nothing is added up while drawing, and every shape is
// made in a task (build()).
//
// A task waits with `cx.sleep(0)`, its own cx's, never `await null`: that continuation waits in
// the job queue every mod shares, and one queued in a draw can run under another mod. What it
// then made (build()'s shapes) would be that mod's, and released when it reloads. A sleep
// resumes as this view, out of the draw, so the cx.notify() that follows is not refused.

import { View, div, svg, image, PathBuilder, Background } from "gpui-kit";
import { v_flex, h_flex, ScrollHandle } from "gpui-base";
import { layoutOptions, notify, exec, readTextFile, writeTextFile, home, appHome, checking, machines, spaces, panes, agents, theme, settings, shared, setShared, run, props, nextCommand, openOverlay, closeOverlay, window as app } from "herdr";
import { prepare, importedViews, onlineViews, windowDigest, digestRows, weekView, rangeView, yearView, burning, tokens, weekSpan, RANGES, WEEKDAYS, MONTHS, SCRATCH_KEY, EVAL_BOX, YEAR_WEEKS, COLORS, TOP, shiftDay } from "./reduce.js";
import { HOUR_MS, localMidnight, nextLocalMidnight, chartForecast, WEEK_MS } from "./pace.js";
import { verdict, limitBlock, paceWords, levelColor, dayWord, clock, dur, dryAt, byDanger, widgetRows, shortWhen as whenShort } from "./limits.js";
import { agentIcon } from "./usage-icon.js";
import Glance, { publishLimits, DASHBOARD_LIMITS } from "./glance.js";
import * as alias from "./alias.js";
import { collectorPath, runLocal } from "./local-run.js";
import { prepareRemote, runRemote } from "./remote-run.js";
import { RULES, PRICES, SEEN, cleanRules, cleanPrices, rulesSig, seen as seenList } from "./model-rules.js";
import { AGENTS as AGENT_LIST, AGENT_IDS, QUOTA_AGENT_IDS, agentOf, agentsOn, COLLECT_DEVCONTAINERS } from "./usage-agents.js";
import { beginCheck, beginCodexCheck, codexFiveHour, hostName, quotaPrefs, quotaFlags, subscriptionName, collectionKey, linkedViewAt } from "./subscriptions.js";
import { simpleMode, modeRevision } from "./usage-mode.js";
import { compactView } from "./compact.js";
import UsageSettings from "./settings.js";

const currentKey = enabled => collectionKey(enabled, quotaPrefs(shared));
const displayName = id => AGENTS[id] ?? subscriptionName(id, shared("names.hidden") === true);
const SNAPSHOT = () => `${home()}/.local/state/herdr-usage/view.json`;
const SNAPSHOT_V = 6;
const collectDevcontainers = () => shared(COLLECT_DEVCONTAINERS) !== false;
// Which models are other, and what they cost, by the person's say in Agent Usage settings
// (model-rules.js).
const modelRules = () => cleanRules(shared(RULES));
const modelPrices = () => cleanPrices(shared(PRICES));
const rulesNow = () => rulesSig(modelRules(), modelPrices());
const SETTINGS_MOD = "powertools-settings";
const SPINNER = "mods/omarchy-chrome/spinner.svg";
// Collected again while open, only while Herdr is the active app: every EVERY, or every
// EVERY_BUSY while an agent is working.
const EVERY = 5 * 60_000;
const EVERY_BUSY = 2 * 60_000;
const TICK = 30_000;
const COLLECT_TIMEOUT = 120_000;
const COLLECT_EXPIRED = `Usage collection timed out after ${COLLECT_TIMEOUT / 1000} seconds`;
// A Claude reading older than this says its time; older than STALE_DIM it is drawn dim.
const STALE_SAY = 30 * 60_000;
const STALE_DIM = 6 * HOUR_MS;
// The projects listed before "N more".
const LIST_FIRST = 10;
// Burning now: its rows at most for each agent, and when a project's last reply counts as quiet.
const BURNING_MOST = 3;
const QUIET_MS = 15 * 60_000;
// The bars rise once, on the first figures after the dialog opens.
const RISE_MS = 350;

// One color a project (palette()). Neighbours are told apart by color-blind eyes on the dialog's
// surface. Green is left out: it is the "spare" level's color.
const PALETTE = ["#5b8def", "#e3814f", "#8b7cf6", "#22a99a", "#b08d1e", "#d9649a"];
// The sidebar's space-avatar colors (MARK in spaces-sidebar).
const MARK = { ansi6: "#22a99a", ansi3: "#e3814f", ansi4: "#5b8def", ansi5: "#8b7cf6", ansi2: "#3fae6a", ansi1: "#d9649a" };
const GREEN = "#3fae6a";

// Type, px at zoom 1: words in the app's UI font, every figure in MONO.
const MONO = "Geist Mono";
const LABEL = 11.5, BODY = 13, SECTION = 15, FIGURE = 20, HEADLINE = 22, HEADLINE_MIN = 15;
const ROW_H_ = 20;
const PAD = 24;
const HEAD_H = 44;
// The verdict: its height, the colored bar at its left included.
const HEADLINE_H = 64, STACKED_HEADLINE_H = 112, STACKED_NOTE_H = 52, HEADLINE_ROOM = 30;
// A ruler: its name row, the bar, the ruler under it; the space between two.
const NAME_H = 24, BAR_H = 20, TICKS_H = 14, RULER_GAP = 8;
// An agent's windows share a row two by two while each ruler has PAIR_MIN px.
const PAIR_GAP = 36, PAIR_MIN = 520;
const RULER_H = NAME_H + 3 + BAR_H + 3 + TICKS_H;
// The chart row: a chart's least and most height, the gap between two charts, a chart's title.
const CHART_MIN = 120, CHART_MAX = 180, CHART_GAP = 36, CHART_TITLE = 20;
// Burning now under each chart: its heading, then `lines` rows (burnLines()), the same for every agent.
const burnH = (lines) => 10 + 20 + lines * ROW_H_;
// The chart row's fixed part, without Burning now: its margins, a title.
const CHART_FIXED = 14 + 12 + CHART_TITLE + 6;
// The chart's margins: the axis labels on the left, the weekday names under it.
const AXIS_W = 40, AXIS_B = 20, CHART_T = 6, CHART_R = 8;
// Zone two: the toolbar, the columns' least and most height, the bars' height and the gutter for
// their amounts.
const TOOLBAR_H = 10 + 34, LOWER_MIN = 290, LOWER_MAX = 380, BARS_H = 100, BAR_GUTTER = 44;
// Widths, px at zoom 1, below which the charts take turns, the lower zone has two columns and the
// year two rows, and the toolbar leaves out the tokens' split.
// WIDE_THREE: the three charts side by side, when three agents have a limit.
const WIDE_CHARTS = 900, WIDE_THREE = 1200, THREE_COLUMNS = 1000, YEAR_ONE_ROW = 1000, TOOLBAR_SPLIT = 1060;
// The row grammar.
const ROW_H = ROW_H_, TRACK_W = 44, TOK_W = 52, USD_W = 62, SHARE_W = 36, SPARK_W = 56, SPARK_H = 14;
// The calendar: a cell's least and most pitch, the gap after a cell; the day labels; the year's
// records column; the earlier weeks' bars (a bar's least and most pitch).
const PITCH_MIN = 11, PITCH_MAX = 13, CELL_GAP = 2, YEAR_LABELS = 30, RECORDS_W = 200, YEAR_GAP = 36;
// Earlier weeks: a row's height (two agents), the block's least width, the label and percentage
// columns, and a bar's least pitch and most width (a bar is 0.7 of its pitch).
const EARLIER_H = 28, EARLIER_W_MIN = 220, EARLIER_LABEL = 58, EARLIER_PCT = 30, EARLIER_PITCH_MIN = 6, EARLIER_BAR_MAX = 14;
// A session row.
const SESSION_H = 32, SESSION_GAP = 6;
// A group's child rows in Models and Machines start here: under the header's name.
const CHILD = 16;
const CHEVRON = { open: "mods/omarchy-chrome/chevron-down.svg", shut: "mods/omarchy-chrome/chevron-right.svg" };

// ---------------------------------------------------------------- words

const short = (ms) => WEEKDAYS[new Date(ms).getDay()].slice(0, 3);
const date = (ms) => { const t = new Date(ms); return `${t.getDate()} ${MONTHS[t.getMonth()]}`; };
const when = (ms, now) => `${dayWord(ms, now)} ${clock(ms)}`;
// The month a Copilot month that resets at `resets` was: "Nov 2026" (it resets on the 1st, UTC).
const monthOf = (resets) => { const t = new Date(resets - 86_400_000); return `${MONTHS[t.getMonth()]} ${t.getFullYear()}`; };
function ago(ms, now) {
  const m = Math.floor((now - ms) / 60_000);
  if (m < 1) return "just now";
  if (m < 60) return `${m} min ago`;
  if (m < 24 * 60) return `${Math.floor(m / 60)} h ago`;
  return `on ${dayWord(ms, now)} ${clock(ms)}`;
}
// How much sooner than due a week reset: "18 h", from two days "4 days".
const early = (ms) => (ms < 48 * 3_600_000 ? `${Math.max(1, Math.round(ms / 3_600_000))} h` : `${Math.round(ms / 86_400_000)} days`);
const commas = (n) => String(Math.round(n)).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
// "$4,818"; under a dollar "<$1"; "≈" when `est`, the estimated part, is 5% of it or more.
function money(v, est) {
  if (!v) return "$0";
  if (v < 1) return "<$1";
  return `${est >= 0.05 * v ? "≈" : ""}$${commas(v)}`;
}
// "$11.40": to ten cents from a dollar up, to the cent under.
function cents(v) { return `$${(v >= 1 ? Math.round(v * 10) / 10 : v).toFixed(2)}`; }
function share(f) {
  if (f === null || f === undefined) return "";
  if (f > 0 && f < 0.005) return "<1%";
  return `${Math.round(f * 100)}%`;
}
const PLANS = { prolite: "Pro Lite", pro: "Pro", plus: "Plus", team: "Team", business: "Business", enterprise: "Enterprise", edu: "Edu", free: "Free" };
const plan = (p) => (p ? PLANS[p] ?? p[0].toUpperCase() + p.slice(1) : null);
const AGENTS = Object.fromEntries(AGENT_LIST.map((a) => [a.id, a.name]));
// The Models groups: the agents', and the other models run through them (issue #38), and
// Copilot's calls on the person's own key.
const GROUPS = { ...AGENTS, other: "Other models" };
// About how wide a text is, px, in the UI font at `size`.
const textW = (s, size) => s.length * size * 0.56;
// A color with its alpha multiplied: "#rrggbb" or "#rrggbbaa".
function fade(c, a) {
  if (typeof c !== "string" || !c.startsWith("#") || (c.length !== 7 && c.length !== 9)) return c;
  const base = c.length === 9 ? parseInt(c.slice(7), 16) / 255 : 1;
  const v = Math.round(Math.max(0, Math.min(1, base * a)) * 255).toString(16);
  return c.slice(0, 7) + (v.length < 2 ? "0" + v : v);
}
// The largest round step (1, 2, 2.5, 5 times a power of ten) that fits under `most` twice.
function niceStep(most) {
  const raw = Math.max(most / 2, 1e-9);
  const p = Math.pow(10, Math.floor(Math.log10(raw)));
  for (const k of [5, 2.5, 2, 1]) if (k * p <= raw) return k * p;
  return p;
}
// The level a week ended at: under 85 spare, 85 to 99 tight, 100 dry.
const endLevel = (pct) => (pct >= 100 ? "out" : pct >= 85 ? "tight" : "ok");
const pulse = { from: 0.35, to: 1, period: 1600 };
// A wrapper can have a generic program key and still report its agent's app name.
const kindOf = (a) => {
  const key = a?.program?.key;
  if (AGENT_IDS.includes(key)) return key;
  const name = (a?.app ?? "").toLowerCase();
  if (key === "antigravity" || /\b(agy|antigravity)\b/.test(name)) return "agy";
  return AGENT_IDS.find((id) => id !== "agy" && name.includes(id)) ?? null;
};
// A limit's window: Copilot's month (its view has `month`), else a week.
const windowOf = (w) => (w?.month ? w.end - (w.windowStart ?? w.start) : WEEK_MS);
const windowName = (agent, w) => `${displayName(agent)} ${w?.month ? "month" : "week"}`;
// "1,234 requests", "1 request".
const requests = (n) => `${commas(n)} ${Math.round(n) === 1 ? "request" : "requests"}`;
// Copilot's AI Credits, with one decimal when there is one: "118.8 credits", "1 credit", and
// "<0.1 credits" for less than shows.
const creditsOf = (n) => (n > 0 && n < 0.05 ? "<0.1 credits" : `${amount(n)} ${Math.round(n * 10) === 10 ? "credit" : "credits"}`);
// What Copilot was charged, or its plan gives, in its unit (issue #53): AI Credits on a plan
// billed by tokens, premium requests else.
const charge = (n, credits) => (credits ? creditsOf(n) : requests(n));
// "1,234", and one decimal when there is one ("197.1"): a Copilot Free balance.
const amount = (n) => { const r = Math.round(n * 10) / 10, whole = Math.floor(r); return r === whole ? commas(r) : `${commas(whole)}.${Math.round((r - whole) * 10)}`; };
// Copilot's reading is the last one a Copilot client saved (at a start, or on the CLI's /usage),
// not its last call: it says how old it is.
const BALANCE_READ = "Account balance at the last Copilot refresh. Run /usage in Copilot CLI or enable online checks in Settings → Subscriptions.";
const sharedQuota = (credits) => `Copilot's ${credits ? "AI Credits" : "premium requests"} are shared with every Copilot client (VS Code, github.com). This reading counts them all up to its time and nothing since; the projects and figures here are Copilot CLI's alone.`;

// A rectangle w by h, its right corners cut by `cut` (a hatch that reaches the track's end).
function rect(w, h, cut) {
  const pts = cut > 0
    ? [[0, 0], [w - cut, 0], [w, cut], [w, h - cut], [w - cut, h], [0, h]]
    : [[0, 0], [w, 0], [w, h], [0, h]];
  return PathBuilder.fill().add_polygon(pts, true).build();
}

// A project's buckets as one line, SPARK_W by SPARK_H: straight segments through the real
// points, so 24 hours, 7 days and 30 days show their own buckets. Only above SPARK_AVERAGE
// buckets ("All", by week) is each first averaged with its neighbours, so the line reads as a
// trend. A project with one active bucket is a small bump (0.4 of the height), not a spike.
// The builder has no line join to choose (its miter would point past the box at a sharp
// peak, and under the baseline at a valley), so each segment is its own stroke and every
// inner point gets a small round joint.
const SPARK_AVERAGE = 31;
function sparkPath(raw) {
  let vals = raw;
  if (raw.length > SPARK_AVERAGE) vals = raw.map((_v, i) => { let a = 0, n = 0; for (let k = i - 1; k <= i + 1; k++) if (k >= 0 && k < raw.length) { a += raw[k]; n++; } return a / n; });
  const most = Math.max(...vals) || 1;
  const active = raw.filter((v) => v > 0).length;
  const reach = active <= 1 ? 0.4 : 1;
  const xs = vals.map((_v, i) => i / (vals.length - 1) * (SPARK_W - 2) + 1);
  const ys = vals.map((v) => SPARK_H - 1 - v / most * reach * (SPARK_H - 2));
  const p = PathBuilder.stroke(1.25);
  for (let i = 0; i < xs.length - 1; i++) p.move_to(xs[i], ys[i]).line_to(xs[i + 1], ys[i + 1]);
  // A ring this small, stroked 1.25 wide, is a dot about the line's own width.
  const r = 0.12;
  for (let i = 1; i < xs.length - 1; i++) {
    p.move_to(xs[i] + r, ys[i]).arc_to(r, r, 0, false, true, xs[i] - r, ys[i]).arc_to(r, r, 0, false, true, xs[i] + r, ys[i]);
  }
  return p.build();
}

// The five steps of a heat map, faint to full.
const STEPS = [0.22, 0.4, 0.58, 0.78, 1];

// Own the reply queue outside the suspended collect() task. A reply can arrive
// while an earlier batch is being reduced, or long after its deadline.
function startCollection(cx, view) {
  const t0 = Date.now();
  const on = agentsOn(shared);
  const prefs = quotaPrefs(shared);
  const selection = collectionKey(on, prefs);
  const rules = modelRules(), prices = modelPrices();
  const sig = rulesSig(rules, prices);
  const withDevcontainers = collectDevcontainers();
  let cancelled = false;
  const current = () => !cancelled && view.active() && selection === currentKey(agentsOn(shared)) && sig === rulesNow();
  const checks = new Map();
  const startChecks = machine => {
    const agy = prefs.online && on.includes("agy") && beginCheck(shared, setShared, "agy", machine);
    const copilot = prefs.copilotOnline && on.includes("copilot") && beginCheck(shared, setShared, "copilot", machine);
    const codex = prefs.codexOnline && beginCodexCheck(shared, setShared, machine);
    if (agy || copilot || codex) checks.set(machine, limits => {
      if (codex) codex(limits);
      if (agy) agy(limits?.agy);
      if (copilot) copilot(limits?.copilotOnline);
    });
  };
  const pending = new Set([null]);
  // Align remote days and hours with the local history.
  const tz = view.localTz ?? null;
  const flags = [...(withDevcontainers ? [] : ["--no-devcontainers"]), ...AGENT_IDS.filter((a) => !on.includes(a)).map((a) => `--no-${a}`), ...quotaFlags(on, prefs)];
  const others = machines().filter(m => m.name !== null);
  const answers = new Map();
  const ready = [];
  let wake, script, collector;
  // All machines start together. One timer bounds each outstanding read, including
  // the shared script read, every copy step and the final run. exec can outlive it.
  // Only the timer expires reads. Wall-clock adjustments must not discard replies.
  // `expired`: the deadline ended the read, with no reply from the machine.
  const finish = (machine, r, error, expired = false) => {
    if (!pending.delete(machine)) return;
    ready.push({ machine, r, error, expired });
    wake?.();
    wake = null;
  };
  const deadline = cx.timer.after(COLLECT_TIMEOUT, () => {
    for (const m of pending) finish(m, null, COLLECT_EXPIRED, true);
  });
  const read = async machine => {
    const live = () => pending.has(machine) && current();
    try {
      let r;
      if (machine === null) {
        startChecks(null);
        r = await runLocal(flags, COLLECT_TIMEOUT);
      } else {
        script ??= readTextFile(collectorPath());
        const text = await script;
        if (!live()) return finish(machine, null, "cancelled");
        // All launches resume in one Herdr task. Repeated hashing can exhaust its 500 ms budget.
        collector ??= prepareRemote(text);
        startChecks(machine);
        r = await runRemote(exec, machine, collector, [...flags, "--no-quotas"], {
          tz, timeout: COLLECT_TIMEOUT, current: live,
        });
      }
      finish(machine, r);
    } catch (e) { finish(machine, null, String(e?.message ?? e)); }
  };
  read(null);
  for (const m of others) {
    if (m.layout !== "ready") answers.set(m.name, { error: "unreachable" });
    else { pending.add(m.name); read(m.name); }
  }
  return {
    selection, sig, current, on, prefs, rules, prices, withDevcontainers, t0,
    others, answers, pending, ready, checks,
    wait() { return new Promise(resolve => { wake = resolve; }); },
    cancel() { cancelled = true; wake?.(); },
    stop() {
      pending.clear();
      deadline.cancel();
      wake = script = null;
      ready.length = 0;
      answers.clear();
      // Leave unanswered checks without a result. Settings marks them interrupted
      // at its own deadline and preserves the last successful reading.
      checks.clear();
    },
  };
}

function parseAnswer(r, error, local) {
  if (error != null) return { error: error || "Collection failed" };
  if (r.code !== 0) {
    const message = (r.stderr ?? "").trim() || `exit code ${r.code}`;
    // Only the local error stays in the dialog. Remote summaries enter the snapshot.
    return { error: local ? message : message.split("\n")[0] };
  }
  try {
    const doc = JSON.parse(r.stdout);
    return Array.isArray(doc?.rows) ? { doc, error: null } : { error: "unreadable answer: missing rows" };
  } catch (e) { return { error: `unreadable answer: ${e.message}` }; }
}

function failureMessage(message, hidden) {
  if (hidden && message !== COLLECT_EXPIRED) return "Collection failed. Show names to see details.";
  // Node's loader prints a source location and code before the actual error.
  return message.match(/^\w*Error(?: \[\w+\])?: .+/m)?.[0] ?? message.split("\n")[0];
}

// ---------------------------------------------------------------- the view

// Copies of this mod share a module. Only live views are registered here.
// A layout without a sidebar can still open limits and reach Settings.
let sidebar, compact;
const usageOn = () => (shared("powertools.features") ?? layoutOptions()).agent_usage !== false;

export default class Usage extends View {
  init(_props, cx) {
    // The sidebar widget is this mod too.
    const p = props() ?? {};
    const role = p.role;
    if (role === "settings") {
      this.preferences = new UsageSettings();
      this.preferences.init(p, cx);
      return;
    }
    if (role === "side") {
      sidebar = this.glance = new Glance();
      this.glance.init(cx, role, {
        onStart: () => compact?.releasePoll(),
        hasDialog: () => sidebar === this.glance && compact?.currentMode(),
      });
      return;
    }
    // Kept: after an `await`, props() may answer for another copy.
    this.overlay = p.overlay ?? null;
    if (!usageOn()) {
      this.disabled = true;
      return;
    }
    this.revision = modeRevision(shared);
    this.simple = simpleMode(shared);
    if (this.simple && this.overlay && role !== "limits") {
      // mod.open fixes the dashboard's size before init. Queue both requests
      // together so a shortcut never paints or starts the full dashboard.
      this.redirect = true;
      if (!checking()) {
        closeOverlay(this.overlay);
        if (compact) closeOverlay(compact.overlay);
        else openOverlay({ mod: "agent-usage", kind: "dialog", width: 510, props: { role: "limits" } });
      }
      return;
    }
    if (role === "limits" && !this.simple) {
      this.obsolete = true;
      return;
    }
    this.handle = cx.focus_handle();
    this.handle.focus();
    if (this.simple) {
      compact = this;
      if (!sidebar?.timer) this.startPoll(cx);
      if (!checking()) this.listen(cx);
      return;
    }
    // The lists that scroll inside the body: contain() reads them.
    this.projectsScroll = ScrollHandle.new();
    this.modelsScroll = ScrollHandle.new();
    this.range = "week";
    this.filter = null;
    this.focus = null;      // the weekly limit the chart shows: "claude", "codex", or null (the one most in danger)
    this.snap = null;       // what is shown: see collect()
    this.data = null;       // the rows of the last collection, for filters; never drawn
    this.cache = new Map(); // `${range}|${filter}` → rangeView, for this.data
    this.pending = new Set();
    this.version = 0;
    // Every shape drawn (the chart's, the hatches, the sparklines, the calendar's cells), by a key
    // with the data version and the size. They are made in a task (build()), never while drawing.
    this.shapes = new Map();
    this.wanted = new Map();
    this.building = false;
    this.sizes = {};        // each agent's chart size, px at zoom 1
    this.dims = null;       // the dialog's size, px at zoom 1 (fit())
    this.folds = {};        // the folded model groups and machines, by id: kept in the snapshot's file
    this.rulerW = null;     // a ruler's bar width, px at zoom 1
    this.links = new Map(); // project key → space id
    this.linkSig = null;
    this.paint = null;      // palette(): { key, colors }
    this.busy = false;
    this.waiting = 0;
    this.partial = false;
    this.triedAgents = currentKey(agentsOn(shared));
    this.failed = null;
    this.hoverAt = null;    // a time on a chart, of hoverAgent's
    this.hoverAgent = null;
    this.hoverBar = null;   // an index in the range's bars
    this.hoverProject = null;
    this.hoverRuler = null; // the ruler whose segment is under the pointer
    this.hoverDay = null;   // an index in the calendar
    this.hoverWeek = null;  // an earlier week under the pointer: { agent, resets, peak }
    this.open = false;      // the projects list shows all of them
    this.rise = "wait";     // the bars' one rise: wait, start, go, done
    this.lastCollect = 0;
    this.drawMost = 0;
    this.memo = null;       // reading()
    if (checking()) return;
    cx.timer.after(300, () => { if (!this.settingsOpened) this.handle.focus(); });
    this.listen(cx);
    cx.spawn(async (cx) => {
      await this.restore(cx);
      cx.notify();
      await this.collect(cx);
    });
    this.timer = cx.timer.every(TICK, (cx) => this.tick(cx));
  }

  listen(cx) {
    cx.spawn(async cx => {
      this.hasSettings = await this.settingsInstalled();
      cx.notify();
    });
    cx.spawn(async (cx) => {
      for (;;) {
        const c = await nextCommand();
        if (!this.currentMode()) continue;
        if (c === "settings" || c === "providers") this.openSettings();
        else if (c === "names") this.flipNames();
        else if (this.simple) {
          if (c === "refresh") this.refreshLimits(cx);
        } else if (c === "refresh") await this.collect(cx);
        // Not bound: a range, the names or a limit chosen from a shell, for a look at them.
        else if (RANGES.some((r) => r.id === c)) this.range = c;
        else if (QUOTA_AGENT_IDS.includes(c)) this.focus = c;
        cx.notify();
      }
    });
  }

  currentMode() {
    return !this.closing && usageOn() && Boolean(this.simple) === simpleMode(shared)
      && (this.revision == null || this.revision === modeRevision(shared));
  }

  active() { return !this.simple && this.currentMode(); }

  startPoll(cx) {
    this.localPoll = new Glance();
    this.localPoll.init(cx, "limits");
  }

  refreshLimits(cx) {
    const poll = this.localPoll ?? sidebar;
    if (!this.currentMode() || !poll || poll.inFlight) return;
    cx.spawn(async cx => {
      const job = poll.look(cx, true, true);
      const manual = this.manual = { poll, id: poll.refreshing };
      await job;
      if (this.manual === manual) this.manual = null;
    });
  }

  releasePoll() {
    this.localPoll?.stop();
    this.localPoll = null;
    // A task started by a dialog dies with that dialog. Free its spinner
    // without disturbing a later refresh owned by the sidebar.
    if (this.manual) {
      const { poll, id } = this.manual;
      if (poll.refreshing === id) poll.refreshing = null;
      if (poll.inFlight === id) poll.inFlight = null;
      if (poll.pollId === id) poll.pollId++;
    }
    this.manual = null;
  }

  close() {
    this.closing = true;
    this.scan?.cancel();
    if (this.glance && sidebar === this.glance) {
      this.glance.stop();
      sidebar = null;
    }
    if (compact === this) {
      this.releasePoll();
      compact = null;
    }
  }

  // Every TICK: the age of the figures changes, and they are collected again every EVERY (every
  // EVERY_BUSY while an agent works), only while Herdr is the active app.
  tick(cx) {
    if (!this.active()) {
      this.timer.cancel();
      return;
    }
    if (app()?.active === false) return;
    const every = agents().some((a) => a.status === "working") ? EVERY_BUSY : EVERY;
    if (!this.busy && Date.now() - this.lastCollect >= every) { cx.spawn(async (cx) => this.collect(cx)); return; }
    cx.notify();
  }

  // The snapshot of the last collection, so the dialog shows something at once.
  async restore(cx) {
    try {
      const text = await readTextFile(SNAPSHOT());
      if (!this.active()) return;
      this.snapText = text;
      const s = text ? JSON.parse(text) : null;
      if (s?.v !== SNAPSHOT_V || !s.weeks || !s.ranges) return;
      this.folds = this.cleanFolds(s.folds);
      this.localTz = s.tz;
      // Older snapshots include containers by default. Don't flash stale totals or warnings
      // from the other setting while the first collection runs.
      if ((s.collectDevcontainers !== false) !== collectDevcontainers()) return;
      // Nor one of other agents (a snapshot before the switches had every agent on).
      if ((s.agents ?? AGENT_IDS).join() !== agentsOn(shared).join()) return;
      // Nor one whose other models were sorted or priced by other rules (none: no rules then).
      if ((s.rules ?? "[]") !== rulesNow()) return;
      if (JSON.stringify(s.links ?? {}) !== JSON.stringify(quotaPrefs(shared).links)) return;
      // Before cacheAt, snapshots could contain a different login’s trail.
      if (s.weeks.copilot?.cacheKey && !s.cacheAt) return;
      if (s.accounts?.copilot && !s.weeks.copilot?.cacheKey) return;
      this.buildCodexViews(s, quotaPrefs(shared));
      this.snap = s;
      this.version++;
      this.rising(cx);
    } catch { /* none, or unreadable: the first collection writes it */ }
  }

  async save(snap) {
    if (!this.active()) return;
    const text = JSON.stringify(snap);
    try { await writeTextFile(SNAPSHOT(), text, this.snapText ?? null); this.snapText = text; }
    catch {
      // Written meanwhile by another copy, or there all along: read what is there and try once more.
      if (!this.active()) return;
      try {
        const now = await readTextFile(SNAPSHOT());
        if (!this.active()) return;
        await writeTextFile(SNAPSHOT(), text, now ?? null);
        this.snapText = text;
      } catch {}
    }
  }

  // The bars rise from nothing once, on the first figures after the dialog opens.
  rising(cx) {
    if (this.rise !== "wait") return;
    this.rise = "start";
    cx.timer.after(40, (cx) => { this.rise = "go"; cx.notify(); });
    cx.timer.after(40 + RISE_MS + 120, (cx) => { this.rise = "done"; cx.notify(); });
  }

  async collect(cx) {
    if (!this.active() || this.busy) return;
    this.busy = true;
    this.failed = null;
    cx.notify();
    let scan;
    try {
      scan = this.scan = startCollection(cx, this);
      this.triedAgents = scan.selection;
      const { pending, ready, checks, current, answers, others } = scan;
      // Reduce in one task, in machine order even if the local answer arrives last.
      // Keep compatible figures steady on refresh. On first load, group replies
      // that arrive together so we don't rebuild the charts for every machine.
      const preview = !this.matches(scan.on, scan.prefs);
      while (current() && (pending.size || ready.length)) {
        if (!ready.length) await scan.wait();
        if (!current()) return;
        if (preview && pending.size && !pending.has(null)) await cx.sleep(100);
        const tRun = Date.now();
        while (ready.length) {
          const { machine, r, error, expired } = ready.shift();
          if (!current()) return;
          const answer = parseAnswer(r, error, machine === null);
          answers.set(machine, answer);
          // A read the deadline ended brought no reply: its online check stays
          // unfinished, for Settings to call interrupted at its own deadline.
          if (!expired) checks.get(machine)?.(answer.doc?.limits);
          checks.delete(machine);
          await cx.sleep(0);
        }
        if (!current()) return;
        const local = answers.get(null);
        if (local?.error) { this.failed = local.error; return; }
        this.waiting = pending.size;
        if (!local || (pending.size && !preview)) { cx.notify(); continue; }
        const docs = [{ machine: null, doc: local.doc }];
        const status = others.map(({ name }) => {
          const answer = answers.get(name);
          if (!answer) return { name, pending: true };
          if (answer.doc) docs.push({ machine: name, doc: answer.doc });
          return { name, ok: Boolean(answer.doc), error: answer.error };
        });
        await this.showCollection(cx, scan, docs, status, tRun);
      }
    } catch (e) {
      this.failed = String(e?.message ?? e).split("\n")[0];
    } finally {
      scan?.stop();
      if (scan && !scan.current()) this.triedAgents = null;
      // A cancelled or failed preview cannot serve as a completed refresh.
      if (this.partial) {
        this.partial = false;
        this.snap = this.data = null;
        this.codexViews = {};
        this.memo = null;
        this.version++;
      }
      this.scan = null;
      this.waiting = 0;
      this.busy = false;
      if (this.active()) cx.notify();
    }
  }

  // Keep the snapshot's offline views intact. CLI readings live in shared
  // state and can change between collections, including from a sidebar poll.
  buildCodexViews(snap, prefs) {
    this.codexSig = JSON.stringify(prefs.codexSources);
    this.codexViews = {};
    if (!prefs.codexSources.length) return;
    // Before the first scan finishes, reconstruct the native windows from
    // the saved session reading, and the rows that split a linked reading
    // from those the snapshot kept. Never restore an old combined account.
    const w = snap.weeks.codex;
    const codex = this.data?.codex ?? (snap.codex && { ...snap.codex, weeks: w?.earlier,
      week: w?.end ? { pct: w.pct, resets: w.end, samples: w.samples, trail: w.readings, restarts: w.restarts } : null });
    const rows = this.data?.rows ?? digestRows(snap.codexRows, "codex");
    this.codexViews = this.codexViewsOf(codex, rows, snap.quotas ?? [], prefs, Date.now(), snap.at);
  }

  // Codex's views with its online readings (the files linked with them too), at `now`.
  codexViewsOf(codex, rows, quotas, prefs, now, snapshotAt = now) {
    if (!prefs.codexSources.length) return {};
    const files = quotas.filter(q => q.provider === "codex");
    return importedViews({ rows, codex }, [...files, ...prefs.codexSources], prefs, now, snapshotAt);
  }

  followCodex(cx) {
    const prefs = quotaPrefs(shared);
    if (!this.snap || this.codexPending || this.codexSig === JSON.stringify(prefs.codexSources)) return;
    this.codexPending = true;
    cx.spawn(async task => {
      await task.sleep(0);
      this.codexPending = false;
      // A cancelled preview drops its snapshot while this task sleeps.
      if (!this.snap) return;
      this.buildCodexViews(this.snap, quotaPrefs(shared));
      this.version++;
      this.shapes.clear();
      task.notify();
    });
  }

  matches(enabled, prefs) {
    return this.snap && JSON.stringify(this.snap.links ?? {}) === JSON.stringify(prefs.links)
      && (this.snap.agents ?? AGENT_IDS).join() === enabled.join();
  }

  async showCollection(cx, scan, docs, status, tRun) {
    const { current, on, prefs, rules, prices, withDevcontainers, t0 } = scan;
    const now = Date.now();
    const data = prepare(docs, now, rules, prices);
    await cx.sleep(0);
    if (!current()) return;
    // One view per agent with a weekly limit; the colors are claimed by the limit most in
    // danger first, then by the others' top projects: those that ate a point or more of it
    // (a limit at 1% would otherwise take colors from the range's biggest projects).
    // Copilot's limit is its month.
    const weeks = {};
    for (const id of QUOTA_AGENT_IDS) {
      if (on.includes(id) && (data[id] || id === "claude")) weeks[id] = weekView(data, now, id);
    }
    const quotas = docs[0].doc.quotas ?? [];
    const imports = importedViews(data, quotas, prefs, now);
    const online = prefs.copilotOnline && on.includes("copilot")
      ? docs.filter(({ doc }) => doc.limits?.copilotOnline)
        .map(({ doc, machine }) => ({ ...doc.limits.copilotOnline, machine })) : [];
    const accounts = onlineViews(data.copilot, online, prefs, now, data);
    await cx.sleep(0);
    if (!current()) return;
    // A reading linked to a built-in agent is drawn in that agent's place, with its projects:
    // the colors go by what is drawn. Codex's online readings are linked at each rebuild
    // (buildCodexViews()), from the rows kept in the snapshot.
    const linksCodex = on.includes("codex") && Object.values(prefs.links).includes("codex");
    const codexRows = linksCodex ? windowDigest(data.rows, "codex", now) : null;
    const linked = { ...imports, ...this.codexViewsOf(data.codex, data.rows, quotas, quotaPrefs(shared), now), ...accounts };
    const drawn = { ...weeks };
    for (const [id, w] of Object.entries(linked)) if (w.split && on.includes(id)) drawn[id] = w;
    const order = byDanger(Object.values(drawn).map((w) => ({ w, block: w.none ? null : limitBlock(w.pct, w.end, windowOf(w), now, prefs.schedule) })));
    const claims = [];
    for (const { w } of order) {
      const tops = w.none ? w.top : w.pts.filter(([, v]) => v >= 1).slice(0, TOP).map(([k]) => k);
      for (const k of tops) if (!claims.includes(k) && claims.length < COLORS) claims.push(k);
    }
    const ranges = {};
    for (const r of RANGES) {
      ranges[r.id] = rangeView(data, r.id, null, now, claims);
      await cx.sleep(0);
      if (!current()) return;
    }
    const year = yearView(data, now);
    const tReduce = Date.now();
    // The projects any part names, and nothing of the rows: the snapshot stays small.
    const used = new Set(claims);
    // A linked view is of another window once its reading expires (`fallbacks`).
    const views = [...Object.values(weeks), ...Object.values(linked).flatMap((w) => [w, ...(w.fallbacks ?? []).map((f) => f.view)])];
    for (const w of views) { for (const k of w.top ?? []) used.add(k); for (const [k] of w.pts ?? []) used.add(k); }
    for (const k of codexRows?.keys ?? []) used.add(k);
    for (const r of Object.values(ranges)) { for (const p of r.projects) used.add(p.key); for (const s of r.biggest) used.add(s.p); }
    const burn = data.hasRecent ? burning(data.recent, BURNING_MOST, Object.keys(drawn)) : null;
    for (const b of Object.values(burn ?? {})) for (const x of b.rows) used.add(x.p);
    const projects = {};
    for (const k of used) if (data.projects[k]) projects[k] = data.projects[k];
    // `took`: how long this collection's steps took, and the slowest draw since the dialog
    // opened, in ms. Only read by people.
    const took = { run: tRun - t0, parse: now - tRun, reduce: tReduce - now, rows: data.rows.length, render: this.drawMost };
    const lx = data.codex;
    // `agents`: the agents that were on (usage-agents.js), so the next open shows no other's.
    const snap = {
      v: SNAPSHOT_V, at: now, tz: data.tz, collectDevcontainers: withDevcontainers, agents: on, rules: rulesSig(rules, prices), weeks, claims,
      quotas, quotasAt: docs[0].doc.quotasAt, imports, online, scanAt: t0, cacheAt: docs[0].doc.cacheAt, accounts, links: prefs.links, claudeInstalled: docs[0].doc.claudeInstalled === true,
      codex: lx ? { at: lx.at, plan: lx.plan ?? null, primary: lx.primary ?? null, secondary: lx.secondary ?? null } : null,
      ...(codexRows && { codexRows }),
      ranges, year, projects, machines: status,
      blocked: data.blocked, docker: data.docker, hasTop: data.top.length > 0, recent: burn, took, folds: this.folds,
    };
    if (!current()) return;
    this.partial = status.some(m => m.pending);
    // A pending machine may still supply the filtered project.
    if (!this.partial && this.filter && !projects[this.filter]) {
      this.filter = null;
      this.hoverBar = null;
    }
    this.data = data;
    this.buildCodexViews(snap, quotaPrefs(shared));
    this.localTz = data.tz;
    this.cache = new Map(RANGES.map((r) => [`${r.id}|`, ranges[r.id]]));
    this.pending.clear();
    this.snap = snap;
    this.version++;
    this.shapes.clear();
    this.memo = null;
    this.linkSig = null;
    this.rising(cx);
    if (this.partial) { cx.notify(); return; }
    this.lastCollect = Date.now();
    publishLimits(snap);
    // The models it saw, for Agent Usage settings to list.
    const models = seenList(data.models);
    if (JSON.stringify(models) !== JSON.stringify(seenList(shared(SEEN)))) setShared(SEEN, models);
    took.size = JSON.stringify(snap).length;
    await this.save(snap);
  }

  // An agent switch, rule or price changed while the dialog was open. Collect under the new
  // settings once (a failing collection doesn't loop). Begun in a draw:
  // the task sleeps first, so its notify isn't refused.
  followSettings(cx, enabled) {
    const sig = rulesNow();
    // A failed collection isn't tried again for the same rules, but a later change to them is.
    if (sig !== this.rulesSeen) { this.rulesSeen = sig; this.rulesTried = null; }
    const retryRules = this.snap && (this.snap.rules ?? "[]") !== sig && this.rulesTried !== sig;
    const selection = currentKey(enabled);
    if (this.busy) {
      // Wake a read stranded on an old selection, outside the draw.
      const scan = this.scan;
      if (scan && (selection !== scan.selection || sig !== scan.sig)) {
        cx.spawn(async task => { await task.sleep(0); scan.cancel(); });
      }
      return;
    }
    if (!retryRules && this.triedAgents === selection) return;
    this.triedAgents = selection;
    this.rulesTried = sig;
    cx.spawn(async (cx) => { await cx.sleep(0); await this.collect(cx); });
  }

  // The figures of the range shown, for the filter; worked out in a task the first time.
  // A filter is only taken once the rows are here (toggle()), so it never shows unfiltered.
  ensure(cx) {
    const k = `${this.range}|${this.filter ?? ""}`;
    const v = this.cache.get(k);
    if (v) return v;
    if (!this.filter || !this.data) return this.snap?.ranges?.[this.range] ?? null;
    if (!this.pending.has(k)) {
      this.pending.add(k);
      const { range, filter, data } = this;
      cx.spawn(async (cx) => {
        await cx.sleep(0);
        if (!this.active() || data !== this.data) return;
        this.cache.set(k, rangeView(data, range, filter, data.now, this.snap.claims ?? []));
        this.pending.delete(k);
        cx.notify();
      });
    }
    return null;
  }

  // Which projects are open spaces. Only the live folders of a space's panes count, never the
  // space's own folder (where it was made, often another project's): a pane's folder belongs to
  // the project whose folder is it or holds it, the longest such one. Mod panes have none.
  // Worked out when the panes' folders change, never while drawing.
  relink(cx) {
    const sp = spaces(), pn = panes();
    const sig = `${this.version}|` + pn.map((p) => `${p.pane}\t${p.tab}\t${p.cwd ?? ""}`).join("\n");
    if (sig === this.linkSig || !this.snap) return;
    this.linkSig = sig;
    cx.spawn(async (cx) => {
      await cx.sleep(0);
      if (!this.active() || sig !== this.linkSig) return;
      const tabSpace = new Map();
      for (const s of sp) for (const t of s.tabs) tabSpace.set(t.id, s);
      const links = new Map();
      const paneProject = new Map();
      for (const p of pn) {
        const s = tabSpace.get(p.tab);
        if (!s || !p.cwd) continue;
        const k = this.projectOf(s.machine ?? null, p.cwd);
        if (!k) continue;
        paneProject.set(p.pane, k);
        if (!links.has(k)) links.set(k, s.id);
      }
      this.links = links;
      this.paneProject = paneProject;
      this.paint = null;
      cx.notify();
    });
  }

  // The project a folder belongs to: the longest project folder that is it or holds it.
  projectOf(machine, cwd) {
    let best = null, len = 0;
    // A Windows folder (C:\Users\me\app) is compared with "/" and without regard to case.
    const norm = (p) => (/^[a-z]:[\\/]/i.test(p) ? p.replace(/\\/g, "/").toLowerCase() : p);
    const dir = norm(cwd ?? "");
    for (const pr of Object.values(this.snap?.projects ?? {})) {
      if (!pr?.path || pr.key === SCRATCH_KEY || (pr.machine ?? null) !== machine) continue;
      const pp = norm(pr.path);
      if ((dir === pp || dir.startsWith(pp + "/")) && pp.length > len) { best = pr.key; len = pp.length; }
    }
    return best;
  }

  // The working Herdr agents by project: { key: [agent, ...] }, from their panes' folders.
  working() {
    const map = new Map();
    const pp = this.paneProject;
    if (!pp) return map;
    for (const a of agents()) {
      if (a.status !== "working") continue;
      const k = pp.get(a.pane);
      if (!k) continue;
      const l = map.get(k) ?? [];
      l.push(a);
      map.set(k, l);
    }
    return map;
  }

  // One color a project: the limits' claims first (the limit most in danger first), then the
  // shown range's own, from PALETTE in order. An open space's avatar color wins when it is no
  // green and not taken already.
  palette(rv) {
    const keys = (rv?.segKeys ?? this.snap?.claims ?? []).slice(0, COLORS);
    const sig = `${this.version}|${keys.join("|")}|${[...this.links].join(",")}`;
    if (this.paint?.key === sig) return this.paint.colors;
    const avatars = shared("space.colors") ?? {};
    const colors = new Map();
    const taken = new Set();
    for (const k of keys) {
      const id = this.links.get(k);
      const c = id ? avatars[id] : null;
      const hex = c ? (c.startsWith("#") ? c : MARK[c]) : null;
      if (hex && hex !== GREEN && !taken.has(hex)) { colors.set(k, hex); taken.add(hex); }
      else {
        const pick = PALETTE.find((x) => !taken.has(x));
        if (pick) { colors.set(k, pick); taken.add(pick); }
      }
    }
    this.paint = { key: sig, colors };
    return colors;
  }

  color(key, t) { return this.colors?.get(key) ?? t.dim; }

  // The project shown brighter than the rest: the one under the pointer, else the filter.
  lit() { return this.hoverProject ?? this.filter; }

  // Whether a band or a segment of `key` (null: the rest) is drawn in full.
  isLit(key) {
    const hl = this.lit();
    if (!hl) return true;
    if (key === null) return !this.colors?.has(hl);
    return key === hl;
  }

  hoverOn(key, cx, ruler = null) {
    if (this.hoverProject === key && this.hoverRuler === ruler) return;
    this.hoverProject = key; this.hoverRuler = ruler; cx.notify();
  }
  hoverOff(key, cx) {
    if (this.hoverProject !== key) return;
    this.hoverProject = null; this.hoverRuler = null; cx.notify();
  }

  // ---------------------------------------------------------------- names

  // Hide names: the whole window's mode, shared `names.hidden`, read while drawing; set only from a
  // click, a key or a command. A made-up name is a function of the real one (alias.js), so a
  // project has the same one here as its space has in the sidebar.
  hidden() { return shared("names.hidden") === true; }
  flipNames() { setShared("names.hidden", !this.hidden()); }
  name(key) {
    if (key === SCRATCH_KEY) return "Other folders";
    // A kept filter's project can be missing from a preview: it keeps the name it was chosen by.
    const real = this.snap?.projects?.[key]?.name ?? (key === this.filter ? this.filterName : null) ?? "";
    return this.hidden() ? alias.project(real) : real;
  }
  // This computer is named as its platform names it, and "This Mac" while there is no window to ask.
  machineName(m) {
    if (m === "" || m === null) return { windows: "This PC", linux: "This computer" }[app()?.platform] ?? "This Mac";
    return this.hidden() ? alias.machine(m) : m;
  }

  choose(id, cx) { this.range = id; this.hoverBar = null; cx.notify(); }

  // The folds kept in view.json, without the stale `machines` (the section header once folded).
  cleanFolds(f) {
    const out = {};
    for (const [k, v] of Object.entries(f ?? {})) if (v && k !== "machines") out[k] = true;
    return out;
  }

  // A group of Models or Machines folded or unfolded; kept in the snapshot's file (view.json).
  fold(id, cx) {
    const f = { ...this.folds };
    if (f[id]) delete f[id]; else f[id] = true;
    this.folds = f;
    cx.notify();
    if (!this.snap || this.partial || checking()) return;
    this.snap = { ...this.snap, folds: f };
    const snap = this.snap;
    cx.spawn(async () => { await this.save(snap); });
  }

  toggle(key, cx) {
    if (key !== null && !this.data) return;
    this.filter = this.filter === key ? null : key;
    this.filterName = this.snap?.projects?.[this.filter]?.name ?? null;
    this.hoverBar = null;
    cx.notify();
  }

  goTo(key) {
    const id = this.links.get(key);
    if (id) run("space.select", { id });
  }

  key(e, cx) {
    // Escape clears the project filter first, then closes the dialog: the dialog's own keyboard
    // handle keeps the key from Herdr, as in file-explorer' naming.js and confirm.js.
    if (e.key === "escape") {
      cx.stop_propagation();
      if (this.filter) { this.toggle(null, cx); return; }
      if (this.overlay) closeOverlay(this.overlay);
      return;
    }
    if (e.modifiers?.control || e.modifiers?.alt || e.modifiers?.platform || e.modifiers?.shift) return;
    const i = ["1", "2", "3", "4"].indexOf(e.key);
    if (i >= 0) { this.choose(RANGES[i].id, cx); cx.stop_propagation(); return; }
    if (e.key === "r") { cx.stop_propagation(); cx.spawn(async (cx) => this.collect(cx)); }
    if (e.key === "h") { cx.stop_propagation(); this.flipNames(); }
  }

  zoom() { return Number(settings()?.zoom) || 1; }

  // The verdict, the rulers and the default focus, at the snapshot's own moment: the chart is of
  // that moment too, so all say the same until the next collection.
  reading() {
    const prefs = quotaPrefs(shared);
    const key = `${this.version}|${JSON.stringify(prefs)}`;
    const wallTime = Date.now();
    if (this.memo?.key === key && wallTime < this.memo.expires) return this.memo;
    const s = this.snap;
    const now = s?.at ?? Date.now();
    const codex = this.codexSig === JSON.stringify(prefs.codexSources) ? this.codexViews : null;
    const weeks = { ...s?.weeks, ...s?.imports, ...codex, ...(prefs.copilotOnline && s?.accounts) };
    for (const id of Object.keys(weeks)) {
      if (id === "agy" && !prefs.online) { delete weeks[id]; continue; }
      weeks[id] = linkedViewAt(weeks[id], wallTime);
    }
    const ids = Object.keys(weeks);
    const lx = weeks.codex ? s?.codex : null;
    const verdicts = [];
    const rulers = [];
    const resets = new Map();
    let expires = Infinity;
    // Retire a quota at its actual reset.
    const current = (agent, reset) => {
      if (!(reset > 0)) return false;
      resets.set(agent, Math.max(reset, resets.get(agent) ?? 0));
      if (reset <= wallTime) return false;
      expires = Math.min(expires, reset);
      return true;
    };
    for (const agent of ids) {
      let w = weeks[agent];
      if (!w || !current(agent, w.end ?? w.stale) || w.none) continue;
      const forecastAt = w.now ?? now;
      const b = limitBlock(w.pct, w.end, windowOf(w), forecastAt, prefs.schedule);
      if (!b) continue;
      // Older snapshots could include an early import in the forecast too.
      if (b.scheduled || (w.start < b.start && w.windowStart == null)) {
        w = { ...w, ...chartForecast(b.time, b.pct, forecastAt, w.start, b.pace),
          scheduleKey: b.scheduled ? JSON.stringify(prefs.schedule) : null };
        weeks[agent] = w;
      }
      verdicts.push({ agent, level: b.level, ...verdict(displayName(agent), b, w.burst, forecastAt) });
      const pl = agent === "codex" ? plan(lx?.plan) : w.month && w.entitlement && (!w.source || w.tb != null) ? charge(w.entitlement, w.tb) : null;
      rulers.push({ id: `${agent}-week`, agent, week: true, name: windowName(agent, w), plan: pl, block: b, forecastAt, view: w });
    }
    // Free balances describe account usage across clients, independently of CLI session costs.
    for (const [agent, w] of Object.entries(weeks)) {
      if (!w?.free) continue;
      for (const [kind, type] of [["chat", "Chat"], ["completions", "Completions"]]) {
        const balance = w.free[kind];
        if (!balance || !current(agent, balance.resets)) continue;
        const b = limitBlock(balance.pct, balance.resets, balance.resets - balance.start, now, prefs.schedule);
        if (!b) continue;
        const label = `${displayName(agent)} ${type}`;
        const plan = `${amount(balance.remaining)} of ${commas(balance.entitlement)} remaining`;
        rulers.push({ id: `${agent}-${kind}`, agent, name: label, plan, block: b, balance });
        if (kind === "chat" && w.none) verdicts.push({ agent, level: b.level, at: balance.at, ...verdict(label, b, null, now) });
      }
    }
    // The shorter windows, when there is a reading of one.
    for (const [agent, w] of Object.entries(weeks)) {
      const fh = w?.fiveHour;
      if (fh?.pct == null || !current(agent, fh.resets)) continue;
      const ms = fh.windowMs ?? 5 * HOUR_MS;
      const forecastAt = w.shortForecastAt ?? now;
      const b = limitBlock(fh.pct, fh.resets, ms, forecastAt, prefs.schedule);
      const label = ms === 5 * HOUR_MS ? "5 hours" : dur(ms);
      if (b) rulers.push({ id: `${agent}-short`, agent, week: false, name: `${displayName(agent)} ${label}`, plan: null, block: b, forecastAt, windowMs: ms });
    }
    // Only the five-hour ruler can already be present through a linked import.
    const slots = [lx?.primary, lx?.secondary];
    const five = lx && !weeks.codex?.fiveHour && codexFiveHour(slots, wallTime);
    for (const x of slots) {
      if (x?.windowMinutes === 300 && x !== five) continue;
      if (!x || x.pct == null || !x.windowMinutes || x.windowMinutes >= 10080 || !current("codex", x.resets)) continue;
      const b = limitBlock(x.pct, x.resets, x.windowMinutes * 60_000, now, prefs.schedule);
      if (b) rulers.push({ id: `codex-${x.windowMinutes}`, agent: "codex", week: false, name: x.windowMinutes === 300 ? "Codex 5 hours" : `Codex ${dur(x.windowMinutes * 60_000)}`, plan: null, block: b, windowMs: x.windowMinutes * 60_000 });
    }
    const visible = id => prefs.hidden[id] !== true;
    const displayed = rulers.filter(r => visible(r.agent));
    const waiting = ids.filter(id => visible(id) && resets.get(id) <= wallTime);
    const allHidden = !displayed.length && !waiting.length && resets.size > 0;
    for (const id of ids) if (!visible(id)) delete weeks[id];
    const worst = byDanger(displayed.filter(r => r.week))[0]?.agent ?? Object.keys(weeks)[0] ?? "claude";
    this.memo = { key, expires, verdicts: verdicts.filter(v => visible(v.agent)), rulers: displayed, waiting, worst, weeks, allHidden };
    return this.memo;
  }

  // The weekly limit the chart shows.
  focused() {
    const w = this.reading().weeks;
    if (this.focus && w[this.focus] && this.weekly().includes(this.focus)) return this.focus;
    return this.reading().worst;
  }

  // How old Claude's reading is (or another agent's), in ms (null without one).
  age(agent = "claude") { const at = this.reading().weeks[agent]?.at; return at ? Date.now() - at : null; }

  // ---------------------------------------------------------------- header

  async settingsInstalled() {
    const dir = `${appHome()}/mods/${SETTINGS_MOD}`;
    try {
      return (await readTextFile(dir + "/mod.json")) != null && (await readTextFile(dir + "/settings.js")) != null
        && (await readTextFile(dir + "/usage-mode.js")) != null
        && (await readTextFile(dir + "/settings-forecast.js")) != null;
    } catch { return false; }
  }

  openSettings(tab = "subscriptions", target = {}) {
    this.settingsOpened = true;
    const mod = this.hasSettings ? SETTINGS_MOD : "agent-usage";
    const route = this.hasSettings ? { section: "usage" } : { role: "settings" };
    openOverlay({ mod, kind: "dialog", width: 880, props: { ...route, tab, ...target } });
  }

  header(t) {
    const now = Date.now();
    const s = this.snap;
    const working = agents().filter((a) => a.status === "working").length;
    const el = h_flex().flex_none().h(HEAD_H).px(PAD).gap(14).items_center()
      .child(div().text_size(SECTION).font_semibold().child("Agent Usage"));
    if (working > 0) {
      el.child(h_flex().gap(7).items_center().text_size(BODY).text_color(t.muted)
        .child(div().size(6).rounded(3).flex_none().bg(t.working).loop("opacity", { from: 0.25, to: 1, period: 1600 }))
        .child(div().child(`${working} ${working === 1 ? "agent" : "agents"} working`)));
    }
    el.child(div().flex_1());
    const setup = s?.claudeInstalled && !s.weeks.claude?.at && !s.imports?.claude && !quotaPrefs(shared).hidden.claude;
    if (setup) {
      el.child(div().id("usage-setup-claude").tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).px(7).py(3).rounded(4).cursor_pointer().text_size(LABEL)
        .text_color(t.accent).hover(st => st.bg(t.hover))
        .on_click(() => this.openSettings("subscriptions", { setup: "claude" })).child("Set up Claude"));
    }
    el.child(h_flex().id("usage-settings-button").tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).items_center().gap(5).px(7).py(4).rounded(4).cursor_pointer()
      .text_size(LABEL).text_color(t.muted).hover(st => st.bg(t.hover).text_color(t.foreground))
      .on_click(() => this.openSettings())
      .child(svg("mods/omarchy-chrome/settings.svg").size(14)).child("Settings"));
    const hidden = this.hidden();
    el.child(div().id("usage-names").tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).px(7).py(3).rounded(4).cursor_pointer().text_size(LABEL).text_color(hidden ? t.foreground : t.muted)
      .when(hidden, (d) => d.bg(t.selected))
      .hover((st) => st.bg(t.hover).text_color(t.foreground))
      .on_click(() => this.flipNames())
      .child(hidden ? "Show names" : "Hide names"));
    const progress = this.waiting ? `waiting for ${this.waiting} ${this.waiting === 1 ? "machine" : "machines"}…` : "";
    const age = s ? `updated ${ago(s.at, now)}` : this.busy ? "reading…" : "";
    el.child(div().text_size(LABEL).text_color(t.muted).child(this.partial ? `Partial · ${progress || "updating…"}` : progress || age))
      .child(h_flex().id("usage-refresh").tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).gap(5).items_center().px(5).py(3).ml(-8).rounded(4).cursor_pointer().text_color(t.muted)
        .hover((st) => st.bg(t.hover).text_color(t.foreground))
        .on_click((_e, cx) => cx.spawn(async (cx) => this.collect(cx)))
        .child(this.busy ? svg(SPINNER).size(13).spin(900) : svg("mods/agent-usage/refresh.svg").size(13))
        .child(div().text_size(LABEL).text_color(t.dim).child("R")));
    // Closes the dialog, as Escape does once no project filter is on.
    if (this.overlay) {
      el.child(div().id("usage-close").tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).accessibility_label("Close Agent Usage").p(4).ml(-6).rounded(4).cursor_pointer().text_color(t.muted)
        .hover((st) => st.bg(t.hover).text_color(t.foreground))
        .on_click((_e, cx) => { cx.stop_propagation(); closeOverlay(this.overlay); })
        .child(svg("mods/omarchy-chrome/x.svg").size(14)));
    }
    return el;
  }

  // ---------------------------------------------------------------- the verdict

  headline(t, lay) {
    const notes = this.reading().verdicts;
    const row = (lay.stackNotes ? v_flex() : h_flex()).flex_none().min_h(lay.headlineH)
      .px(PAD).pt(6).pb(10).gap(lay.stackNotes ? 8 : CHART_GAP)
      // Side by side their second lines wrap differently: top-aligned, the titles stay level.
      .when(!lay.stackNotes, (d) => d.items_start());
    // One size for every forecast: the largest that keeps the longest on one line in its column,
    // measured as if it had at least HEADLINE_ROOM characters, so a longer one still fits.
    const n = Math.max(1, notes.length);
    const inner = lay.W - 2 * PAD;
    const room = (lay.stackNotes ? inner : (inner - (n - 1) * CHART_GAP) / n) - 13;
    const longest = Math.max(HEADLINE_ROOM, ...notes.map((v) => v.one.length));
    const size = Math.max(HEADLINE_MIN, Math.min(lay.stackNotes ? 19 : HEADLINE, Math.floor(room / (longest * 0.56))));
    const draw = (v) => {
      // A verdict from a reading of its own (Copilot Free's Chat balance) is as old as that reading.
      const stale = (v.agent !== "codex" || this.reading().weeks[v.agent]?.source) && ((v.at ? Date.now() - v.at : this.age(v.agent)) ?? 0) > STALE_DIM;
      const note = h_flex().min_w(0).gap(10)
        .child(div().w(3).flex_none().self_stretch().rounded(1.5).bg(stale ? t.dim : levelColor(v.level, t)))
        .child(v_flex().flex_1().min_w(0).gap(3)
          .child(div().text_size(size).line_height(1.15).font_semibold().text_color(stale ? t.dim : t.foreground).child(v.one))
          .when(Boolean(v.two), (d) => d.child(div().text_size(BODY).text_color(stale ? t.dim : t.muted).child(v.two))));
      return lay.stackNotes ? note : note.flex_1();
    };
    return row.children(notes.map(draw));
  }

  // ---------------------------------------------------------------- the rulers

  rulers(t) {
    const el = v_flex().id("usage-rulers").flex_none().px(PAD)
      .on_size_change((size, cx) => {
        const w = size.width / this.zoom() - 2 * PAD;
        if (Math.abs((this.rulerW ?? 0) - w) > 1) { this.rulerW = w; cx.notify(); }
      });
    if (!this.snap) return this.failed ? el : el.pb(12).child(div().text_color(t.muted).child("Reading transcripts…"));
    const { rulers, waiting, allHidden } = this.reading();
    if (!rulers.length && !waiting.length) {
      return el.child(h_flex().h(NAME_H + 12).items_center().gap(10).text_size(BODY).text_color(t.muted)
        .child(allHidden ? "Limits hidden" : "No limit reading yet")
        .child(div().id("manage-subscriptions").text_color(t.accent).cursor_pointer().hover(st => st.underline())
          .tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent))
          .on_click(() => this.openSettings("subscriptions")).child("Manage subscriptions")));
    }
    const W = this.rulerW;
    const half = W ? (W - PAIR_GAP) / 2 : null;
    this.rulerRows(W).forEach((row, i) => {
      let line;
      if (row.length === 1) line = this.ruler(t, row[0], W);
      else {
        // One reading's age is said once a row: Copilot Free's two balances come from one reading.
        const said = (r) => (r.balance ? ago(r.balance.at, Date.now()) : null);
        const once = said(row[0]) !== null && said(row[0]) === said(row[1]);
        line = h_flex().flex_none().items_start()
          .child(this.ruler(t, row[0], half))
          .child(this.ruler(t, row[1], half, once).ml(PAIR_GAP));
      }
      el.child(line.when(i > 0, (d) => d.mt(RULER_GAP)));
    });
    for (const agent of waiting) el.child(this.quotaRow(t, agent, "Awaiting reading"));
    return el;
  }

  // The rulers in rows: each agent's together, in the order of its first (a week, then its shorter
  // window; Copilot Free's Chat, then Completions), two to a row while each has PAIR_MIN px.
  rulerRows(W) {
    const by = new Map();
    for (const r of this.reading().rulers) {
      if (!by.has(r.agent)) by.set(r.agent, []);
      by.get(r.agent).push(r);
    }
    const width = W ?? (this.dims?.width ?? 1280) - 2 * PAD;
    const step = (width - PAIR_GAP) / 2 >= PAIR_MIN ? 2 : 1;
    const rows = [];
    for (const list of by.values()) for (let i = 0; i < list.length; i += step) rows.push(list.slice(i, i + step));
    return rows;
  }

  quotaRow(t, agent, text) {
    return h_flex().h(NAME_H).flex_none().gap(7).items_center().text_size(BODY)
      .child(agentIcon(agent, 15)).child(displayName(agent)).child(div().text_color(t.muted).child(text));
  }

  // One limit: its name and where it stands; the bar (what each project ate, what this pace will
  // burn, what is spare, and today's even pace); the ruler of its days. W is its width; `quiet`
  // leaves out how old its reading is, when the ruler beside it says it.
  ruler(t, r, W, quiet = false) {
    const b = r.block;
    const now = r.forecastAt ?? this.snap.at;
    // Claude's and Copilot's readings are not their own use's: old ones say so, and Copilot's
    // always says how old it is.
    const view = this.reading().weeks[r.agent];
    const source = r.week || r.balance ? r.balance?.source ?? view.source
      : r.id === `${r.agent}-short` ? view.shortSource : null;
    const readAt = r.balance?.at ?? (r.week ? view.at : view.shortAt ?? view.at);
    const age = !readAt || (r.agent === "codex" && !source) ? null : Date.now() - readAt;
    const stale = age !== null && (age > STALE_SAY || r.agent === "copilot");
    const dim = age !== null && age > STALE_DIM;
    const p = b.pace;
    const tone = levelColor(b.level, t);
    const out = p?.state === "out";
    const dryTime = p?.runsOutAt ? dryAt(p.runsOutAt) : null;
    const end = out ? 100 : Math.min(100, p?.projected ?? b.pct);
    // Row 1: the name, the plan; where it stands.
    // Narrow, the plan gives way first (whole in its tooltip), and nothing draws past the ruler.
    const row1 = h_flex().h(NAME_H).flex_none().gap(10).items_center().overflow_hidden().text_color(dim ? t.dim : t.foreground)
      .when(Boolean(W), (d) => d.w(W))
      .child(h_flex().flex_none().gap(7).items_center().child(agentIcon(r.agent, 15)).child(div().text_size(SECTION).font_semibold().whitespace_nowrap()
        .when(Boolean(source), el => el.id(`quota-title-${r.id}`).max_w(Math.max(100, (W ?? 600) * 0.32)).truncate().tooltip(r.name)).child(r.name)))
      .when(Boolean(r.plan), (d) => d.child(div().id(`usage-plan-${r.id}`).min_w(0).truncate().text_size(BODY).text_color(t.dim).tooltip(r.plan).child(r.plan)))
      .child(div().flex_1());
    if (quiet) {
      // The ruler beside it says how old the reading is.
    } else if (source) {
      row1.child(div().id(`usage-read-${r.id}`).min_w(0).truncate().text_size(LABEL).text_color(t.dim)
        .tooltip(`Account quota from ${source}, read ${ago(readAt, Date.now())}. ${r.week && view.split ? "Its projects are those of the sessions on record: use from other apps shows under them." : "Project usage is tracked separately."}`)
        .child(`${source} · ${ago(readAt, Date.now())}`));
    } else if (stale && r.agent === "copilot") {
      const at = r.balance?.at ?? this.snap.weeks.copilot.at;
      const host = hostName(view.cacheMachine, this.hidden());
      const info = r.balance ? BALANCE_READ : sharedQuota(this.snap.weeks.copilot.tb);
      row1.child(div().min_w(0).truncate().id(`usage-read-${r.id}`).text_size(LABEL).text_color(t.dim)
        .tooltip(`${host} · ${info}`).child(`${view.cacheMachine ? host + " · " : ""}read ${ago(at, Date.now())}`));
    } else if (stale) {
      const at = readAt;
      row1.child(div().flex_none().whitespace_nowrap().text_size(LABEL).text_color(t.dim).child(`at ${Date.now() - at > 86_400_000 ? `${short(at)} ` : ""}${clock(at)}`));
    }
    row1.child(div().flex_none().whitespace_nowrap().text_size(BODY).text_color(dim ? t.dim : t.muted).child(out ? "dry" : paceWords(b)));
    row1.child(div().flex_none().whitespace_nowrap().font_family(MONO).text_size(FIGURE).font_semibold().child(`${Math.round(b.pct)}%`));
    // What can't stand in the bar stands here, after the percentage.
    const x = (v) => Math.max(0, Math.min(100, v)) / 100 * (W ?? 0);
    const dryWords = dryTime ? `dry ${whenShort(dryTime, now)}` : null;
    const endWords = !out && !dryTime && p ? `ends at ${Math.round(p.projected)}%` : null;
    const hatchW = x(end) - x(b.pct);
    const dryInside = dryWords && hatchW >= textW(dryWords, LABEL) + 16;
    const endInside = endWords && (W ?? 0) - x(end) >= textW(endWords, LABEL) + 10;
    if (dryWords && !dryInside) row1.child(div().flex_none().whitespace_nowrap().text_size(BODY).text_color(dim ? t.dim : tone).child(dryWords));
    if (endWords && !endInside && W) row1.child(div().flex_none().whitespace_nowrap().text_size(BODY).text_color(t.muted).child(endWords));
    row1.child(div().flex_none().whitespace_nowrap().text_size(BODY).text_color(dim ? t.dim : t.muted).child(out ? `until ${whenShort(b.resets, now)}` : `resets ${whenShort(b.resets, now)}`));
    const el = v_flex().id(`usage-ruler-${r.id}`).flex_none().cursor_pointer()
      .on_click((_e, cx) => { this.focus = r.agent; cx.notify(); })
      .child(row1);
    if (!W) return el.child(div().h(BAR_H + TICKS_H));
    // Row 2: the bar.
    const bar = div().relative().mt(3).w(W).h(BAR_H).flex_none().rounded(4).bg(t.hover);
    let at = 0;
    const segs = [];
    if (r.week && r.view?.pts && (!r.view.source || r.view.split)) {
      // The colored projects in the order of the points they ate, then the rest.
      let rest = r.view.ptsRest ?? 0;
      for (const [k, v] of r.view.pts) { if (this.colors?.has(k)) segs.push([k, v]); else rest += v; }
      const sum = segs.reduce((a, s) => a + s[1], 0) + rest;
      // The points are worked out from the weight: scaled to the reading drawn.
      const f = sum > 0 ? b.pct / sum : 0;
      for (const s of segs) s[1] *= f;
      if (rest * f > 0.05) segs.push([null, rest * f]);
    } else segs.push([undefined, b.pct]);
    segs.forEach(([k, v], i) => {
      const w0 = x(at), w1 = x(at + v);
      at += v;
      if (w1 - w0 < 0.5) return;
      const lit = k === undefined || this.isLit(k);
      const c = k === undefined ? t.muted : k === null ? t.dim : this.color(k, t);
      const seg = div().id(`usage-rs-${r.id}-${i}`).absolute().left(w0).top(0).w(w1 - w0).h(BAR_H)
        .bg(dim ? t.dim : fade(c, lit ? 1 : 0.3)).border_r(2).border_color(t.popover)
        .when(i === 0, (d) => d.rounded_l(4));
      if (k !== undefined) seg.on_hover((on, cx) => (on ? this.hoverOn(k, cx, r.id) : this.hoverOff(k, cx)));
      // A segment wide enough carries its name and points.
      if (k !== undefined) {
        const nm = k === null ? "other" : this.name(k);
        const pts = String(Math.round(v));
        if (w1 - w0 - 2 >= textW(nm, LABEL) + pts.length * 7.5 + 16) {
          seg.child(h_flex().size_full().px(7).gap(5).items_center().text_size(LABEL).line_height(1).text_color(t.popover)
            .child(div().min_w(0).truncate().font_semibold().child(nm))
            .child(div().font_family(MONO).child(pts)));
        }
      }
      bar.child(seg);
    });
    // What this pace burns: hatched, from the reading to where it ends; to the end when it runs
    // dry first.
    if (!out && hatchW >= 2) {
      const hc = dim ? t.dim : b.level === "ok" ? (r.week ? t.muted : t.dim) : tone;
      const cut = end >= 100 ? 3 : 0;
      const hp = this.shape(`hatch|${Math.round(hatchW)}|${cut}`, () => rect(Math.round(hatchW), BAR_H, cut));
      const hatch = div().absolute().left(x(b.pct)).top(0).w(Math.round(hatchW)).h(BAR_H);
      if (hp) hatch.child(window.paint_path(hp, Background.pattern_slash(fade(hc, 0.75), 1.5, 6)).absolute().top(0).left(0).size_full());
      bar.child(hatch);
      if (dryInside) {
        bar.child(div().absolute().right(8).top(1).px(5).h(BAR_H - 2).rounded(3).bg(t.popover).flex().items_center()
          .text_size(LABEL).line_height(1).text_color(dim ? t.dim : tone).whitespace_nowrap().child(dryWords));
      }
    }
    if (endInside) {
      bar.child(div().absolute().left(x(end) + 6).top(0).h(BAR_H).flex().items_center()
        .text_size(LABEL).text_color(t.muted).whitespace_nowrap().child(endWords));
    }
    // Where today is: the even pace.
    bar.child(div().absolute().left(x(b.even) - 1).top(-3).w(2).h(BAR_H + 6).bg(dim ? t.dim : t.foreground));
    // The hovered segment's chip, above the bar.
    if (this.hoverRuler === r.id && this.hoverProject && r.week) {
      const k = this.hoverProject;
      let a0 = 0, v0 = null;
      for (const [sk, sv] of segs) { if (sk === k) { v0 = sv; break; } a0 += sv; }
      if (v0 !== null) {
        const words = `${this.name(k)}  ${Math.round(v0)} ${Math.round(v0) === 1 ? "point" : "points"}`;
        const cw = textW(words, LABEL) + 16;
        const cxp = Math.max(0, Math.min(W - cw, x(a0 + v0 / 2) - cw / 2));
        bar.child(div().absolute().left(cxp).top(-24).h(20).px(7).rounded(4).bg(t.popover).border(1).border_color(t.border)
          .flex().items_center().text_size(LABEL).whitespace_nowrap().child(words));
      }
    }
    el.child(bar);
    // Row 3: the days (or hours) of the window, where each starts on the even pace's scale.
    el.child(this.ticks(t, r, W, now));
    return el;
  }

  ticks(t, r, W, now) {
    const b = r.block;
    const el = div().relative().w(W).h(TICKS_H).flex_none().mt(3);
    const start = b.start, end = b.resets;
    if ((r.week || r.balance) && b.time) {
      const month = Boolean(r.balance || r.view?.month);
      const at = (ms) => b.time.even(ms) / 100 * W;
      const today = localMidnight(now);
      for (let d = localMidnight(start); d < end; d = nextLocalMidnight(d)) {
        const a = Math.max(d, start), e = Math.min(nextLocalMidnight(d), end);
        if (d > start) el.child(div().absolute().left(at(d)).top(0).w(1).h(4).bg(t.border));
        // A month names its Mondays by their date.
        if (month ? new Date(d + 12 * HOUR_MS).getDay() !== 1 || W - at(a) < 40 : at(e) - at(a) < 26) continue;
        el.child(div().absolute().left(at(a) + 4).top(1).text_size(LABEL - 1).text_color(d === today ? t.foreground : t.dim).whitespace_nowrap().child(month ? date(d + 12 * HOUR_MS) : short(d + 12 * HOUR_MS)));
      }
    } else {
      // A short window: by the clock, a tick each hour.
      const span = end - start;
      const at = (ms) => (ms - start) / span * W;
      const nowH = Math.floor(now / HOUR_MS) * HOUR_MS;
      for (let h = Math.ceil(start / HOUR_MS) * HOUR_MS; h < end; h += HOUR_MS) {
        el.child(div().absolute().left(at(h)).top(0).w(1).h(4).bg(t.border));
        if (at(Math.min(h + HOUR_MS, end)) - at(h) >= 40) el.child(div().absolute().left(at(h) + 4).top(1).text_size(LABEL - 1).font_family(MONO).text_color(h === nowH ? t.foreground : t.dim).child(clock(h)));
      }
    }
    return el;
  }

  // ---------------------------------------------------------------- the chart

  // x and y of the chart, for its size.
  scales(w, size) {
    const x0 = AXIS_W, x1 = Math.max(x0 + 10, size.width - CHART_R);
    const y0 = CHART_T, y1 = Math.max(y0 + 10, size.height - AXIS_B);
    const x = (ms) => x0 + (ms - w.start) / (w.end - w.start) * (x1 - x0);
    const y = (v) => y1 - Math.max(0, Math.min(100, v)) / 100 * (y1 - y0);
    return { x0, x1, y0, y1, x, y };
  }

  // A shape made once for its key, in a task: null until it is there.
  shape(key, build) {
    const s = this.shapes.get(key);
    if (s !== undefined) return s;
    this.wanted.set(key, build);
    return null;
  }

  // Makes the shapes the last draw asked for, a few at a time, then draws again.
  build(cx) {
    if (!this.wanted.size || this.building) return;
    const jobs = [...this.wanted];
    this.wanted.clear();
    this.building = true;
    cx.spawn(async (cx) => {
      await cx.sleep(0);
      try {
        for (const [k, f] of jobs) {
          if (!this.active()) return;
          if (!this.shapes.has(k)) this.shapes.set(k, f());
          await cx.sleep(0);
        }
        if (this.shapes.size > 600) this.shapes.clear();
      } finally {
        this.building = false;
        cx.notify();
      }
    });
  }

  // The chart's shapes, made once for a data version, a limit and a size: making them on every
  // draw fills the memory all mods share.
  chartPaths(w, size) {
    return this.shape(`chart|${this.version}|${w.agent}|${w.end}|${w.scheduleKey ?? ""}|${Math.round(size.width)}|${Math.round(size.height)}`, () => this.chartShapes(w, size));
  }

  chartShapes(w, size) {
    const { x0, x1, y0, y1, y, x } = this.scales(w, size);
    const line = (pts, width, dash) => {
      const b = PathBuilder.stroke(width).move_to(pts[0][0], pts[0][1]);
      for (let i = 1; i < pts.length; i++) b.line_to(pts[i][0], pts[i][1]);
      if (dash) b.dash_array(dash);
      return b.build();
    };
    const xs = w.times.map(x);
    const bands = w.tops.map((top, b) => {
      const pts = top.map((v, i) => [xs[i], y(v)]);
      const under = b === 0 ? top.map((_v, i) => [xs[i], y(0)]) : w.tops[b - 1].map((v, i) => [xs[i], y(v)]);
      for (let i = under.length - 1; i >= 0; i--) pts.push(under[i]);
      return PathBuilder.fill().add_polygon(pts, true).build();
    });
    const last = w.tops[w.tops.length - 1];
    const grid = PathBuilder.stroke(1);
    for (const v of [25, 50, 75]) grid.move_to(x0, y(v) + 0.5).line_to(x1, y(v) + 0.5);
    const dryT = w.pace?.runsOutAt ? dryAt(w.pace.runsOutAt) : null;
    const dry = dryT !== null ? x(dryT) : null;
    // A burst: a steeper line from now to where the last hour's rate would run dry.
    const bu = w.burst && w.burst.runsOutAt > w.now && w.burst.runsOutAt < w.end ? w.burst : null;
    return {
      bands,
      top: line(last.map((v, i) => [xs[i], y(v)]), 1.5),
      even: line(w.even.map(([t, v]) => [x(t), y(v)]), 1),
      projection: w.projection && w.projection.length > 1 ? line(w.projection.map(([t, v]) => [x(t), y(v)]), 1.5, [4, 3]) : null,
      burst: bu ? line([[x(w.now), y(last[last.length - 1])], [x(bu.runsOutAt), y(100)]], 1.5, [2, 3]) : null,
      hundred: line([[x0, y(100) + 0.5], [x1, y(100) + 0.5]], 1, [2, 3]),
      grid: grid.build(),
      dry: dry !== null ? line([[dry + 0.5, y0], [dry + 0.5, y1]], 1, [3, 3]) : null,
      // The dry stretch, hatched lightly, to rhyme with the rulers.
      dryArea: dry !== null && x1 - dry > 1 ? rect(x1 - dry, y1 - y0, 0) : null,
    };
  }

  // The limits with a reading, Claude first, then Codex, then Copilot's month.
  weekly() {
    return this.reading().rulers.filter((r) => r.week).map((r) => r.agent);
  }

  // The switch of the weekly limits, when the charts take turns (narrow).
  switcher(t) {
    const el = h_flex().gap(16).items_center().text_size(BODY);
    const list = this.weekly();
    const f = list.includes(this.focused()) ? this.focused() : list[0];
    const label = id => windowName(id, this.reading().weeks[id]);
    const required = list.reduce((width, id) => width + textW(label(id), BODY) + 40, 260);
    if (required > (this.dims?.width ?? 1280)) {
      const i = list.indexOf(f);
      const step = (n, arrow) => div().id(`usage-chart-${n}`).cursor_pointer().px(5).text_size(18)
        .tab_index(0).role("button").accessibility_label(n < 0 ? "Previous chart" : "Next chart")
        .focus(st => st.border_1().border_color(t.accent))
        .hover(st => st.text_color(t.accent)).on_click((_e, cx) => {
          this.focus = list[(i + n + list.length) % list.length];
          cx.notify();
        }).child(arrow);
      return el.min_w(0).child(step(-1, "‹")).child(agentIcon(f, 14))
        .child(div().min_w(0).truncate().id("current-chart").tooltip(label(f)).child(label(f)))
        .child(div().text_color(t.dim).child(`${i + 1} / ${list.length}`)).child(step(1, "›"));
    }
    for (const agent of list) {
      const on = agent === f;
      el.child(h_flex().id(`usage-focus-${agent}`).gap(7).items_center().cursor_pointer().text_color(on ? t.foreground : t.muted)
        .tab_index(0).role("button").accessibility_label(label(agent)).focus(st => st.border_1().border_color(t.accent))
        .when(on, (d) => d.font_semibold())
        .when(!on, (d) => d.hover((st) => st.text_color(t.foreground)))
        .on_click((_e, cx) => { this.focus = agent; cx.notify(); })
        .child(agentIcon(agent, 14))
        .child(div().child(windowName(agent, this.reading().weeks[agent]))));
    }
    return el;
  }

  // A line of words where a chart would be.
  // The chart row: one column per weekly limit, side by side, of equal widths; when narrow, the
  // limit in focus alone, with the switch.
  charts(t, lay) {
    const row = h_flex().flex_none().mt(14).mb(12).px(PAD).gap(CHART_GAP).items_start();
    const list = this.weekly();
    const shown = lay.wide ? list : [list.includes(this.focused()) ? this.focused() : list[0]];
    const tabs = !lay.wide && list.length > 1;
    shown.forEach((agent, i) => row.child(this.column(t, agent, lay, tabs, i === shown.length - 1)));
    return row;
  }

  // One weekly limit: its title (or the switch), its chart, its Burning now. `last`: the column
  // at the right, which carries the note on breaks.
  column(t, agent, lay, tabs, last) {
    const title = h_flex().flex_none().h(CHART_TITLE).mb(6).gap(8).items_center()
      .child(tabs ? this.switcher(t) : h_flex().min_w(0).gap(7).items_center().text_size(BODY).font_semibold()
        .child(agentIcon(agent, 14)).child(div().min_w(0).truncate().child(windowName(agent, this.reading().weeks[agent]))))
      .child(div().flex_1());
    if (last) {
      const w = this.reading().weeks[agent];
      const hint = w.scheduleKey ? "Shaded hours are breaks" : "shaded: 00–08, not counted";
      if (w.even.some((point, i) => i && point[1] === w.even[i - 1][1])) {
        title.child(div().text_size(LABEL).text_color(t.dim).whitespace_nowrap().child(hint));
      }
    }
    return v_flex().flex_1().min_w(0)
      .child(title)
      .child(this.week(t, agent, lay.chart))
      .child(this.side(t, agent, lay.burn));
  }

  // An agent's weekly chart, `height` px tall and as wide as its column.
  week(t, agent, height) {
    const box = div().id(`usage-chart-${agent}`).w_full().h(height).flex_none().relative()
      .on_size_change((size, cx) => {
        const z = this.zoom();
        const was = this.sizes[agent];
        const next = { width: size.width / z, height: size.height / z };
        if (!was || Math.abs(was.width - next.width) > 0.5 || Math.abs(was.height - next.height) > 0.5) { this.sizes[agent] = next; cx.notify(); }
      });
    const w = this.reading().weeks[agent];
    const size = this.sizes[agent];
    if (!w || w.none || !size) return box;
    const { x0, x1, y0, y1, x, y } = this.scales(w, size);
    const p = this.chartPaths(w, size);
    if (!p) return box;
    const now = w.now;
    const level = w.verdict?.level ?? "ok";
    const tone = levelColor(level, t);
    const full = (path, color) => window.paint_path(path, color).absolute().top(0).left(0).size_full();
    const last = w.tops[w.tops.length - 1];
    const usedNow = last[last.length - 1];
    // Flat stretches of the even line are the breaks, including whole days off.
    for (let i = 1; i < w.even.length; i++) {
      const [a, before] = w.even[i - 1], [b, after] = w.even[i];
      if (before !== after) continue;
      if (b > a) box.child(div().absolute().left(x(a)).top(y0).w(Math.max(1, x(b) - x(a))).h(y1 - y0).bg(fade(t.hover, 0.5)));
    }
    // The dry stretch: from the moment the projection reaches 100% (to the half hour) to the reset.
    const dryTime = w.pace?.runsOutAt ? dryAt(w.pace.runsOutAt) : null;
    if (dryTime && p.dryArea) {
      box.child(div().absolute().left(x(dryTime)).top(y0).w(x1 - x(dryTime)).h(y1 - y0)
        .child(window.paint_path(p.dryArea, Background.pattern_slash(fade(tone, 0.22), 1, 7)).absolute().top(0).left(0).size_full()));
    }
    if (p.dry) box.child(full(p.dry, fade(tone, 0.7)));
    // The grid: 25, 50, 75 faint, 100 dashed, 0 a hairline; a tick and a day name at each midnight.
    box.child(full(p.grid, fade(t.border, 0.6)));
    box.child(full(p.hundred, t.border));
    box.child(div().absolute().left(x0).top(y1).w(x1 - x0).h(1).bg(t.border));
    const axis = (v, text) => box.child(div().absolute().left(0).top(y(v) - 8).w(AXIS_W - 8).whitespace_nowrap().text_right().text_size(LABEL).text_color(t.dim).font_family(MONO).child(text));
    axis(100, "100%");
    axis(50, "50%");
    for (let d = nextLocalMidnight(w.start); d <= w.end; d = nextLocalMidnight(d)) {
      box.child(div().absolute().left(x(d)).top(y1).w(1).h(5).bg(t.border));
    }
    // The day names; a month's Mondays, by their date.
    for (let d = localMidnight(w.start); d < w.end; d = nextLocalMidnight(d)) {
      const a = Math.max(d, w.start);
      if (w.month ? new Date(d + 12 * HOUR_MS).getDay() !== 1 || x1 - x(a) < 40 : x(Math.min(nextLocalMidnight(d), w.end)) - x(a) < 28) continue;
      box.child(div().absolute().left(x(a) + 4).top(y1 + 4).text_size(LABEL).text_color(t.dim).whitespace_nowrap().child(w.month ? date(d + 12 * HOUR_MS) : short(d + 12 * HOUR_MS)));
    }
    // Used so far, by project, then its edge; the even pace; the projection and a burst. Quieter
    // than the rulers.
    const order = [...w.top, null];
    p.bands.forEach((band, b) => {
      const key = order[b];
      const lit = this.isLit(key);
      const own = key && this.colors?.has(key) ? this.color(key, t) : t.dim;
      const fill = Background.solid(lit ? own : t.dim).opacity(lit ? (key ? 0.55 : 0.4) : 0.15);
      box.child(full(band, fill));
    });
    box.child(full(p.even, t.muted));
    if (p.projection) box.child(full(p.projection, tone));
    if (p.burst) box.child(full(p.burst, fade(tone, 0.5)));
    box.child(full(p.top, t.foreground));
    // The lines' names at their right ends. "heading for" sits above the projection's end ("pace"
    // is the even line's word only: see verdict() in limits.js).
    const rects = [];
    if (w.projection && w.projection.length > 1) {
      const [te, ve] = w.projection[w.projection.length - 1];
      const ex = x(dryTime ?? te), ey = y(ve);
      if (dryTime) {
        box.child(div().absolute().left(ex - 4).top(ey - 4).size(8).rounded(4).border(1.5).border_color(tone).bg(t.popover));
        rects.push([ex - 5, ey - 5, ex + 5, ey + 5]);
        // How long it stays dry, on a chip at the foot of the stretch, clear of the lines.
        const words = `dry for ${dur(w.end - dryTime)}`;
        box.child(div().absolute().left(ex + 6).top(y1 - 22).px(4).py(1).rounded(2).bg(t.popover).text_size(LABEL).text_color(tone).whitespace_nowrap().child(words));
        rects.push([ex + 6, y1 - 22, ex + 6 + textW(words, LABEL) + 8, y1 - 4]);
      } else {
        const words = `heading for ${Math.round(w.pace.projected)}%`;
        box.child(div().absolute().right(size.width - ex + 2).top(ey - 18).text_size(LABEL).text_color(tone).whitespace_nowrap().child(words));
        rects.push([ex - 2 - textW(words, LABEL), ey - 18, ex - 2, ey - 2]);
      }
    }
    // "even pace": right-aligned at the plot's right edge, under the line, its top a few px below
    // the line's height at the label's left edge (the line only rises to the right, so it stays
    // clear under the whole label). Where that is taken, left of the line's end, above it. On a
    // chip when it sits on the dry hatch.
    const evenW = textW("even pace", LABEL) + 8, evenH = 16;
    const lx = x1 - evenW;
    const at = w.start + (lx - x0) / (x1 - x0) * (w.end - w.start);
    const yl = y(this.readingAt(w, Math.max(w.start, at)).even);
    const hits = (r) => rects.some((o) => r[0] < o[2] && o[0] < r[2] && r[1] < o[3] && o[1] < r[3]);
    let ly = Math.max(y0 + 2, yl + 4);
    if (ly + evenH > y1 || hits([lx, ly, x1, ly + evenH])) ly = Math.max(0, yl - evenH - 4);
    const onHatch = dryTime !== null && lx >= x(dryTime) - 2;
    box.child(div().absolute().right(size.width - x1).top(ly).px(4).h(evenH).flex().items_center().rounded(2).when(onHatch, (d) => d.bg(t.popover))
      .text_size(LABEL).text_color(t.muted).whitespace_nowrap().child("even pace"));
    rects.push([lx, ly, x1, ly + evenH]);
    // Now: a hairline, and the dot at the reading, which pulses while a Herdr agent of this
    // chart's kind works (a Codex agent on Codex's chart only). Who works where is Burning now's.
    box.child(div().absolute().left(x(now)).top(y0).w(1).h(y1 - y0).bg(fade(t.foreground, 0.22)));
    const busy = agents().some((a) => a.status === "working" && kindOf(a) === w.agent);
    box.child(div().absolute().left(x(now) - 3.5).top(y(usedNow) - 3.5).size(7).rounded(3.5).bg(t.foreground)
      .when(busy, (d) => d.loop("opacity", pulse)));
    // The pointer's hour: a hairline, and the reading at the top of the chart.
    if (this.hoverAgent === agent && this.hoverAt !== null && this.hoverAt >= w.start && this.hoverAt <= w.end) {
      const r = this.readingAt(w, this.hoverAt);
      const hx = x(this.hoverAt);
      box.child(div().absolute().left(hx).top(y0).w(1).h(y1 - y0).bg(t.muted));
      const text = `${whenShort(this.hoverAt, Date.now())}: ${r.v === null ? "—" : `${Math.round(r.v)}%`} ${r.used ? "used" : "projected"}, pace ${Math.round(r.even)}%`;
      // At the top, or under the labels it would cover.
      const tw = textW(text, LABEL) + 14, left = hx > (x0 + x1) / 2;
      const tx0 = left ? hx - 6 - tw : hx + 6;
      let ty = y0 + 2;
      for (const o of rects) if (tx0 < o[2] && o[0] < tx0 + tw && ty < o[3] && o[1] < ty + 20) ty = Math.max(ty, o[3] + 4);
      const tag = div().absolute().top(ty).px(6).py(2).rounded(4).bg(t.popover).border(1).border_color(t.border).text_size(LABEL).whitespace_nowrap().child(text);
      box.child(left ? tag.right(size.width - hx + 6) : tag.left(hx + 6));
    }
    box.on_mouse_move((e, cx) => {
      const lx = (e.local_position?.x ?? 0) / this.zoom();
      const t1 = w.start + (lx - x0) / (x1 - x0) * (w.end - w.start);
      // Snapped to the hour, so the view is drawn again only when the hour changes.
      const hour = t1 < w.start || t1 > w.end ? null : Math.min(w.end, Math.max(w.start, w.start + Math.round((t1 - w.start) / HOUR_MS) * HOUR_MS));
      if (hour !== this.hoverAt || this.hoverAgent !== agent) { this.hoverAt = hour; this.hoverAgent = agent; cx.notify(); }
    }).on_hover((on, cx) => { if (!on && this.hoverAgent === agent && this.hoverAt !== null) { this.hoverAt = null; this.hoverAgent = null; cx.notify(); } });
    return box;
  }

  // The reading at a moment of the chart: used by then, or projected; and the even pace there.
  readingAt(w, at) {
    const lerp = (pts, t) => {
      for (let i = 1; i < pts.length; i++) {
        if (t <= pts[i][0]) { const [ta, va] = pts[i - 1], [tb, vb] = pts[i]; return tb > ta ? va + (vb - va) * (t - ta) / (tb - ta) : vb; }
      }
      return pts.length ? pts[pts.length - 1][1] : 0;
    };
    const even = lerp(w.even, at);
    if (at <= w.now) {
      const last = w.tops[w.tops.length - 1];
      // A month's slots are days, its last the day so far: read between them, as the chart draws.
      if (w.month) return { used: true, v: lerp(w.times.map((t, i) => [t, last[i]]), at), even };
      const i = Math.min(w.times.length - 1, Math.max(0, Math.round((at - w.start) / HOUR_MS)));
      return { used: true, v: last[i], even };
    }
    if (w.projection?.length > 1 && at <= w.projection[w.projection.length - 1][0]) return { used: false, v: lerp(w.projection, at), even };
    return { used: false, v: w.projection?.length ? 100 : null, even };
  }

  // ---------------------------------------------------------------- burning now

  // An agent's Burning now, under its chart: the heading, with what 1% of its week costs at the
  // right, then its projects of the last hour. Every agent's takes the same height.
  side(t, agent, lines) {
    const el = v_flex().flex_none().h(burnH(lines)).pt(10);
    const head = h_flex().flex_none().h(20).gap(8).items_center()
      .child(div().text_size(BODY).font_semibold().child("Burning now"))
      .child(div().text_size(LABEL).text_color(t.dim).child("last hour"))
      .child(div().flex_1());
    // What one percent of the limit costs at API prices, once there is enough to say; of
    // Copilot's, in its unit (its plan's, else what its calls were charged).
    const w = this.reading().weeks[agent];
    if (w?.source && !w.split) return el.child(div().text_size(BODY).text_color(t.muted)
      .child(`Account quota from ${w.source}. No project breakdown for this reading.`));
    const per = w?.month ? (w.entitlement ? w.entitlement / 100 : !w.none && w.pct >= 5 && w.pr > 0 ? w.pr / w.pct : null) : null;
    if (per !== null) {
      head.child(h_flex().gap(5).items_center().text_size(LABEL).text_color(t.muted)
        .child(div().child("1% ≈"))
        .child(div().font_family(MONO).text_size(BODY).text_color(t.foreground).child(charge(per, w.entitlement ? w.tb : w.credits))));
    } else if (w && !w.month && !w.none && w.pct >= 5 && w.cost > 0) {
      head.child(h_flex().gap(5).items_center().text_size(LABEL).text_color(t.muted)
        .child(div().child("1% ≈"))
        .child(div().font_family(MONO).text_size(BODY).text_color(t.foreground).child(cents(w.cost / w.pct))));
    }
    el.child(head);
    const recent = this.snap.recent;
    if (!recent) return el.child(div().h(ROW_H).text_size(BODY).text_color(t.dim).child("Needs a newer collector."));
    return el.child(this.burning(t, agent, recent[agent] ?? { rows: [], more: 0, moreTok: 0 }));
  }

  // Percent of a limit an hour for what its agent spent in the last hour, by the week's own rate.
  perHour(agent, x) {
    const w = this.reading().weeks[agent];
    if (!w || w.none || !(w.pct > 0) || !x) return null;
    // Copilot's: what its calls were charged, against its plan's; never its tokens (a call on
    // the person's own key uses none of the quota). None while the two are in different units
    // (records without credits on a plan billed by tokens), nor when the hour's charge is not
    // known (calls without credits in a collection counted in credits).
    if (w.month) return w.entitlement && !w.tb === !w.credits && x.pr60 != null ? x.pr60 * 100 / w.entitlement : null;
    // By the week's cost per point; tokens of a model with no price (cost60 0) by its tokens per point.
    if (w.cost > 0 && x.cost60 > 0) return x.cost60 / (w.cost / w.pct);
    return w.tok > 0 && x.tok60 > 0 ? x.tok60 / (w.tok / w.pct) : null;
  }

  // An agent's projects that spent most in the last hour, with its Herdr agents working in them.
  burning(t, agent, b) {
    const el = v_flex().flex_none();
    if (!b.rows.length) return el.child(div().h(ROW_H).flex().items_center().text_size(BODY).text_color(t.dim).child("Nothing in the last hour."));
    const at = this.working();
    b.rows.forEach((x, i) => {
      const list = (at.get(x.p) ?? []).filter((a) => kindOf(a) === agent);
      const quiet = Date.now() - x.last > QUIET_MS;
      const ph = this.perHour(agent, x);
      const row = h_flex().id(`usage-burn-${agent}-${i}`).flex_none().h(ROW_H).px(6).mx(-6).gap(8).items_center().rounded(4).text_size(BODY)
        .text_color(quiet ? t.muted : t.foreground)
        .child(div().size(8).rounded(4).flex_none().bg(this.color(x.p, t)))
        .child(div().min_w(0).truncate().child(this.name(x.p)))
        // Herdr's agents at work there: a pulsing dot in the working color and their number.
        .when(list.length > 0, (d) => d.child(h_flex().flex_none().gap(4).items_center().text_size(LABEL).text_color(t.dim)
          .child(div().size(5).rounded(2.5).flex_none().bg(t.working).loop("opacity", pulse))
          .child(div().child(`${list.length} ${list.length === 1 ? "agent" : "agents"}`))))
        .child(div().flex_1())
        .child(div().flex_none().font_family(MONO).child(tokens(x.tok60 ?? 0)))
        .child(div().w(58).flex_none().text_right().whitespace_nowrap().font_family(MONO).text_color(t.muted).child(ph === null ? "" : ph < 0.05 ? "<0.1%/h" : `${ph < 10 ? ph.toFixed(1) : Math.round(ph)}%/h`));
      // A row with a Herdr agent at work takes you to it.
      if (list.length) {
        row.cursor_pointer().hover((st) => st.bg(t.hover)).on_click(() => {
          run("agent.focus", { terminal: list[0].address });
          if (this.overlay) closeOverlay(this.overlay);
        });
      }
      el.child(row);
    });
    if (b.more > 0) el.child(div().h(ROW_H).flex().items_center().text_size(LABEL).text_color(t.dim).child(`${b.more} more, ${tokens(b.moreTok)} tokens`));
    return el;
  }

  // ---------------------------------------------------------------- the range

  // The range tabs, the filter, the range's tokens (or the hovered bar's or project's), their
  // split, and the dollars at the right end.
  toolbar(t, rv, range, lay) {
    const hb = this.hoverBar !== null && rv?.bars?.[this.hoverBar] ? rv.bars[this.hoverBar] : null;
    const hp = !hb && this.hoverProject && rv ? rv.projects.find((p) => p.key === this.hoverProject) : null;
    const line = h_flex().flex_none().h(34).px(PAD).gap(16).items_center().text_size(BODY).child(this.tabs(t));
    let fig = null;
    if (hb) {
      line.child(div().text_size(SECTION).font_semibold().whitespace_nowrap().child(this.barTitle(rv, hb)));
      fig = { T: hb.v, tok: hb.tok, cost: hb.cost, est: hb.est };
    } else if (hp) {
      line.child(div().text_size(SECTION).font_semibold().max_w(220).truncate().child(this.name(hp.key)));
      fig = { T: hp.T, tok: hp.tok, cost: hp.cost, est: hp.est };
    } else {
      // Shown for any filter, also one a preview lacks the project of: the × stays in reach.
      if (this.filter) {
        line.child(h_flex().gap(4).items_center().px(8).h(24).rounded(5).bg(t.selected)
          .child(div().size(8).rounded(4).flex_none().bg(this.color(this.filter, t)))
          .child(div().ml(2).max_w(200).truncate().font_semibold().child(this.name(this.filter)))
          .child(div().id("usage-unfilter").px(4).rounded(4).cursor_pointer().text_color(t.muted)
            .hover((st) => st.bg(t.hover).text_color(t.foreground))
            .on_click((_e, cx) => this.toggle(null, cx))
            .child("×")));
      }
      if (rv && !rv.empty) fig = { T: rv.T, tok: rv.tokens, cost: rv.cost, est: rv.est, prev: rv.prev };
    }
    if (fig) {
      const big = h_flex().items_end().gap(6)
        .child(div().font_family(MONO).text_size(FIGURE).font_semibold().child(tokens(fig.T)))
        .child(div().mb(3).text_size(BODY).child("tokens"));
      // Per full day, against as many full days before; nothing when those aren't on record.
      if (fig.prev && range.before) {
        const c = fig.prev.change, n = Math.round(Math.abs(c) * 100);
        big.child(div().ml(-5).mb(3).text_size(BODY).text_color(t.muted).child(n === 0 ? ", flat" : `, ${c > 0 ? "up" : "down"} ${n}%`));
      }
      line.child(big);
      const [i, o, w, r] = fig.tok;
      const part = (v, words) => h_flex().gap(4).child(div().font_family(MONO).child(tokens(v))).child(div().text_color(t.muted).child(words));
      if (lay.W >= TOOLBAR_SPLIT) line.child(h_flex().gap(12).items_center().text_size(12).child(part(i, "input")).child(part(o, "output")).child(part(w, "cache write")).child(part(r, "cache read")));
    } else if (rv?.empty) line.child(div().text_color(t.muted).child(range.empty));
    line.child(div().flex_1());
    if (fig && fig.cost > 0) {
      line.child(h_flex().gap(5).items_baseline().text_color(t.muted)
        .child(div().font_family(MONO).text_size(BODY).text_color(t.foreground).child(money(fig.cost, fig.est)))
        .child(div().child("at API prices")));
    }
    if (!hb && !hp) {
      const away = (this.snap?.machines ?? []).filter((m) => !m.pending && !m.ok).map((m) => this.machineName(m.name));
      if (away.length) line.child(div().text_size(LABEL).text_color(t.dim).child(`without ${away.join(", ")}`));
    }
    return line;
  }

  // The range tabs, each with its key.
  tabs(t) {
    return h_flex().gap(2).items_center().children(RANGES.map((r, i) => {
      const on = r.id === this.range;
      return h_flex().id(`usage-range-${r.id}`).gap(5).px(9).py(3).rounded(5).text_size(BODY).cursor_pointer()
        .text_color(on ? t.foreground : t.muted)
        .when(on, (d) => d.bg(t.selected))
        .when(!on, (d) => d.hover((st) => st.bg(t.hover).text_color(t.foreground)))
        .on_click((_e, cx) => this.choose(r.id, cx))
        .child(div().child(r.label))
        .child(div().text_size(LABEL).text_color(t.dim).child(String(i + 1)));
    }));
  }

  barTitle(rv, b) {
    if (rv.unit === "hour") return `${short(b.at)} ${clock(b.at)}`;
    if (rv.unit === "week") return `Week of ${date(b.at)}`;
    return `${WEEKDAYS[new Date(b.at).getDay()]} ${date(b.at)}`;
  }

  // Under its own bar: every sixth hour, every weekday, else every seventh bar from the last.
  barTick(rv, b, i, n) {
    if (i === n - 1) return rv.unit === "hour" ? "now" : rv.unit === "week" ? "this week" : "today";
    if (rv.unit === "hour") { const h = new Date(b.at).getHours(); return h % 6 === 0 ? clock(b.at) : null; }
    if (rv.id === "week") return short(b.at);
    // Not so near the last that it runs into "this week", which ends with its bar.
    return (n - 1 - i) % 7 === 0 && (rv.unit !== "week" || n - 1 - i >= 10) ? date(b.at) : null;
  }

  // ---------------------------------------------------------------- the columns

  title(text, right, t) {
    const el = h_flex().flex_none().h(22).mb(6).items_center().child(div().flex_1().text_size(SECTION).font_semibold().child(text));
    if (right) el.child(div().min_w(0).truncate().text_size(LABEL).text_color(t.dim).child(right));
    return el;
  }

  // The figures at a row's end: tokens, dollars (dim), the share.
  figures(t, row, { T, cost, est, part }) {
    row.child(div().w(TOK_W).flex_none().text_right().whitespace_nowrap().font_family(MONO).child(tokens(T)));
    row.child(div().w(USD_W).flex_none().text_right().whitespace_nowrap().font_family(MONO).text_color(t.dim).child(cost > 0 ? money(cost, est) : ""));
    row.child(div().w(SHARE_W).flex_none().text_right().font_family(MONO).text_color(t.muted).child(share(part)));
    return row;
  }

  // A project's own buckets in the range, as one line. Made once per data version and range.
  spark(rv, key, t) {
    const vals = rv.sparks?.[key];
    if (!vals || vals.length < 2) return div().w(SPARK_W).h(SPARK_H).flex_none();
    const p = this.shape(`spark|${this.version}|${rv.id}|${key}`, () => sparkPath(vals));
    if (!p) return div().w(SPARK_W).h(SPARK_H).flex_none();
    const c = this.colors.get(key) ?? t.muted;
    return div().w(SPARK_W).h(SPARK_H).flex_none().relative()
      .child(window.paint_path(p, !this.lit() || this.lit() === key ? c : fade(c, 0.3)).absolute().top(0).left(0).size_full());
  }

  projects(t, rv, lay) {
    const el = v_flex().w(lay.three ? "36%" : "50%").min_w(0).h_full().pl(PAD).pr(16).pt(14).child(this.title("Projects", null, t));
    const list = v_flex().id("usage-projects").flex_1().min_h(0).overflow_y_scroll().track_scroll(this.projectsScroll)
      .on_hover((on, cx) => { if (!on && this.hoverProject && !this.hoverRuler) { this.hoverProject = null; cx.notify(); } });
    if (!rv || !rv.projects.length) return el.child(this.contain("usage-projects-wheel", list, this.projectsScroll));
    const projects = this.snap.projects;
    const shown = this.open ? rv.projects : rv.projects.slice(0, LIST_FIRST);
    // The mark that tells two same-named projects apart, only when both are rows here.
    const count = new Map();
    if (!this.hidden()) for (const p of shown) { const n = projects[p.key]?.name; if (n) count.set(n, (count.get(n) ?? 0) + 1); }
    shown.forEach((p, i) => {
      const pr = projects[p.key] ?? { name: p.key, dim: "" };
      const linked = this.links.has(p.key);
      const on = this.filter === p.key;
      const dim = this.lit() && !on && this.hoverProject !== p.key;
      const nm = this.name(p.key);
      const keep = nm.length <= 22;
      const name = h_flex().flex_1().min_w(0).gap(8).items_center()
        .child(div().size(8).rounded(4).flex_none().bg(this.color(p.key, t)))
        .child(div().id(`usage-pt-${i}`).when(keep, (d) => d.flex_none()).when(!keep, (d) => d.min_w(0).truncate()).text_color(dim ? t.muted : t.foreground)
          .when(linked, (d) => d.cursor_pointer().hover((st) => st.underline()).on_click((_e, cx) => { cx.stop_propagation(); this.goTo(p.key); }))
          .child(nm));
      // The folders that differ, then the machine where the projects are not all on one. The
      // folders come first: rows on one machine differ there, and a mark too long is cut at its end.
      const mark = [pr.dim, pr.far ? this.machineName(pr.machine) : ""].filter(Boolean).join(", ");
      if (mark && (count.get(pr.name) ?? 0) >= 2) name.child(div().flex_1().min_w(0).truncate().text_color(t.dim).child(mark));
      const row = h_flex().id(`usage-p-${i}`).flex_none().h(ROW_H).gap(8).px(6).items_center().rounded(4).cursor_pointer().text_size(BODY)
        .child(name).child(this.spark(rv, p.key, t));
      list.child(this.figures(t, row, { T: p.T, cost: p.cost, est: p.est, part: p.share })
        .when(on, (d) => d.bg(t.selected))
        .when(!on, (d) => d.hover((st) => st.bg(t.hover)))
        .on_hover((h, cx) => { if (h) this.hoverOn(p.key, cx); })
        .on_click((_e, cx) => this.toggle(p.key, cx)));
    });
    if (rv.projects.length > LIST_FIRST) {
      const more = rv.projects.slice(LIST_FIRST);
      const T = more.reduce((a, p) => a + p.T, 0);
      list.child(div().id("usage-more").flex_none().h(ROW_H).px(6).rounded(4).flex().items_center().cursor_pointer().text_size(LABEL).text_color(t.muted)
        .hover((st) => st.bg(t.hover).text_color(t.foreground))
        .on_click((_e, cx) => { this.open = !this.open; cx.notify(); })
        .child(this.open ? "fewer" : `${more.length} more, ${tokens(T)} tokens`));
    }
    return el.child(this.contain("usage-projects-wheel", list, this.projectsScroll));
  }

  // A list that scrolls inside the body, wrapped so the wheel over it moves it alone: a scroll
  // area doesn't stop the event, and the body scrolled with it. The wrapper's handler runs after
  // the list has scrolled (the event bubbles up from it) and stops the event there, but only
  // while the list has more than it shows: a list that fits lets the body scroll.
  contain(id, list, handle) {
    return v_flex().id(id).flex_1().min_h(0)
      .on_scroll_wheel((_e, cx) => {
        if (handle.content_size().height > handle.viewport_size().height + 1) cx.stop_propagation();
      })
      .child(list);
  }

  // The range's bars, then its biggest sessions.
  middle(t, rv, lay) {
    const el = v_flex().id("usage-middle").w(lay.three ? "36%" : "50%").min_w(0).h_full().pl(16).pr(lay.three ? 16 : PAD).pt(14).overflow_hidden();
    if (!rv) return el;
    el.child(this.bars(t, rv));
    if (this.snap?.hasTop) {
      el.child(div().h(12).flex_none());
      // "All" has no sessions older than the collector's 31 days.
      el.child(this.title(rv.id === "all" ? "Biggest sessions, last 31 days" : "Biggest sessions", null, t));
      if (!rv.biggest?.length) el.child(div().h(ROW_H).text_size(BODY).text_color(t.dim).child("None in this range"));
      // As many whole rows as the column holds under the bars, SESSION_GAP apart.
      const left = lay.lower - 14 - (BARS_H + 16 + (rv.older ? 19 : 0)) - 12 - 28 - 4;
      const room = Math.floor((left + SESSION_GAP) / (SESSION_H + SESSION_GAP));
      const now = Date.now();
      const today = localMidnight(now), yesterday = localMidnight(today - 12 * HOUR_MS);
      (rv.biggest ?? []).slice(0, Math.max(1, room)).forEach((s, i) => {
        const d = localMidnight(s.last);
        const day = d === today ? "today" : d === yesterday ? "yesterday" : now - s.last < 6 * 86_400_000 ? short(s.last) : date(s.last);
        const bits = [this.name(s.p), day];
        if (s.sub > 0.5) bits.push("mostly subagents");
        const title = s.title ? (this.hidden() ? alias.title(s.title) : s.title) : (s.from ?? s.agent) === "codex" ? "Codex session" : (s.from ?? s.agent) === "agy" ? "Agy session" : "Untitled session";
        el.child(v_flex().flex_none().h(SESSION_H).when(i > 0, (d) => d.mt(SESSION_GAP))
          .child(h_flex().gap(8).items_center().text_size(BODY).line_height(1.3)
            .child(div().flex_1().min_w(0).truncate().child(title))
            .child(div().flex_none().font_family(MONO).child(tokens(s.tok)))
            .child(div().w(USD_W).flex_none().text_right().font_family(MONO).text_color(t.dim).child(s.cost > 0 ? money(s.cost, s.est) : "")))
          .child(h_flex().gap(5).items_center().text_size(LABEL).line_height(1.3).text_color(t.muted)
            .child(agentIcon(s.agent ?? "claude", 11))
            .child(div().min_w(0).truncate().child(bits.filter(Boolean).join(", ")))));
      });
    }
    return el;
  }

  bars(t, rv) {
    const range = RANGES.find((r) => r.id === rv.id);
    const el = v_flex().flex_none();
    if (rv.empty) return el.child(div().h(BARS_H + 16).flex().items_center().text_size(BODY).text_color(t.muted).child(range.empty));
    const order = rv.segKeys ?? [];
    // The tallest bar reaches the top; faint lines at round amounts under it.
    const scaleTop = rv.most || 1;
    const step = niceStep(scaleTop);
    const area = div().relative().h(BARS_H).flex_none();
    for (let k = 1; k <= 3; k++) {
      const yy = BARS_H - k * step / scaleTop * BARS_H;
      if (yy < 6) continue;
      area.child(div().absolute().left(BAR_GUTTER).right(0).top(yy).h(1).bg(fade(t.border, 0.5)));
      area.child(div().absolute().left(0).top(yy - 8).w(BAR_GUTTER - 8).text_right().whitespace_nowrap().text_size(LABEL).text_color(t.dim).font_family(MONO).child(tokens(k * step)));
    }
    area.child(div().absolute().left(BAR_GUTTER).right(0).top(BARS_H).h(1).bg(t.border));
    const rising = this.rise === "start" || this.rise === "go";
    const flat = this.rise === "start";
    const n = rv.bars.length;
    const gap = n <= 10 ? 6 : n <= 31 ? 3 : 2;
    const bars = h_flex().absolute().left(BAR_GUTTER).right(0).top(0).h(BARS_H).items_end();
    const labels = h_flex().h(16).ml(BAR_GUTTER);
    rv.bars.forEach((b, i) => {
      // The last bar (today, this hour, this week) is not over yet: drawn lighter.
      const open = i === n - 1;
      const stack = v_flex().w_full().justify_end().rounded_t(3).overflow_hidden();
      let top = true;
      for (let s = b.segs.length - 1; s >= 0; s--) {
        const v = b.segs[s];
        if (!v) continue;
        const h = v / scaleTop * BARS_H;
        if (h < 0.5) continue;
        const key = s < order.length ? order[s] : null;
        const lit = this.isLit(key);
        const c = key ? this.color(key, t) : t.dim;
        stack.child(div().id(`usage-seg-${i}-${s}`).flex_none().w_full().h(flat ? 0 : h).bg(fade(c, (lit ? 1 : 0.25) * (open ? 0.5 : 1)))
          .when(!top, (d) => d.border_t(1).border_color(t.popover))
          .when(rising, (d) => d.transition("height", { duration: RISE_MS, easing: "ease-out" })));
        top = false;
      }
      bars.child(h_flex().id(`usage-bar-${i}`).flex_1().min_w(0).h_full().px(gap / 2).items_end().justify_center()
        .when(this.hoverBar === i, (d) => d.bg(fade(t.hover, 0.7)))
        .on_hover((on, cx) => {
          if (on && this.hoverBar !== i) { this.hoverBar = i; cx.notify(); }
          else if (!on && this.hoverBar === i) { this.hoverBar = null; cx.notify(); }
        })
        .child(stack));
      const tick = this.barTick(rv, b, i, n);
      // Centered under its own bar; the last one's ends with it, so it is never cut.
      labels.child(div().flex_1().min_w(0).pt(3).flex().when(i === n - 1 && n > 10, (d) => d.justify_end()).when(i < n - 1 || n <= 10, (d) => d.justify_center())
        .text_size(LABEL).text_color(t.dim).whitespace_nowrap().child(tick ?? ""));
    });
    area.child(bars);
    el.child(area).child(labels);
    if (rv.older) {
      const o = rv.older;
      el.child(div().mt(2).text_size(LABEL).text_color(t.muted).truncate().child(
        `Before ${o.before ? date(o.before) : "the first transcript"}: ${commas(o.msgs)} messages, ${commas(o.sessions)} sessions${o.since ? ` since ${date(o.since)}` : ""}`));
    }
    return el;
  }

  // A row of the models and machines: name, a thin bar to the group's top row, figures.
  barRow(t, { id, name, indent, bar, color, T, part }) {
    const r = (id ? h_flex().id(id) : h_flex()).flex_none().h(ROW_H).gap(8).items_center().text_size(BODY)
      .child(h_flex().flex_1().min_w(0).gap(6).items_center().pl(indent ?? 0).children(name))
      .child(div().w(TRACK_W).h(3).flex_none().child(div().h_full().rounded(1.5).w(Math.max(bar > 0 ? 1 : 0, Math.min(1, bar) * TRACK_W)).bg(color ?? t.muted)));
    if (T !== undefined) r.child(div().w(TOK_W).flex_none().text_right().whitespace_nowrap().font_family(MONO).child(tokens(T)));
    r.child(div().w(SHARE_W).flex_none().text_right().font_family(MONO).text_color(t.muted).child(share(part)));
    return r;
  }

  // A foldable group's header: a chevron, an agent's icon, its name, its figures (kept when
  // folded); a click folds or unfolds it. `big`: drawn as a column's title.
  groupHead(t, id, name, agent, figures, big = false) {
    const shut = Boolean(this.folds[id]);
    const el = h_flex().id(`usage-fold-${id}`).flex_none().h(big ? 22 : ROW_H).when(big, (d) => d.mb(6)).gap(6).px(4).mx(-4).rounded(4)
      .items_center().text_size(big ? SECTION : BODY).cursor_pointer()
      .hover((st) => st.bg(t.hover))
      .on_click((_e, cx) => this.fold(id, cx))
      .child(svg(shut ? CHEVRON.shut : CHEVRON.open).size(10).flex_none().text_color(t.dim));
    if (agent) el.child(agentIcon(agent, 13));
    el.child(div().flex_1().min_w(0).truncate().font_semibold().child(name));
    for (const f of figures) el.child(f);
    return el;
  }

  // Custom prices apply only to third-party models in Claude Code and Codex.
  modelOrigin(t, m) {
    const name = m.from === "copilot" ? "Copilot (BYOK)" : agentOf(m.from)?.long ?? "Claude Code";
    const label = div().flex_none().text_size(LABEL).text_color(t.dim);
    if (m.priced || !m.id || !agentOf(m.from)?.otherRules) return label.child(name + (m.priced ? "" : ", no price"));
    return label.id(`usage-price-${m.from}-${m.id}`).tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).text_color(t.accent).cursor_pointer()
      .hover(st => st.underline()).tooltip(`Set the price for ${m.id}`)
      .on_click((_e, cx) => {
        cx.stop_propagation();
        this.openSettings("models", { agent: m.from, model: m.id });
      }).child(name + " · Set price…");
  }

  // The models, by agent. With three columns, the third, the models scrolling over the machines
  // pinned under them; with two, the left half of the row under them.
  models(t, rv, lay) {
    const three = lay.three;
    const el = v_flex().id("usage-models-col").min_w(0).pt(14)
      .when(three, (d) => d.w("28%").h_full().pl(16).pr(PAD))
      .when(!three, (d) => d.w("50%").pl(PAD).pr(16));
    el.child(this.title("Models", null, t));
    if (!rv) return el;
    // The models scroll inside what is left (three columns); every share is of all the range's tokens.
    const list = three ? v_flex().id("usage-models").flex_1().min_h(0).overflow_y_scroll().track_scroll(this.modelsScroll).pb(6) : v_flex().flex_none();
    // Other models (rv.other, from a snapshot before them: none): each says which agent ran it,
    // and when the person gave it no price.
    const other = rv.other ?? [];
    // Version 6 snapshots from before byAgent kept each group's totals and models separately.
    const byAgent = {
      claude: rv.claude && { ...rv.cgroup, models: rv.claude },
      codex: rv.codex && { ...rv.xgroup, models: rv.codex },
      copilot: rv.copilot && { ...rv.pgroup, models: rv.copilot },
      ...rv.byAgent,
    };
    const top = Math.max(other[0]?.share ?? 0, ...AGENT_LIST.map(({ id }) => byAgent[id]?.models?.[0]?.share ?? 0)) || 1;
    let groups = 0;
    const group = (agent, g, ms) => {
      if (!ms.length && !(g?.cost > 0)) return;
      const usesRequests = agentOf(agent)?.cost === "requests";
      if (groups++) list.child(div().h(4).flex_none());
      list.child(this.groupHead(t, agent, GROUPS[agent], agent, [
        div().font_family(MONO).whitespace_nowrap().child(tokens(g.T)),
        // Copilot's: what its calls were charged in its unit, in place of dollars. A model
        // whose records carry no credits, in a collection counted in credits, says nothing, and
        // so does the group when no model shown has any (a project filter).
        div().flex_none().text_right().font_family(MONO).text_color(t.dim).whitespace_nowrap().child(usesRequests ? (g.pr === undefined ? "" : `≈ ${charge(g.pr, g.credits)}`) : g.cost > 0 ? money(g.cost, g.est) : "").when(!usesRequests, (d) => d.w(USD_W)),
      ]));
      if (this.folds[agent]) return;
      // The models under 1% of the range's tokens share one last dim line, except that the
      // group's biggest model always has its own row.
      const small = ms.slice(1).filter((m) => m.share < 0.01);
      const fold = small.length >= 2;
      for (const m of fold ? ms.filter((x, i) => i === 0 || x.share >= 0.01) : ms) {
        list.child(this.barRow(t, {
          name: [div().min_w(0).truncate().child(m.name), ...(agent === "other" ? [this.modelOrigin(t, m)]
            : usesRequests ? (m.pr === undefined ? [] : [div().flex_none().text_size(LABEL).text_color(t.dim).child(`≈ ${charge(m.pr, g.credits)}`)])
            : m.priced ? [] : [div().flex_none().text_size(LABEL).text_color(t.dim).child("no price")])],
          indent: CHILD, bar: m.share / top, part: m.share,
        }));
      }
      if (fold) {
        const sum = small.reduce((a, m) => a + m.share, 0);
        list.child(div().flex_none().h(ROW_H).pl(CHILD).flex().items_center().text_size(LABEL).text_color(t.dim)
          .child(`${small.length} more, ${sum < 0.01 ? "<1%" : share(sum)}`));
      }
    };
    for (const { id } of AGENT_LIST) {
      const entry = byAgent[id];
      if (entry) group(id, entry, entry.models);
    }
    group("other", rv.ogroup, other);
    el.child(three ? this.contain("usage-models-wheel", list, this.modelsScroll) : list);
    if (three) el.child(this.machines(t, rv, true));
    return el;
  }

  dockerWarnings() {
    return Object.entries(this.snap?.docker ?? {}).filter(([, v]) => v !== "ok" && v !== "absent");
  }

  // The machines, each with its dev containers and plugin evals (foldable), and the subagents'
  // share. `pinned`: under the models, never scrolling; else a column of its own.
  machines(t, rv, pinned) {
    // A section like Models: its title, then the machines drawn as Models draws its groups (a
    // chevron where there is something to fold, the name in semibold, at the model rows'
    // indent), their containers and plugin evals one indent further.
    const el = v_flex().flex_none()
      .when(pinned, (d) => d.pt(10).pb(10).border_t(1).border_color(t.border))
      .when(!pinned, (d) => d.w("50%").min_w(0).pl(16).pr(PAD).pt(14));
    const ms = rv?.machines ?? [];
    el.child(this.title("Machines", null, t));
    if (!rv) return el;
    const topM = Math.max(...ms.map((m) => m.T), 1);
    const seen = new Set();
    ms.forEach((m) => {
      seen.add(m.m);
      if (m.box === null) {
        const boxes = ms.filter((x) => x.m === m.m && x.box !== null && x.box !== EVAL_BOX).length;
        const evals = ms.some((x) => x.m === m.m && x.box === EVAL_BOX);
        const id = `machine:${m.m || "here"}`;
        const shut = Boolean(this.folds[id]);
        // A machine with containers or plugin evals folds them: a chevron before its name, what is
        // folded when folded.
        const folded = [...(boxes ? [`${boxes} ${boxes === 1 ? "container" : "containers"}`] : []), ...(evals ? ["plugin evals"] : [])].join(", ");
        const name = [
          folded ? svg(shut ? CHEVRON.shut : CHEVRON.open).size(10).flex_none().text_color(t.dim) : div().w(10).flex_none(),
          div().min_w(0).truncate().font_semibold().child(this.machineName(m.m)),
          ...(folded && shut ? [div().flex_none().text_size(LABEL).text_color(t.dim).child(folded)] : []),
        ];
        const row = this.barRow(t, { id: folded ? `usage-fold-${id}` : null, name, indent: 0, bar: m.T / topM, T: m.T, part: m.share });
        if (folded) row.px(4).mx(-4).rounded(4).cursor_pointer().hover((st) => st.bg(t.hover)).on_click((_e, cx) => this.fold(id, cx));
        el.child(row);
        return;
      }
      if (this.folds[`machine:${m.m || "here"}`]) return;
      // A run whose trace is gone has a cost and no tokens: its dollars say what the tokens can't.
      const name = m.box === EVAL_BOX
        ? [div().min_w(0).truncate().child("Plugin evals"), ...(m.cost > 0 ? [div().flex_none().text_size(LABEL).text_color(t.dim).child(money(m.cost, m.est))] : [])]
        : [div().min_w(0).truncate().child(this.hidden() ? alias.project(m.box) : m.box), div().flex_none().text_size(LABEL).text_color(t.dim).child("container")];
      // One indent further than a model row: a machine has no icon, so its name is at CHILD.
      el.child(this.barRow(t, { name, indent: 2 * CHILD, bar: m.T / topM, T: m.T, part: m.share }));
    });
    for (const st of this.snap.machines ?? []) {
      if (seen.has(st.name)) continue;
      el.child(h_flex().flex_none().h(ROW_H).gap(10).pl(CHILD).items_center().text_size(BODY)
        .child(div().flex_1().truncate().font_semibold().child(this.machineName(st.name)))
        .child(div().text_color(t.dim).child(st.pending ? "reading…" : st.ok ? "idle" : "unreachable")));
    }
    // Docker or OrbStack did not answer: no dev container was read there. One line each, the
    // whole error on hover: pinned under the models (three columns), a wrapped error took the
    // column's height and left the models list none (Docker Desktop's error on Windows, which
    // names its pipe, was five lines there).
    const docker = this.dockerWarnings();
    docker.forEach(([m, v], i) => {
      const said = `${this.machineName(m)}: ${v === "timeout" ? "Docker did not answer" : `Docker failed: ${v}`}`;
      el.child(div().id(`usage-docker-${i}`).flex_none().min_w(0).truncate().text_size(LABEL).text_color(t.dim).mt(2).tooltip(said).child(said));
    });
    if (!docker.length && this.snap.blocked) el.child(div().flex_none().truncate().text_size(LABEL).text_color(t.dim).mt(2).child("OrbStack did not answer"));
    if (docker.length || this.snap.blocked) {
      el.child(h_flex().flex_none().min_w(0).mt(4).gap(6).items_center().text_size(LABEL)
        .child(div().id("usage-devcontainers-hint").min_w(0).truncate().text_color(t.muted)
          .tooltip("Don’t use devcontainers for Claude Code or Codex? Turn off Collect devcontainer usage in Agent Usage Settings → Collection.")
          .child("No devcontainers?"))
        .child(div().id("usage-open-settings").tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).flex_none().text_color(t.accent).cursor_pointer()
          .hover(s => s.text_color(t.foreground))
          .on_click(() => this.openSettings("collection", { setup: "devcontainers" }))
          .child("Open settings")));
    }
    if (rv.sub !== null && rv.sub !== undefined) {
      el.child(h_flex().flex_none().mt(4).text_size(BODY).text_color(t.muted)
        .child(div().child("Subagents: "))
        .child(div().font_family(MONO).text_color(t.foreground).child(share(rv.sub)))
        .child(div().child(" of the tokens")));
    }
    return el;
  }

  // ---------------------------------------------------------------- the year

  // "less ▢▢▢▢▢ more": the five steps of a heat map.
  heatKey(t, cell) {
    return h_flex().flex_none().gap(2).items_center().text_size(LABEL).text_color(t.dim)
      .child(div().mr(3).child("less"))
      .children(STEPS.map((a) => div().size(cell).flex_none().bg(fade(t.accent, a))))
      .child(div().ml(3).child("more"));
  }

  // Cells drawn as shapes, one per step: made once per data version and pitch. `split`: the
  // column before which the gap is twice as wide.
  gridPaths(name, steps, cols, rows, pw, ph, gap, split) {
    return this.shape(`${name}|${this.version}|${pw}|${ph}`, () => {
      const builders = Array.from({ length: 6 }, () => null);
      for (let c = 0; c < cols; c++) {
        const shift = split !== null && split !== undefined && c >= split ? gap : 0;
        for (let r = 0; r < rows; r++) {
          const s = steps[c * rows + r];
          if (s < 0 || s === undefined) continue;
          const x = c * pw + shift, y = r * ph;
          builders[s] ??= PathBuilder.fill();
          builders[s].add_polygon([[x, y], [x + pw - gap, y], [x + pw - gap, y + ph - gap], [x, y + ph - gap]], true);
        }
      }
      return builders.map((b) => (b ? b.build() : null));
    });
  }

  // The weekly limits with earlier weeks: [agent, weeks].
  // The earlier weeks, by agent; and Copilot's earlier months, a row of their own.
  earlierGroups() {
    return Object.entries(this.reading().weeks).filter(([, w]) => !w?.month).map(([a, w]) => [a, w?.earlier ?? []]).filter(([, e]) => e.length);
  }
  earlierMonths() {
    const e = this.reading().weeks.copilot?.earlier ?? [];
    return e.length ? [["copilot", e]] : [];
  }

  // The year, across the whole width: the calendar (its cells as big as the width allows, within
  // PITCH_MIN and PITCH_MAX), the records, and the earlier weeks taking what is left, up to the
  // right edge. Narrow: the calendar, then the records and the earlier weeks under it.
  year(t, lay) {
    const y = this.snap?.year;
    const el = v_flex().flex_none().px(PAD).pt(10).pb(10).border_t(1).border_color(t.border).id("usage-year");
    if (!y) return el;
    const pitch = lay.pitch, cell = pitch - CELL_GAP;
    const split = y.split ?? null;
    const colX = (c) => c * pitch + (split !== null && c >= split ? CELL_GAP * 2 : 0);
    const g = this.gridPaths("year", y.steps, YEAR_WEEKS, 7, pitch, pitch, CELL_GAP, split);
    const gridW = colX(YEAR_WEEKS - 1) + pitch;
    const cal = v_flex().flex_none();
    const months = div().relative().h(15).ml(YEAR_LABELS).w(gridW);
    for (const [c, name] of y.months) months.child(div().absolute().left(colX(c)).top(0).text_size(LABEL - 1).text_color(t.dim).child(name));
    const days = div().relative().w(YEAR_LABELS).h(pitch * 7).flex_none();
    for (const [r, d] of [[0, "Mon"], [2, "Wed"], [4, "Fri"]]) days.child(div().absolute().left(0).top(r * pitch + cell / 2 - 7).text_size(LABEL - 1).text_color(t.dim).child(d));
    const cells = div().id("usage-year-cells").relative().w(gridW).h(pitch * 7).flex_none()
      .on_mouse_move((e, cx) => {
        const z = this.zoom();
        const lx = (e.local_position?.x ?? -1) / z, ly = (e.local_position?.y ?? -1) / z;
        const c = split !== null && lx >= colX(split) ? split + Math.floor((lx - colX(split)) / pitch) : Math.floor(lx / pitch), r = Math.floor(ly / pitch);
        const i = c >= 0 && c < YEAR_WEEKS && r >= 0 && r < 7 && y.steps[c * 7 + r] >= 0 ? c * 7 + r : null;
        if (i !== this.hoverDay) { this.hoverDay = i; cx.notify(); }
      })
      .on_hover((on, cx) => { if (!on && this.hoverDay !== null) { this.hoverDay = null; cx.notify(); } });
    (g ?? []).forEach((p, st) => { if (p) cells.child(window.paint_path(p, st === 0 ? fade(t.hover, 0.6) : fade(t.accent, STEPS[st - 1])).absolute().top(0).left(0).size_full()); });
    if (this.hoverDay !== null) {
      const c = Math.floor(this.hoverDay / 7), r = this.hoverDay % 7;
      cells.child(div().absolute().left(colX(c) - 1).top(r * pitch - 1).size(cell + 2).border(1).border_color(t.foreground));
    }
    cal.child(months).child(h_flex().items_start().child(days).child(cells));
    cal.child(h_flex().mt(5).ml(YEAR_LABELS).w(gridW).h(14).gap(12).items_center()
      .child(div().flex_1().min_w(0).truncate().text_size(LABEL).text_color(t.dim).child(this.hoverDay !== null ? this.dayWords(y, this.hoverDay) : y.caption))
      .child(this.heatKey(t, cell)));
    // The title and the records.
    const rec = y.records;
    const groups = this.earlierGroups(), monthGroups = this.earlierMonths();
    const any = groups.length + monthGroups.length > 0;
    const recs = v_flex().min_w(0).child(this.title("The year", null, t))
      .when(any, (d) => d.w(RECORDS_W).flex_none())
      .when(!any, (d) => d.flex_1());
    const line = (label, value) => recs.child(h_flex().h(ROW_H).items_center().text_size(BODY)
      .child(div().flex_1().text_color(t.dim).child(label)).child(div().font_family(MONO).child(value)));
    if (rec) {
      line("Busiest day", rec.busiest ? `${date(rec.busiest.day)}, ${tokens(rec.busiest.T)}` : "—");
      line("Active days", rec.days ? `${rec.active} of ${rec.days}` : "—");
      line("Longest streak", `${rec.streak} ${rec.streak === 1 ? "day" : "days"}`);
    }
    // The earlier weeks, per agent, once there are any: to the right edge. One agent's bars are
    // twice as tall, so the block is as tall with one agent as with two.
    let ew = null;
    const areaW = Math.max(EARLIER_PITCH_MIN, lay.earlierW - EARLIER_LABEL - 8 - 6 - EARLIER_PCT);
    if (any) ew = v_flex().flex_1().min_w(0);
    if (groups.length) {
      ew.child(this.title("Earlier weeks", null, t));
      const h = groups.length === 1 && !monthGroups.length ? 2 * EARLIER_H + 8 : EARLIER_H;
      // One pitch for both rows, from the room between the label and the percentage and the
      // longer row, so the rows' weeks line up from the newest.
      const most = Math.min(Math.max(...groups.map(([, e]) => e.length)), Math.floor(areaW / EARLIER_PITCH_MIN));
      const pitch = Math.min(areaW / most, EARLIER_BAR_MAX / 0.7);
      groups.forEach(([agent, earlier], i) => ew.child(this.earlierWeeks(t, agent, earlier.slice(-most), h, pitch).when(i > 0, (d) => d.mt(8))));
    }
    // Copilot's months: a title and a row of their own, not lined up with the weeks.
    if (monthGroups.length) {
      const [agent, earlier] = monthGroups[0];
      const most = Math.min(earlier.length, Math.floor(areaW / EARLIER_PITCH_MIN));
      const pitch = Math.min(areaW / most, EARLIER_BAR_MAX / 0.7);
      ew.child(this.title("Earlier months", null, t).when(groups.length > 0, (d) => d.mt(8)))
        .child(this.earlierWeeks(t, agent, earlier.slice(-most), groups.length ? EARLIER_H : 2 * EARLIER_H + 8, pitch));
    }
    // The week or month under the pointer, on a line of its own under the bars: always there, so
    // nothing moves, and what is longer than the column goes on to a second line, never cut.
    if (ew) ew.child(div().mt(5).min_h(14).line_height("14px").text_size(LABEL).text_color(t.dim).child(this.earlierWords(groups.length)));
    if (lay.yearOne) {
      const row = h_flex().items_start().gap(YEAR_GAP).child(cal).child(recs);
      if (ew) row.child(ew);
      return el.child(row);
    }
    const under = h_flex().mt(14).items_start().gap(YEAR_GAP).child(recs);
    if (ew) under.child(ew);
    return el.child(cal).child(under);
  }

  // An agent's weeks before this one, oldest left, on one scale to 100%, colored by where they
  // ended, `h` px tall, `pitch` apart, the newest against the percentage. A week that ran dry
  // has a cap in the foreground color on its bar, so it doesn't differ from a tight one by color
  // alone. A Codex week whose reset moved, so it ended before its week was out (`ended`), has a
  // dashed outline over its slot. The pointer on a week names it under the bars (hoverWeek).
  earlierWeeks(t, agent, shown, h, pitch) {
    const bw = Math.max(4, Math.min(EARLIER_BAR_MAX, Math.round(pitch * 0.7)));
    // Each week a bar on a track of the full height, so a low week reads as low.
    const area = div().relative().h(h).w(Math.ceil(shown.length * pitch)).flex_none();
    shown.forEach((wk, i) => {
      // A week cut short (its reset moved): a dashed outline on its track, the fill and the cap
      // inset 2 px inside it, so the dashes show on a full bar too.
      const o = wk.ended ? 2 : 0, fw = bw - 2 * o, fh = h - 2 * o;
      const v = Math.max(2, Math.min(100, wk.peak) / 100 * fh);
      const on = this.hoverWeek?.agent === agent && this.hoverWeek?.resets === wk.resets;
      const bar = div().id(`usage-ew-${agent}-${i}`).absolute().left(Math.round(i * pitch + (pitch - bw))).top(0).w(bw).h(h)
        .on_hover((hov, cx) => {
          if (hov) { if (!on) { this.hoverWeek = { agent, resets: wk.resets, peak: wk.peak, ended: wk.ended }; cx.notify(); } }
          else if (this.hoverWeek?.agent === agent && this.hoverWeek?.resets === wk.resets) { this.hoverWeek = null; cx.notify(); }
        })
        .child(div().absolute().left(0).top(0).w(bw).h(h).rounded(1.5).bg(on ? t.selected : t.hover)
          .when(o > 0, (d) => d.border(1).border_dashed().border_color(t.muted)))
        .child(div().absolute().left(o).top(o + fh - v).w(fw).h(v).rounded(1.5).bg(levelColor(endLevel(wk.peak), t)));
      if (wk.peak >= 100) bar.child(div().absolute().left(o).top(o).w(fw).h(2).rounded_t(1.5).bg(t.foreground));
      area.child(bar);
    });
    const last = shown[shown.length - 1];
    return h_flex().h(h).items_end().text_size(LABEL)
      .child(h_flex().w(EARLIER_LABEL).flex_none().gap(6).items_center().text_color(t.muted).child(agentIcon(agent, 12)).child(div().min_w(0).truncate().id(`earlier-name-${agent}`).tooltip(displayName(agent)).child(displayName(agent))))
      .child(div().flex_1().min_w(8))
      .child(area)
      .child(div().w(EARLIER_PCT).ml(6).flex_none().text_right().text_color(t.dim).font_family(MONO).child(`${Math.round(last.peak)}%`));
  }

  // The earlier week or month under the pointer in words, "" with none. A week names its agent
  // when there are two rows of weeks.
  earlierWords(rows) {
    const hw = this.hoverWeek;
    if (!hw) return "";
    const peak = hw.peak >= 100 ? "ran dry" : `${Math.round(hw.peak)}%`;
    if (hw.agent === "copilot") return `${monthOf(hw.resets)}: ${peak}`;
    const who = rows > 1 ? `${displayName(hw.agent)}, ` : "";
    return `${who}${weekSpan(hw.resets, hw.ended)}: ${peak}${hw.ended ? `, reset ${early(hw.resets - hw.ended)} early` : ""}`;
  }

  dayWords(y, i) {
    const d = shiftDay(y.first, i);
    const v = y.vals[i];
    const name = `${WEEKDAYS[new Date(d).getDay()]} ${date(d)}`;
    if (!v) return `${name}: no record`;
    const [T, cost, msgs] = v;
    if (msgs) return `${date(d)}: ${commas(msgs)} messages`;
    return `${name}: ${tokens(T)} tokens${cost > 0 ? `, ${money(cost)}` : ""}`;
  }

  // ---------------------------------------------------------------- the layout

  // The layout for the dialog's size (px at zoom 1, from the root's on_size_change): whether the
  // charts sit side by side, whether the lower zone has three columns and the year one row, the
  // calendar's pitch, the earlier weeks' width, and the heights of the charts and of the lower
  // columns. When everything fits, the charts get what the lower columns leave over their least;
  // when it doesn't, the charts fill the first screen with the zone "will it last" and the rest
  // scrolls.
  fit(rv) {
    const W = this.dims?.width ?? 1280, H = this.dims?.height ?? 1040;
    const clamp = (v, a, b) => Math.max(a, Math.min(b, Math.round(v)));
    const n = this.rulerRows(W - 2 * PAD).length;
    const waitingH = this.reading().waiting.length * NAME_H;
    const rulersH = n ? n * RULER_H + (n - 1) * RULER_GAP + waitingH : waitingH || NAME_H + 12;
    const earlier = this.earlierGroups().length + this.earlierMonths().length > 0;
    const yearOne = W >= YEAR_ONE_ROW;
    const inner = W - 2 * PAD;
    const calRoom = inner - YEAR_LABELS - (yearOne ? YEAR_GAP + RECORDS_W + (earlier ? YEAR_GAP + EARLIER_W_MIN : 0) : 0);
    const pitch = clamp(Math.floor(calRoom / YEAR_WEEKS), PITCH_MIN, PITCH_MAX);
    const calW = YEAR_LABELS + YEAR_WEEKS * pitch + 2 * CELL_GAP;
    const earlierW = yearOne ? inner - calW - YEAR_GAP - RECORDS_W - YEAR_GAP : inner - RECORDS_W - YEAR_GAP;
    const yearH = 1 + 10 + 15 + 7 * pitch + 5 + 14 + 10 + (yearOne ? 0 : 14 + 28 + 3 * ROW_H);
    const three = W >= THREE_COLUMNS;
    const burn = this.burnLines();
    // Three limits sit side by side from WIDE_THREE; two from WIDE_CHARTS.
    const count = this.weekly().length;
    const wideAt = count > 3 ? Infinity : count > 2 ? WIDE_THREE : WIDE_CHARTS;
    const notes = this.reading().verdicts.length;
    const stackNotes = W < wideAt && notes > 1;
    const headlineH = !notes ? 0 : stackNotes ? STACKED_HEADLINE_H + (notes - 2) * STACKED_NOTE_H : HEADLINE_H;
    const one = HEAD_H + headlineH + rulersH + (count ? CHART_FIXED + burnH(burn) : 0) + (this.failed ? 36 : 0);
    const spare = H - one - 1 - TOOLBAR_H - yearH;
    let chart, lower;
    if (!count) {
      chart = 0;
      lower = clamp(spare, LOWER_MIN, LOWER_MAX);
    } else if (three && spare >= CHART_MIN + LOWER_MIN) {
      chart = clamp(spare - LOWER_MIN, CHART_MIN, CHART_MAX);
      lower = clamp(spare - chart, LOWER_MIN, LOWER_MAX);
    } else {
      chart = clamp(H - one - 6, CHART_MIN, CHART_MAX - 20);
      lower = LOWER_MIN;
    }
    // With four remote rows the minimum height still leaves four rows for
    // Models. Let the body grow to keep that space for larger machine lists.
    if (three) {
      const boxes = (rv?.machines ?? []).filter(m => m.box !== null && !this.folds[`machine:${m.m || "here"}`]);
      const warnings = this.dockerWarnings();
      const extra = (this.snap?.machines?.length ?? 0) + boxes.length + warnings.length + (warnings.length ? 1 : 0);
      lower = Math.max(lower, LOWER_MIN + (extra - 4) * ROW_H);
    }
    return { W, H, stackNotes, headlineH, wide: W >= wideAt, three, yearOne, pitch, earlierW, chart, lower, burn };
  }

  // Burning now's lines, the same for every chart: as many as the fuller agent has (its rows and
  // its "N more" line), at least one.
  burnLines() {
    const r = this.snap?.recent;
    if (!r) return 1;
    let most = 1;
    for (const agent of this.weekly()) { const b = r[agent]; if (b) most = Math.max(most, b.rows.length + (b.more > 0 ? 1 : 0)); }
    return most;
  }

  // ---------------------------------------------------------------- render

  render(cx) {
    if (this.glance) return this.glance.render(cx);
    if (this.preferences) return this.preferences.render(cx);
    if (this.redirect) return div().size_0();
    if (this.disabled || this.obsolete || !this.currentMode()) {
      if (!this.closing && !checking()) {
        this.closing = true;
        cx.spawn(async cx => {
          await cx.sleep(0);
          this.timer?.cancel();
          if (this.overlay) closeOverlay(this.overlay);
          if (this.disabled) notify({ title: "Agent Usage is off", body: "Turn it on in Power Tools Settings → Features." });
        });
      }
      return div().size_0();
    }
    if (this.simple) {
      const poll = this.localPoll ?? (sidebar?.timer ? sidebar : null);
      if (!poll) {
        cx.spawn(async cx => {
          await cx.sleep(0);
          if (!sidebar?.timer && !this.localPoll && this.currentMode()) {
            this.startPoll(cx);
            cx.notify();
          }
        });
        return div().size_0();
      }
      this.localPoll?.follow(cx);
      return compactView(this, poll);
    }
    const t0 = Date.now();
    const el = this.draw(cx);
    this.drawMost = Math.max(this.drawMost, Date.now() - t0);
    return el;
  }

  draw(cx) {
    const t = theme();
    const enabled = agentsOn(shared);
    this.followSettings(cx, enabled);
    this.followCodex(cx);
    const root = v_flex().id("usage").size_full().min_h(0).bg(t.popover).text_color(t.foreground).text_size(BODY)
      .track_focus(this.handle).tab_index(0).tab_stop(false)
      .on_key_down((e, cx) => this.key(e, cx))
      .on_size_change((size, cx) => {
        const z = this.zoom();
        const d = { width: size.width / z, height: size.height / z };
        if (!this.dims || Math.abs(d.width - this.dims.width) > 1 || Math.abs(d.height - this.dims.height) > 1) { this.dims = d; cx.notify(); }
      })
      .child(this.header(t));
    const body = v_flex().id("usage-body").flex_1().min_h(0).overflow_y_scroll();
    if (this.failed) {
      const hidden = this.hidden();
      body.child(h_flex().flex_none().px(PAD).py(8).gap(12).items_center().border_b(1).border_color(t.border).text_size(BODY)
        .child(div().id("usage-failure").flex_1().min_w(0).truncate().text_color(t.ansi1)
          .when(!hidden, el => el.tooltip(this.failed)).child(failureMessage(this.failed, hidden)))
        .child(div().id("usage-retry").tab_index(0).role("button").focus(s => s.border_1().border_color(t.accent)).px(8).py(3).rounded(5).cursor_pointer().text_color(t.muted)
          .hover((st) => st.bg(t.hover).text_color(t.foreground))
          .on_click((_e, cx) => cx.spawn(async (cx) => this.collect(cx)))
          .child("Try again")));
    }
    // Totals combine agents. While their selection changes, show just the individual
    // readings we already have until the collector returns that selection's totals.
    const prefs = quotaPrefs(shared);
    const matching = this.matches(enabled, prefs);
    if (!matching && (this.snap || shared(DASHBOARD_LIMITS))) {
      const limits = shared(DASHBOARD_LIMITS) ?? {};
      const value = id => enabled.includes(id) ? limits[id] : null;
      const rows = widgetRows(value("claude"), value("codex"), Date.now(), value("copilot"), value("agy"), limits.quotas, prefs, enabled.includes("copilot") ? limits.online : []);
      const list = v_flex().px(PAD).py(10);
      for (const row of rows) {
        list.child(this.quotaRow(t, row.agent, row.reset ? row.words : `${row.pct}%`));
      }
      if (!this.failed) list.child(div().text_size(BODY).text_color(t.muted).child("Updating usage…"));
      return root.child(body.child(list));
    }
    this.relink(cx);
    const rv = this.snap ? this.ensure(cx) : null;
    this.colors = this.palette(rv ?? this.snap?.ranges?.[this.range]);
    const range = RANGES.find((r) => r.id === this.range);
    const lay = this.fit(rv);
    // Zone one: will it last.
    if (lay.headlineH) body.child(this.headline(t, lay));
    body.child(this.rulers(t));
    if (lay.chart) body.child(this.charts(t, lay));
    // Zone two: where it went. Three columns, or two with Models and Machines under them.
    const two = v_flex().flex_none().pt(10).border_t(1).border_color(t.border).child(this.toolbar(t, rv, range, lay));
    const top = h_flex().flex_none().h(lay.lower).child(this.projects(t, rv, lay)).child(this.middle(t, rv, lay));
    if (lay.three) two.child(top.child(this.models(t, rv, lay)));
    else two.child(top).child(h_flex().flex_none().items_start().pb(12).child(this.models(t, rv, lay)).child(this.machines(t, rv, false)));
    body.child(two);
    // Zone three: the year.
    body.child(this.year(t, lay));
    this.build(cx);
    return root.child(body);
  }
}
