// What the dashboard shows, worked out from the collectors' documents. Nothing in it touches the
// app, so it runs under node: test a change to it there (reduce.test.mjs), against a real
// collect.mjs answer.
//
// Tokens are the unit everywhere (total: input, output, cache write and cache read); every figure
// also carries its dollars (Claude Code's own cost, and Codex's estimate from the collector's
// price table) and how much of them is an estimate (`est`, in dollars).
//
//   prepare()    the documents of every machine as one set of rows, each tagged with its
//                machine, project keys and names, the freshest limit readings, the biggest
//                sessions and what each project spent in the last hour ("Burning now")
//   weekView()   one agent's weekly limit: bands, even pace, projection, what each project ate,
//                the earlier weeks
//   rangeView()  the range's figures, its bars and the three columns, for one range and filter
//   yearView()   the calendar of the last 53 weeks and its records
//
// A row of a plugin eval run (`where: "eval"`) is its project's like any other, may have a cost
// and no tokens, and is not Claude's transcripts (firstClaude).
//
// An other model's row (issue #38: a model that is not its agent's vendor's, by the collector's
// `other` and the person's rules, model-rules.js) is agent "other": its tokens count everywhere
// tokens do, never in an agent's weekly limit or its Burning now. Its cost is never the one the
// collector printed (Claude Code's made-up one): it is worked out here from the person's price for
// the model, an estimate, and there is none without a price. `from` keeps the agent that ran it.
//
// Copilot (agent "copilot") is its own agent whatever model it ran: the Other models' rules don't
// apply to it. Its rows have no cost and carry `pr`, what they were charged in its plan's unit: AI
// Credits (`credits` on the data and its views) on a plan its cache says is billed by tokens,
// from the collector's `aiu` (issue #53), else premium requests, their calls' multipliers (the
// collector's `pr`). A call
// on the person's own key (`byok`) is an other model's row (from "copilot"), out of its limit. Its
// limit is a month's (`copilot.month`), drawn by weekView with a day a slot.
//
// Every part of a v2 or v3 document (top, recent, limits.*.weeks, took.docker) is optional: an
// older document leaves that part out. The results are plain data, small enough to keep as the
// snapshot shown at the next open.

import { activeTime, chartForecast, burn, WEEK_MS, HOUR_MS, MONTH_MAX_DAYS } from "./pace.js";
import { isOther, priceFor, priceOf } from "./model-rules.js";
import { subscriptionReadings, copilotReadings, mergeAgy, codexFiveHour } from "./subscriptions.js";
import { AGENT_IDS, QUOTA_AGENT_IDS, usesOtherRules } from "./usage-agents.js";

export const DAY_MS = 86_400_000;
// Colored projects of a weekly limit: the rest are one band.
export const TOP = 4;
// The colors of the page: the projects past them are "other".
export const COLORS = 6;
// What each limit's points are kept for: the rest are summed.
const POINTS_MOST = 12;
// A range longer than this many days has one bar a week.
const WEEKLY_AFTER = 90;
// The projects of a range that get a sparkline.
const SPARK_MOST = 24;
// The biggest sessions listed: those at or over the range's average, at least and at most.
const SESSIONS_LEAST = 3, SESSIONS_MOST = 6;
// The calendar's columns.
export const YEAR_WEEKS = 53;
// Folders whose projects are summed as one row.
const SCRATCH = ["/private/tmp/", "/private/var/", "/tmp/", "/var/folders/"];
export const SCRATCH_KEY = "scratch";
// The `box` of a machine's plugin eval runs in Machines: listed under it as a container is. No
// container's name has a NUL.
export const EVAL_BOX = "\u0000evals";

export const RANGES = [
  { id: "day", label: "24 hours", title: "Last 24 hours", before: "the day before", empty: "Nothing ran in the last 24 hours." },
  { id: "week", label: "7 days", title: "Last 7 days", before: "the 7 days before", empty: "Nothing ran in the last 7 days." },
  { id: "month", label: "30 days", title: "Last 30 days", before: "the 30 days before", empty: "Nothing ran in the last 30 days." },
  { id: "all", label: "All", title: "Everything on record", before: null, empty: "Nothing on record yet." },
];

export const WEEKDAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
export const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

const pad = (n) => (n < 10 ? "0" : "") + n;
export const dayString = (ms) => { const t = new Date(ms); return `${t.getFullYear()}-${pad(t.getMonth() + 1)}-${pad(t.getDate())}`; };
export function dayMs(d) {
  const [y, m, dd] = d.split("-").map(Number);
  return new Date(y, m - 1, dd).getTime();
}
// Local days, by the calendar: a day with a clock change is not 24 hours long.
export function shiftDay(ms, k) {
  const t = new Date(ms);
  return new Date(t.getFullYear(), t.getMonth(), t.getDate() + k).getTime();
}
// 412M, 5.1M, 28k: one decimal under 10, none above. A value that rounds to 1000 of a unit is
// said in the next one ("1B", not "1000M").
const UNITS = [[1e3, "k"], [1e6, "M"], [1e9, "B"], [1e12, "T"]];
export function tokens(v) {
  const say = (x, u) => `${x < 10 ? Math.round(x * 10) / 10 : Math.round(x)}${u}`;
  const round = (x) => (x < 10 ? Math.round(x * 10) / 10 : Math.round(x));
  for (let i = UNITS.length - 1; i >= -1; i--) {
    const [d, u] = i >= 0 ? UNITS[i] : [1, ""];
    if (v < d && i >= 0) continue;
    if (round(v / d) >= 1000 && i + 1 < UNITS.length) return say(v / UNITS[i + 1][0], UNITS[i + 1][1]);
    return i >= 0 ? say(v / d, u) : String(Math.round(v));
  }
  return String(Math.round(v));
}

// A weekly window that ends at `resets`, as its days: "9–15 Nov", "30 Nov – 6 Dec". Its last
// day is the one 12 hours before the reset (a reset on Sunday morning ends the week on Saturday).
// A week that `ended` early (a Codex window cut short) ends on that day instead.
export function weekSpan(resets, ended) {
  const a = new Date(resets - 7 * DAY_MS), b = new Date(ended ?? resets - 12 * 3_600_000);
  if (a.getMonth() === b.getMonth()) return `${a.getDate()}–${b.getDate()} ${MONTHS[b.getMonth()]}`;
  return `${a.getDate()} ${MONTHS[a.getMonth()]} – ${b.getDate()} ${MONTHS[b.getMonth()]}`;
}

export function monday(ms) {
  const t = new Date(ms);
  return new Date(t.getFullYear(), t.getMonth(), t.getDate() - ((t.getDay() + 6) % 7)).getTime();
}
const round2 = (v) => Math.round(v * 100) / 100;

function scratch(p) { return SCRATCH.some((s) => p.startsWith(s) || p === s.slice(0, -1)) || WIN_SCRATCH.test(p); }
// Windows: the system's and the programs' folders, and the user's temporary folder.
const WIN_SCRATCH = /^[a-z]:\/(windows|program files( \(x86\))?|users\/[^/]+\/appdata\/local\/temp)(\/|$)/i;
// A Windows path: a drive letter, then a slash either way (C:\Users\me\app). Only these are
// rewritten: on macOS and Linux a backslash is a legal character in a folder's name.
const WIN_PATH = /^[a-z]:[\\/]/i;
// A Windows path the way the rest reads paths: "/" between its parts, the drive letter upper case.
function slashes(p) { return WIN_PATH.test(p) ? p[0].toUpperCase() + p.slice(1).replace(/\\/g, "/") : p; }
// What two paths are compared by: a Windows folder is the same in any case (C:/Code, c:/code).
function fold(p) { return WIN_PATH.test(p) ? p.toLowerCase() : p; }
// The home folder or above it, too wide to be a project: /Users/me, /home/me. On Windows the
// drive's root, C:/Users and C:/Users/me, so D:/app is a project, as /Volumes/Ext/app is on a Mac.
function homeLike(p) {
  if (!WIN_PATH.test(p)) return p.split("/").filter(Boolean).length <= 2;
  return /^[a-z]:\/?$/i.test(p) || /^[a-z]:\/users(\/[^/]+)?\/?$/i.test(p);
}
function base(p) { const s = p.replace(/\/+$/, ""); const i = s.lastIndexOf("/"); return i >= 0 ? s.slice(i + 1) || s : s; }
function parent(p) { const s = p.replace(/\/+$/, ""); const i = s.lastIndexOf("/"); return i > 0 ? base(s.slice(0, i)) : ""; }
// The folders above a project, the nearest first: /one/code/app gives ["code", "one"].
function above(p) { return p.replace(/\/+$/, "").split("/").slice(0, -1).filter(Boolean).reverse(); }
// A folder's name as two projects' folders are compared by: on Windows the same in any case.
function same(x, s) { return WIN_PATH.test(x.path) ? s.toLowerCase() : s; }
// What tells projects of one name on one machine apart: for each, the folders above it, as few
// as make them all differ ("one/code" and "two/code" for /one/code/app and /two/code/app), the
// same number for each, or all a shorter path has. Two paths that differ only by a slash at the
// end or a doubled one are two projects with the same folders, and get the same mark.
function apart(list) {
  const ups = list.map((x) => above(x.path));
  const most = Math.max(...ups.map((u) => u.length));
  let n = 1;
  while (n < most && new Set(ups.map((u, i) => same(list[i], u.slice(0, n).join("/")))).size < list.length) n++;
  return ups.map((u) => u.slice(0, n).reverse().join("/"));
}

const listOf = (v) => (Array.isArray(v) ? v.filter((x) => typeof x === "string") : []);

// docs: [{ machine: null | name, doc }], every one that answered. rules, prices: the person's say
// on which models are other, and what they cost (model-rules.js).
export function prepare(docs, now, rules = {}, prices = {}) {
  const days = new Map();
  const day = (d) => { let v = days.get(d); if (v === undefined) { v = dayMs(d); days.set(d, v); } return v; };
  const hours = new Map();
  const hour = (d, h) => {
    const k = d + h;
    let v = hours.get(k);
    if (v === undefined) { const [y, m, dd] = d.split("-").map(Number); v = new Date(y, m - 1, dd, h).getTime(); hours.set(k, v); }
    return v;
  };
  const projects = new Map();
  const project = (m, p) => {
    p = slashes(p);
    if (scratch(p)) {
      if (!projects.has(SCRATCH_KEY)) projects.set(SCRATCH_KEY, { key: SCRATCH_KEY, name: "Other folders", dim: "", path: null, machine: null });
      return SCRATCH_KEY;
    }
    const key = `${m ?? ""}\n${fold(p)}`;
    if (!projects.has(key)) projects.set(key, { key, name: base(p) || p, dim: "", path: p, machine: m, parent: parent(p) });
    return key;
  };
  const rows = [];
  const sessions = [];
  const top = [];
  const recent = new Map();
  const docker = {};
  const limits = { claude: null, codex: null };
  let older = null, firstClaude = null, firstDay = null, tz = null, blocked = false;
  let firstRecord = null;
  // Every model each agent ran, with its tokens and what the collectors judged it (any machine
  // judging it other): for Agent Usage settings.
  const models = new Map();
  // Copilot's unit: AI Credits when the newest reading says the plan is billed by tokens (`tb`)
  // and some machine's records carry them; else premium requests, the calls' multipliers, as
  // before issue #53. In credits, a row whose records carry none has no charge (`pr` undefined):
  // an older Copilot CLI's, or a day kept in history whose files are gone.
  let credits = false, newest = null;
  for (const { doc } of docs) {
    if (!doc || !Array.isArray(doc.rows)) continue;
    const l = doc.limits?.copilot;
    if (l && (!newest || l.at > newest.at)) newest = l;
    if (!credits) credits = doc.rows.some((r) => r.agent === "copilot" && typeof r.aiu === "number");
  }
  if (newest?.tb !== true) credits = false;
  const charged = (x, pr, aiu) => { const v = x[credits ? aiu : pr]; return typeof v === "number" ? v : credits ? undefined : 0; };
  for (const { machine, doc } of docs) {
    if (!doc || !Array.isArray(doc.rows)) continue;
    // Other, by the person's rules, and else by this machine's collector. → false, or the model's
    // price: { in, out, cached? }, null without one.
    const auto = Object.fromEntries(AGENT_IDS.filter(usesOtherRules).map((id) => [id, new Set(listOf(doc.other?.[id]))]));
    const memo = new Map();
    const other = (agent, model) => {
      if (!usesOtherRules(agent)) return false;
      const k = `${agent}\n${model}`;
      let v = memo.get(k);
      if (v === undefined) {
        v = isOther(rules, model, auto[agent].has(model)) ? { price: priceFor(prices, model) } : false;
        memo.set(k, v);
        const seen = models.get(k) ?? { agent, model, auto: false, T: 0 };
        if (auto[agent].has(model)) seen.auto = true;
        models.set(k, seen);
      }
      return v;
    };
    if (machine === null) { older = doc.older ?? null; tz = doc.tz ?? null; }
    if (doc.took?.volumesBlocked) blocked = true;
    if (typeof doc.took?.docker === "string") docker[machine ?? ""] = doc.took.docker;
    for (const id of QUOTA_AGENT_IDS) {
      const reading = doc.limits?.[id];
      if (id === "agy" && reading) {
        limits[id] = mergeAgy(limits[id], { ...reading, weekMachine: machine, shortMachine: machine }, now);
      } else if (reading && (!limits[id] || reading.at > limits[id].at)) {
        limits[id] = id === "copilot" ? { ...reading, cacheMachine: machine } : reading;
      }
    }
    for (const r of doc.rows) {
      const p = project(machine, r.project ?? "");
      const dm = day(r.d);
      if (firstDay === null || dm < firstDay) firstDay = dm;
      // A plugin eval's result is no transcript: Claude's record starts with the transcripts.
      const ev = r.where === "eval";
      if (!ev && (firstRecord === null || dm < firstRecord)) firstRecord = dm;
      if (r.agent === "claude" && !ev && (firstClaude === null || dm < firstClaude)) firstClaude = dm;
      const tok = [r.in ?? 0, r.out ?? 0, r.cw ?? 0, r.cr ?? 0];
      const model = r.model ?? "unknown";
      const cop = r.agent === "copilot";
      const oth = cop ? (r.byok === true ? { price: null } : false) : other(r.agent, model);
      if (usesOtherRules(r.agent)) models.get(`${r.agent}\n${model}`).T += tok[0] + tok[1] + tok[2] + tok[3];
      // An other model's printed cost is the one Claude Code made up: its cost is the person's
      // price for it, an estimate, or none.
      const priced = oth ? oth.price !== null : typeof r.cost === "number";
      const cost = !priced ? 0 : oth ? priceOf(oth.price, tok) : r.cost;
      rows.push({
        t: r.h === null || r.h === undefined ? null : hour(r.d, r.h), day: dm, a: oth ? "other" : r.agent, from: r.agent, m: machine,
        box: r.where === "container" ? (r.box ?? "container") : null, ev, p, model, sub: !!r.sub,
        n: r.n ?? 0, cost, priced, est: cost > 0 && (oth || r.est === true) ? cost : 0,
        // Tokens: input (uncached, for both agents: the collector takes Codex's cached input out of
        // its input), output, cache write, cache read; T is their total.
        tok, T: tok[0] + tok[1] + tok[2] + tok[3],
        ...(cop && !oth ? { pr: charged(r, "pr", "aiu") } : {}),
      });
    }
    for (const s of doc.sessions ?? []) {
      sessions.push({ day: day(s.d), p: project(machine, s.project ?? ""), n: s.n ?? 0 });
    }
    for (const s of Array.isArray(doc.top) ? doc.top : []) {
      if (!s || !Number.isFinite(s.last)) continue;
      const from = typeof s.agent === "string" && s.agent ? s.agent : "claude";
      let cost = typeof s.cost === "number" ? s.cost : null;
      const tok = typeof s.tok === "number" ? s.tok : 0;
      // Its other models' printed cost is taken out, and what the person's prices make of their
      // tokens (use[2..5], by kind) is put in; a session mostly on them is other.
      // A Copilot session's calls on the person's own key (byokTok) are an other model's.
      let otherTok = s.agent === "copilot" && typeof s.byokTok === "number" ? s.byokTok : 0, added = 0, hasPrice = false;
      for (const [model, use] of Object.entries(s.models && typeof s.models === "object" ? s.models : {})) {
        const oth = Array.isArray(use) && other(from, model);
        if (!oth) continue;
        otherTok += typeof use[0] === "number" ? use[0] : 0;
        if (cost !== null && typeof use[1] === "number") cost = Math.max(0, cost - use[1]);
        if (oth.price) { hasPrice = true; added += priceOf(oth.price, use.slice(2, 6)); }
      }
      if (hasPrice) cost = (cost ?? 0) + added;
      const agent = tok > 0 && otherTok * 2 > tok ? "other" : from;
      if (agent === "other" && !hasPrice && cost !== null && cost < 0.005) cost = null;
      top.push({
        p: project(machine, s.project ?? ""), agent, from,
        title: typeof s.title === "string" && s.title.trim() ? s.title.trim() : null, last: s.last,
        tok, cost, est: cost === null ? 0 : s.est === true ? cost : Math.min(cost, added), sub: typeof s.sub === "number" ? s.sub : 0,
        ...(from === "copilot" ? { pr: charged(s, "pr", "aiu") } : {}),
      });
    }
    // What each project spent in the last hour, one entry a project and agent (its machines
    // together): each agent's Burning now lists its own, as percent of its own limit.
    // An other model's are "other": no agent's Burning now lists them. An entry without a model is
    // an older collector's, the whole project's.
    for (const x of Array.isArray(doc.recent) ? doc.recent : []) {
      if (!x || !(x.n60 > 0 || x.cost60 > 0)) continue;
      const p = project(machine, x.project ?? "");
      addRecent(recent, p, (x.agent === "copilot" && x.byok === true) || (typeof x.model === "string" && other(x.agent, x.model)) ? { ...x, agent: "other", cost60: 0, cost15: 0 }
        : x.agent === "copilot" ? { ...x, pr60: charged(x, "pr60", "aiu60") } : x);
    }
  }
  // Only a project with a reply in the last hour, of that agent.
  for (const [k, x] of recent) if (!(x.n60 > 0)) recent.delete(k);
  // The home folder, and folders that hold two or more projects right inside them (a
  // "Projects" folder), are no project: their rows join "Other folders". A project with one
  // project folder inside it (a plugin, a website) stays a project.
  const other = new Map();
  const list = [...projects.values()].filter((x) => x.key !== SCRATCH_KEY);
  for (const x of list) {
    const home = homeLike(x.path);
    const base = fold(x.path).replace(/\/+$/, "") + "/";
    const children = list.filter((y) => y !== x && y.machine === x.machine && fold(y.path).startsWith(base) && !y.path.slice(base.length).includes("/")).length;
    if (home || children >= 2) other.set(x.key, SCRATCH_KEY);
  }
  if (other.size) {
    if (!projects.has(SCRATCH_KEY)) projects.set(SCRATCH_KEY, { key: SCRATCH_KEY, name: "Other folders", dim: "", path: null, machine: null });
    for (const k of other.keys()) projects.delete(k);
    for (const r of rows) r.p = other.get(r.p) ?? r.p;
    for (const x of sessions) x.p = other.get(x.p) ?? x.p;
    for (const x of top) x.p = other.get(x.p) ?? x.p;
    const merged = new Map();
    for (const x of recent.values()) addRecent(merged, other.get(x.p) ?? x.p, x);
    recent.clear();
    for (const [k, v] of merged) recent.set(k, v);
  }
  // A name shared by two projects gets what tells them apart beside it: the parent folder when
  // every parent differs. Else, for those on one machine, as many folders above as differ (`dim`),
  // and the machine when they are not all on one (`far`, set only here). The machine is named by
  // the dialog, which knows what this computer is called, so no name of it is written here.
  const byName = new Map();
  for (const pr of projects.values()) {
    // "Other folders" has no path, so it gets no mark and is compared with nothing.
    if (pr.key === SCRATCH_KEY) continue;
    const l = byName.get(pr.name) ?? []; l.push(pr); byName.set(pr.name, l);
  }
  const others = projects.get(SCRATCH_KEY)?.name;
  for (const l of byName.values()) {
    // A folder that is itself named "Other folders" shares its name with that row, also alone.
    if (l.length + (l[0].name === others ? 1 : 0) < 2) continue;
    if (new Set(l.map((x) => same(x, x.parent))).size === l.length) { for (const x of l) x.dim = x.parent; continue; }
    const far = new Set(l.map((x) => x.machine)).size > 1;
    const byMachine = new Map();
    for (const x of l) { const near = byMachine.get(x.machine) ?? []; near.push(x); byMachine.set(x.machine, near); }
    for (const near of byMachine.values()) {
      const marks = near.length > 1 ? apart(near) : [""];
      near.forEach((x, i) => { x.dim = marks[i]; x.far = far; });
    }
  }
  top.sort((a, b) => b.tok - a.tok);
  // blocked: OrbStack's volumes did not answer on some machine (collector v1).
  return {
    now, rows, sessions, projects: Object.fromEntries(projects), ...limits, ...(credits ? { credits: true } : {}), older, firstClaude, firstRecord, firstDay, tz, blocked,
    top, docker, hasRecent: docs.some(({ doc }) => Array.isArray(doc?.recent)),
    models: [...models.values()].sort((a, b) => (a.agent < b.agent ? -1 : a.agent > b.agent ? 1 : b.T - a.T || (a.model < b.model ? -1 : 1))),
    recent: [...recent.values()].sort((a, b) => b.tok60 - a.tok60 || b.n60 - a.n60 || (a.p < b.p ? -1 : a.p > b.p ? 1 : 0))
      .map((x) => ({ ...x, cost60: round2(x.cost60) })),
  };
}

// One entry a project and agent ("other" for other models): { p, agent, tok60, cost60, est, n15,
// n60, last }, and what Copilot was charged in the last hour, in its unit (pr60: left out when
// none of its calls say, as records without credits in a collection counted in credits).
function addRecent(map, p, x) {
  const agent = typeof x.agent === "string" && x.agent ? x.agent : "claude";
  const k = `${agent}\n${p}`;
  const o = map.get(k) ?? { p, agent, tok60: 0, cost60: 0, est: false, n15: 0, n60: 0, last: 0 };
  const cost = x.cost60 ?? 0;
  o.tok60 += x.tok60 ?? 0; o.cost60 += cost; o.n15 += x.n15 ?? 0; o.n60 += x.n60 ?? 0;
  if (cost > 0 && (x.est || agent === "codex")) o.est = true;
  o.last = Math.max(o.last, x.last ?? 0);
  if (agent === "copilot" && x.pr60 != null) o.pr60 = (o.pr60 ?? 0) + x.pr60;
  map.set(k, o);
}

// Each agent's Burning now: its first `most` projects of the last hour (by tokens), and what is
// left as a count and tokens. → { claude: { rows, more, moreTok }, codex: { ... } }, one for each
// of `agents`.
export function burning(recent, most, agents = ["claude", "codex"]) {
  const out = {};
  for (const agent of agents) {
    const mine = recent.filter((x) => x.agent === agent);
    const rest = mine.slice(most);
    out[agent] = { rows: mine.slice(0, most), more: rest.length, moreTok: rest.reduce((a, x) => a + x.tok60, 0) };
  }
  return out;
}

// A weekly limit's points are put on projects by their cost (Codex's: the estimate); an agent
// with no cost at all in the window, by tokens. Copilot's month's, by what its rows were charged
// (`pr`: AI Credits, or premium requests).
function weigher(rows) {
  for (const r of rows) if (r.pr > 0) return (x) => x.pr ?? 0;
  for (const r of rows) if (r.cost > 0) return (x) => x.cost;
  return (x) => x.T;
}

// The rows of one agent in [start, upto), hourly only (the week fits in the collector's hourly days).
// A month (`daily`) takes the day rows before them too, each at its day's noon.
function windowRows(data, agent, start, upto, daily = false) {
  const out = [];
  for (const r of data.rows) {
    if (r.a !== agent) continue;
    if (r.t !== null) { if (r.t + HOUR_MS > start && r.t < upto) out.push(r); }
    else if (daily && r.day + DAY_MS > start && r.day < upto) out.push({ ...r, t: Math.max(start, r.day + DAY_MS / 2) });
  }
  return out;
}

// The project keys of a window, by weight: the first TOP are its colored ones.
function rank(rows, w) {
  const m = new Map();
  for (const r of rows) { const v = w(r); if (v > 0) m.set(r.p, (m.get(r.p) ?? 0) + v); }
  return [...m].sort((a, b) => b[1] - a[1]);
}

// One agent's weekly limit (`agent`: "claude" or "codex"), at `now`; Copilot's (`agent`
// "copilot") is its month: the same, with a day a slot, its month's length and its earlier
// months, and `month: true`, `pr` (what its rows were charged), `entitlement`, `credits` (`pr` is
// AI Credits, not premium requests) and `tb` (the plan's entitlement is: its cache says it is
// billed by tokens).
export function weekView(data, now, agent = "claude") {
  const month = agent === "copilot";
  const lim = data[agent];
  const week = month ? lim?.month : lim?.week;
  const origin = agent === "agy" ? { shortAt: lim?.shortAt, weekMachine: lim?.weekMachine, shortMachine: lim?.shortMachine } : {};
  const SLOT = month ? DAY_MS : HOUR_MS;
  const len = month ? (week?.resets && week?.start && week.start < week.resets ? week.resets - week.start : 30 * DAY_MS) : WEEK_MS;
  const days = month ? MONTH_MAX_DAYS : undefined;
  const more = month ? { month: true, cacheMachine: lim?.cacheMachine, cacheKey: lim?.cacheKey, ...(lim?.free && { free: lim.free }), entitlement: lim?.entitlement ?? null, unlimited: lim?.unlimited === true,
    credits: data.credits === true, tb: lim?.tb === true } : {};
  // A week cut short: the next window (the current one for the newest) started, its reset less a
  // week, over 3 hours before this one's reset: Codex's server moved the reset or ended it early.
  // `ended` is when that window started. A gap between windows is no move: Codex starts a window
  // at the first use after the last one. Claude's resets are seven days apart: none is marked
  // unless one moves.
  const earlier = (Array.isArray(month ? lim?.months : lim?.weeks) ? (month ? lim.months : lim.weeks) : [])
    .filter((w) => w && typeof w.peak === "number" && (!week?.resets || w.resets < week.resets - (agent === "agy" ? 0 : 3 * HOUR_MS)))
    .sort((a, b) => b.resets - a.resets)
    .map((w, i, all) => {
      const next = (i ? all[i - 1].resets : week?.resets ?? NaN) - WEEK_MS;
      return { resets: w.resets, peak: w.peak, ...(!month && agent !== "agy" && next < w.resets - 3 * HOUR_MS && { ended: next }) };
    })
    .slice(0, month ? 12 : 6).reverse();
  // Without a reading the projects of the last seven days still get their colors.
  if (!week || week.pct == null || !week.resets || week.resets <= now) {
    const rows = windowRows(data, agent, now - (month ? len : WEEK_MS), now, month);
    return { agent, none: true, stale: week?.resets && week.resets <= now ? week.resets : null, top: rank(rows, weigher(rows)).slice(0, TOP).map(([k]) => k), fiveHour: lim?.fiveHour ?? null, at: lim?.at ?? null, ...origin, earlier,
      ...(month ? { ...more, pr: round2(rows.reduce((a, r) => a + (r.pr ?? 0), 0)), tok: rows.reduce((a, r) => a + r.T, 0) } : {}) };
  }
  const end = week.resets, upto = Math.min(now, end);
  // A reply at the exact start (or within a producer's reset rounding)
  // still carries a measured value. Keep the start point before that reply.
  const windowStart = end - len;
  const start = lim.source ? Math.min(windowStart, lim.at - 1) : windowStart;
  const rows = windowRows(data, agent, start, upto, month);
  const wt = weigher(rows);
  const ranked = rank(rows, wt);
  const top = ranked.slice(0, TOP).map(([k]) => k);
  const slot = new Map(top.map((k, i) => [k, i]));
  const slots = Math.max(1, Math.ceil((upto - start) / SLOT));
  const bands = top.length + 1;
  const per = Array.from({ length: bands }, () => new Float64Array(slots));
  let total = 0, cost = 0, tok = 0, est = 0, pr = 0;
  for (const r of rows) {
    cost += r.cost; tok += r.T; est += r.est; pr += r.pr ?? 0;
    const v = wt(r);
    if (!v) continue;
    const i = Math.min(slots - 1, Math.max(0, Math.floor((r.t - start) / SLOT)));
    per[slot.get(r.p) ?? top.length][i] += v;
    total += v;
  }
  const times = [start];
  for (let i = 1; i < slots; i++) times.push(start + i * SLOT);
  times.push(upto);
  // The limit's percentage is not in the rows: the weight so far is scaled to the readings. Where
  // the collector and the statusline kept readings of this week (trail, samples), the curve
  // passes through each of them, the weight between two readings scaled to the rise between
  // them; without any, the whole weight is scaled to today's reading. It only rises, but at a
  // restart (the limit was reset inside the window, `week.restarts`): there it holds until the
  // first lower reading, and falls to it.
  const C = [0];
  for (let i = 0; i < slots; i++) { let x = 0; for (let b = 0; b < bands; b++) x += per[b][i]; C.push(C[i] + x); }
  const costAt = (t) => {
    if (t <= start) return 0;
    for (let i = 0; i < slots; i++) if (t <= times[i + 1]) return C[i] + (C[i + 1] - C[i]) * (t - times[i]) / Math.max(1, times[i + 1] - times[i]);
    return C[slots];
  };
  const samples = Array.isArray(week.samples) ? week.samples : [];
  const readings = [...(Array.isArray(week.trail) ? week.trail : []), ...samples, [lim.at, week.pct]]
    .filter((x) => Array.isArray(x) && Number.isFinite(x[0]) && Number.isFinite(x[1]) && x[0] > start && x[0] <= upto)
    .sort((a, b) => a[0] - b[0]);
  const marks = (Array.isArray(week.restarts) ? week.restarts : []).filter((x) => Array.isArray(x) && Number.isFinite(x[0]));
  const restarts = marks.map((x) => x[0]);
  const pts = [[start, 0, 0]];
  for (const [t, v] of readings) {
    const last = pts[pts.length - 1];
    const fall = restarts.some((r) => r > last[0] && r <= t);
    const pv = fall ? Math.min(100, v) : Math.max(last[1], Math.min(100, v));
    if (t === last[0]) { last[1] = pv; continue; }
    if (fall && pv < last[1] && t - 1 > last[0]) pts.push([t - 1, last[1], costAt(t - 1)]);
    pts.push([t, pv, costAt(t)]);
  }
  // The rate after the last reading: that of the last stretch that weighed anything and didn't fall.
  let tail = total > 0 ? week.pct / total : 0;
  for (let k = pts.length - 1; k > 0; k--) {
    const dc = pts[k][2] - pts[k - 1][2], dv = pts[k][1] - pts[k - 1][1];
    if (dc > 0 && dv >= 0) { tail = dv / dc; break; }
  }
  const valueAt = (t) => {
    const c = costAt(t);
    let k = 0;
    while (k + 1 < pts.length && pts[k + 1][0] <= t) k++;
    const [, v0, c0] = pts[k];
    if (k + 1 >= pts.length) return Math.min(100, v0 + (c - c0) * tail);
    const [, v1, c1] = pts[k + 1];
    return c1 > c0 ? v0 + (c - c0) / (c1 - c0) * (v1 - v0) : v0;
  };
  const V = times.map(valueAt);
  // tops[b][i]: the top edge of band b (the bands under it included) at times[i]. Each hour's
  // rise is split among the bands as its weight was; a rise with none seen goes to the rest. At a
  // restart's fall every band shrinks by the same share, so they still add up to the curve.
  const run = new Float64Array(bands);
  const tops = Array.from({ length: bands }, () => [0]);
  for (let i = 0; i < slots; i++) {
    if (V[i + 1] < V[i] && V[i] > 0) { const k = Math.max(0, V[i + 1]) / V[i]; for (let b = 0; b < bands; b++) run[b] *= k; }
    const rise = Math.max(0, V[i + 1] - V[i]);
    const sum = C[i + 1] - C[i];
    for (let b = 0; b < bands; b++) run[b] += sum > 0 ? rise * per[b][i] / sum : b === bands - 1 ? rise : 0;
    let acc = 0;
    for (let b = 0; b < bands; b++) { acc += run[b]; tops[b].push(round2(acc)); }
  }
  // Each band's points of the limit so far: its share of the week's weight times the reading;
  // and every project's, the biggest first (`pts`), the rest summed (`ptsRest`).
  const bandCost = per.map((a) => a.reduce((x, y) => x + y, 0));
  const points = bandCost.map((c) => (total > 0 ? c / total * week.pct : 0));
  const share = ranked.map(([k, v]) => [k, round2(total > 0 ? v / total * week.pct : 0)]);
  const ptsRest = round2(share.slice(POINTS_MOST).reduce((a, x) => a + x[1], 0) + (total > 0 ? 0 : week.pct));
  // Keep the snapshot compatible with older versions. The dashboard overlays
  // a custom forecast on the selected reading, including restored and linked views.
  // Only history may extend before the window. Pace stays at zero until it opens.
  const chart = chartForecast(activeTime(windowStart, end, days), week.pct, now, start);
  return {
    agent, none: false, start, end, now: upto, pct: week.pct, at: lim.at, fiveHour: lim.fiveHour ?? null, ...origin,
    ...(start < windowStart && { windowStart }),
    samples, ...chart, burst: burn(week, lim.at, now), top, times, tops,
    cost: round2(cost), tok, est: round2(est), earlier, points, pts: share.slice(0, POINTS_MOST), ptsRest,
    readings: pts.slice(1).map(([t, v]) => [t, v]),
    // Kept so a week made again from `readings` (a restored snapshot's) still falls where it fell.
    ...(marks.length ? { restarts: marks } : {}),
    ...(month ? { ...more, pr: round2(pr) } : {}),
  };
}

// One agent's hourly rows since a week before `now`, summed by hour and project: all weekView()
// reads of them. The snapshot keeps Codex's, so its linked chart can be made again with its
// projects from a newer online reading before the first scan ends.
// → { keys, cells: [[hour, index of its project in keys, cost, tokens, estimated cost]] }
export function windowDigest(rows, agent, now) {
  const since = now - WEEK_MS - DAY_MS;
  const keys = [], index = new Map(), cells = new Map();
  for (const r of rows) {
    if (r.a !== agent || r.t === null || r.t < since) continue;
    let i = index.get(r.p);
    if (i === undefined) { i = keys.length; keys.push(r.p); index.set(r.p, i); }
    const k = `${r.t}|${i}`;
    const c = cells.get(k) ?? [r.t, i, 0, 0, 0];
    c[2] += r.cost; c[3] += r.T; c[4] += r.est;
    cells.set(k, c);
  }
  // Six significant digits: short in the snapshot, and a cost under a cent stays a cost (rounded
  // to nothing, the window would be weighed by tokens once restored).
  const short = (v) => Number(v.toPrecision(6));
  return { keys, cells: [...cells.values()].map(([t, i, cost, tok, est]) => [t, i, short(cost), tok, short(est)]) };
}

// windowDigest()'s rows, as weekView() reads them.
export function digestRows(digest, agent) {
  const keys = Array.isArray(digest?.keys) ? digest.keys : [];
  return (Array.isArray(digest?.cells) ? digest.cells : [])
    .filter((c) => Array.isArray(c) && Number.isFinite(c[0]) && typeof keys[c[1]] === "string")
    .map(([t, i, cost, T, est]) => ({ a: agent, t, p: keys[i], cost: Number(cost) || 0, T: Number(T) || 0, est: Number(est) || 0 }));
}

// The [from, to) of a range, and of the one before it.
function periods(id, now, data) {
  const today = shiftDay(now, 0);
  if (id === "day") return { hourly: true, from: now - DAY_MS, to: now + 1, prevFrom: now - 2 * DAY_MS, prevTo: now - DAY_MS };
  const len = id === "week" ? 7 : id === "month" ? 30 : null;
  if (len === null) return { hourly: false, from: data.firstDay ?? today, to: shiftDay(today, 1), prevFrom: null, prevTo: null };
  const from = shiftDay(today, 1 - len);
  return { hourly: false, from, to: shiftDay(today, 1), prevFrom: shiftDay(from, -len), prevTo: from };
}

// The periods a range's change is measured on: [from, to) and [prevFrom, from), the same length.
function fairPeriods(id, now) {
  if (id === "day") {
    const h = new Date(now); h.setMinutes(0, 0, 0);
    const to = h.getTime();
    return { hourly: true, from: to - DAY_MS, to, prevFrom: to - 2 * DAY_MS };
  }
  const len = id === "week" ? 7 : id === "month" ? 30 : null;
  if (len === null) return null;
  const to = shiftDay(now, 0), from = shiftDay(to, 1 - len);
  return { hourly: false, from, to, prevFrom: shiftDay(from, 1 - len) };
}

// One range's figures. `filter`: a project key, or null. `claims`: the colored keys the limits
// claim, the limit most in danger first: the range's own biggest follow, up to COLORS.
export function rangeView(data, id, filter, now, claims) {
  const today = shiftDay(now, 0);
  const w = periods(id, now, data);
  const inRange = w.hourly
    ? (r) => r.t !== null && r.t + HOUR_MS > w.from && r.t <= now
    : (r) => r.day >= w.from;
  const rows = [];
  for (const r of data.rows) if (inRange(r)) rows.push(r);
  // The colored projects: the limits' claims, then the range's own biggest that are not among
  // them, so its biggest project is never grey.
  const rankMap = new Map();
  for (const r of rows) rankMap.set(r.p, (rankMap.get(r.p) ?? 0) + r.T);
  const head = claims.slice(0, COLORS);
  const extra = [...rankMap].filter(([k, v]) => !head.includes(k) && v > 0).sort((a, b) => b[1] - a[1]).slice(0, COLORS - head.length).map(([k]) => k);
  const segKeys = [...head, ...extra];
  const color = new Map(segKeys.map((k, i) => [k, i]));
  const mine = filter ? rows.filter((r) => r.p === filter) : rows;

  let T = 0, cost = 0, n = 0, est = 0;
  const tokens = [0, 0, 0, 0];
  for (const r of mine) { T += r.T; cost += r.cost; n += r.n; est += r.est; addTok(tokens, r.tok); }
  // Sessions are counted by day: a day's session started before the 24 hours counts too.
  const sFrom = w.hourly ? shiftDay(w.from, 0) : w.from;
  let sess = 0;
  const sessBy = new Map();
  for (const s of data.sessions) {
    if (s.day < sFrom) continue;
    sessBy.set(s.p, (sessBy.get(s.p) ?? 0) + s.n);
    if (!filter || s.p === filter) sess += s.n;
  }

  // The change against the period before, in tokens: full days only (today left out) against as
  // many full days before them; for 24 hours, the last 24 full hours against the 24 before. Said
  // only when records cover the earlier period, counting from Claude's transcripts if present.
  let prev = null;
  const fair = fairPeriods(id, now);
  const since = data.firstClaude ?? data.firstRecord;
  if (fair && since !== null && since <= shiftDay(fair.prevFrom, 0)) {
    let pv = 0, cv = 0;
    for (const r of data.rows) {
      if (filter && r.p !== filter) continue;
      const at = fair.hourly ? r.t : r.day;
      if (at === null) continue;
      if (at >= fair.prevFrom && at < fair.from) pv += r.T;
      else if (at >= fair.from && at < fair.to) cv += r.T;
    }
    if (pv > 0) prev = { value: pv, change: (cv - pv) / pv };
  }

  // The bars: an hour, a day or a week each, in tokens.
  let bars = [];
  let unit = "day";
  const slotOf = new Map();
  let slotFn;
  if (id === "day") {
    unit = "hour";
    const h0 = new Date(Math.floor(now / HOUR_MS) * HOUR_MS - 23 * HOUR_MS); h0.setMinutes(0, 0, 0);
    const first = h0.getTime();
    for (let i = 0; i < 24; i++) bars.push(bar(first + i * HOUR_MS));
    slotFn = (r) => { const i = Math.floor((r.t - first) / HOUR_MS); return i >= 0 && i < 24 ? i : -1; };
  } else {
    const span = Math.round((today - w.from) / DAY_MS) + 1;
    const weekly = id === "all" && span > WEEKLY_AFTER;
    unit = weekly ? "week" : "day";
    let at = weekly ? monday(w.from) : w.from;
    while (at <= today) { slotOf.set(at, bars.length); bars.push(bar(at)); at = shiftDay(at, weekly ? 7 : 1); }
    slotFn = (r) => slotOf.get(weekly ? monday(r.day) : r.day) ?? -1;
  }
  function bar(at) { return { at, segs: new Array(segKeys.length + 1).fill(0), cost: 0, est: 0, n: 0, tok: [0, 0, 0, 0] }; }
  for (const r of mine) {
    const i = slotFn(r);
    if (i < 0) continue;
    const b = bars[i];
    b.segs[color.get(r.p) ?? segKeys.length] += r.T; b.cost += r.cost; b.n += r.n; addTok(b.tok, r.tok);
    b.est += r.est;
  }
  let most = 0;
  bars = bars.map((b) => {
    const v = b.segs.reduce((a, x) => a + x, 0);
    if (v > most) most = v;
    return { at: b.at, segs: b.segs, v, cost: round2(b.cost), est: round2(b.est), n: b.n, tok: b.tok };
  });

  // Projects: the whole range, whatever the filter, so another one can be chosen.
  const pm = new Map();
  let all = 0;
  for (const r of rows) {
    let p = pm.get(r.p);
    if (!p) { p = { key: r.p, T: 0, cost: 0, est: 0, n: 0, tok: [0, 0, 0, 0] }; pm.set(r.p, p); }
    p.T += r.T; p.cost += r.cost; p.n += r.n; all += r.T; addTok(p.tok, r.tok);
    p.est += r.est;
  }
  const projects = [...pm.values()]
    .sort((a, b) => b.T - a.T || b.n - a.n)
    .map((p) => ({ key: p.key, T: p.T, cost: round2(p.cost), est: round2(p.est), n: p.n, tok: p.tok, sessions: sessBy.get(p.key) ?? 0, share: all > 0 && p.T > 0 ? p.T / all : null }));
  // The first projects' own buckets, for their sparklines, unfiltered.
  const sparks = {};
  const sparkKeys = new Set(projects.slice(0, SPARK_MOST).map((p) => p.key));
  for (const k of sparkKeys) sparks[k] = new Array(bars.length).fill(0);
  for (const r of rows) {
    const s = sparks[r.p];
    if (!s) continue;
    const i = slotFn(r);
    if (i >= 0) s[i] += r.T;
  }

  // The biggest sessions whose last reply is inside the range: those at or over the average of
  // the range's, at least SESSIONS_LEAST (when there are as many) and at most SESSIONS_MOST.
  const cands = data.top.filter((s) => s.last >= w.from && s.last <= now && (!filter || s.p === filter));
  const avg = cands.length ? cands.reduce((a, s) => a + s.tok, 0) / cands.length : 0;
  const biggest = cands.filter((s, i) => s.tok >= avg || i < SESSIONS_LEAST).slice(0, SESSIONS_MOST)
    .map((s) => ({ p: s.p, agent: s.agent, from: s.from, title: s.title, last: s.last, tok: s.tok, cost: s.cost === null ? null : round2(s.cost), est: round2(s.est), sub: s.sub, ...(s.pr !== undefined ? { pr: s.pr } : {}) }));

  // Machines: each machine's own folders, then its dev containers, one row a container project,
  // and its plugin eval runs as one row (EVAL_BOX), ordered among them.
  const mm = new Map();
  for (const r of mine) {
    const box = r.ev ? EVAL_BOX : r.box;
    const k = `${r.m ?? ""}\n${box ?? ""}`;
    let m = mm.get(k);
    if (!m) { m = { m: r.m ?? "", box, T: 0, cost: 0, est: 0, n: 0 }; mm.set(k, m); }
    m.T += r.T; m.cost += r.cost; m.n += r.n; m.est += r.est;
  }
  const hostOf = new Map();
  for (const m of mm.values()) if (m.box === null) hostOf.set(m.m, m);
  for (const m of mm.values()) if (m.box !== null && !hostOf.has(m.m)) hostOf.set(m.m, { m: m.m, box: null, T: 0, cost: 0, est: 0, n: 0, none: true });
  const hosts = [...hostOf.values()].sort((a, b) => (a.m === "" ? -1 : b.m === "" ? 1 : b.T - a.T || b.n - a.n));
  const machines = [];
  const part = (x) => (T > 0 ? x.T / T : null);
  const mrow = (x) => ({ m: x.m, box: x.box, T: x.T, cost: round2(x.cost), est: round2(x.est), n: x.n, share: part(x) });
  for (const h of hosts) {
    machines.push(mrow(h));
    const boxes = [...mm.values()].filter((x) => x.m === h.m && x.box !== null).sort((a, b) => b.T - a.T || b.n - a.n);
    for (const b of boxes) machines.push(mrow(b));
  }

  // Models, one unit: each model's share is of every token of the range, both agents and the
  // other models; each group keeps its own totals. A model with no price says so (`priced`); an
  // other model is named as written and says which agent ran it (`from`).
  const groups = Object.create(null);
  for (const a of [...AGENT_IDS, "other"]) groups[a] = { T: 0, cost: 0, est: 0, models: new Map() };
  let subT = 0;
  for (const r of mine) {
    const g = groups[r.a] ?? groups.claude;
    g.T += r.T; g.cost += r.cost; g.est += r.est;
    if (r.pr !== undefined) g.pr = (g.pr ?? 0) + r.pr;
    if (r.sub) subT += r.T;
    // An other model ran through Claude Code and through Codex is a row for each.
    const from = typeof r.from === "string" && r.from ? r.from : "claude";
    const k = g === groups.other ? `${from}\n${r.model}` : r.model;
    const m = g.models.get(k) ?? { id: r.model, T: 0, cost: 0, est: 0, priced: false, from };
    m.T += r.T; m.cost += r.cost; m.est += r.est; if (r.priced) m.priced = true;
    if (r.pr !== undefined) m.pr = (m.pr ?? 0) + r.pr;
    g.models.set(k, m);
  }
  const list = (g) => [...g.models.values()].filter((m) => m.T > 0).sort((a, b) => b.T - a.T)
    .map((m) => ({ id: m.id, name: g === groups.other ? m.id : modelName(m.id), T: m.T, cost: round2(m.cost), est: round2(m.est), priced: m.priced, share: T > 0 ? m.T / T : 0, from: m.from, ...(m.pr !== undefined ? { pr: round2(m.pr) } : {}) }));
  const total = (g) => ({ T: g.T, cost: round2(g.cost), est: round2(g.est), ...(g.pr !== undefined ? { pr: round2(g.pr) } : {}) });
  const byAgent = {};
  for (const id of AGENT_IDS) {
    const g = groups[id];
    if (g.models.size || g.cost > 0) {
      byAgent[id] = { ...total(g), ...(id === "copilot" && data.credits ? { credits: true } : {}), models: list(g) };
    }
  }

  // Before the first transcript: only Claude Code's own daily counts.
  let older = null;
  if (id === "all" && !filter && data.older?.activity?.length) {
    let msgs = 0, sessions = 0, since = null;
    for (const a of data.older.activity) {
      msgs += a.messageCount ?? 0; sessions += a.sessionCount ?? 0;
      if (typeof a.date === "string" && (since === null || a.date < since)) since = a.date;
    }
    if (msgs > 0) older = { msgs, sessions, since: since ? dayMs(since) : null, before: data.firstClaude };
  }

  return {
    id, filter, segKeys, T, cost: round2(cost), est: round2(est), n, tokens, sessions: sess, unit, bars, most, prev, projects, sparks, biggest,
    machines, byAgent, claude: byAgent.claude?.models ?? [], codex: byAgent.codex?.models ?? [], cgroup: total(groups.claude), xgroup: total(groups.codex),
    other: list(groups.other), ogroup: total(groups.other),
    ...(byAgent.copilot ? { copilot: byAgent.copilot.models, pgroup: { ...total(groups.copilot), ...(data.credits ? { credits: true } : {}) } } : {}),
    sub: T > 0 ? subT / T : null, older, empty: mine.length === 0,
  };
}

function addTok(to, t) { if (t) for (let i = 0; i < 4; i++) to[i] += t[i]; }

// Five steps, by where a value stands among its own kind's values.
function stepper(values) {
  const v = values.filter((x) => x > 0).sort((a, b) => a - b);
  return (x) => {
    if (!(x > 0) || !v.length) return 0;
    let lo = 0, hi = v.length;
    while (lo < hi) { const mid = (lo + hi) >> 1; if (v[mid] <= x) lo = mid + 1; else hi = mid; }
    // The smallest is 1, the largest 5.
    return v.length < 2 ? 5 : 1 + Math.floor((lo - 1) / (v.length - 1) * 4.999);
  };
}

// The last 53 weeks, Monday to Sunday. Days with rows are ranked by tokens into five steps, both
// agents together; days known only from Claude Code's own message counts have a rank of their
// own. The units differ; the ranks are comparable enough for a calendar. The records: the
// busiest day, the active days since the first record inside the 53 weeks, the longest streak.
export function yearView(data, now) {
  const today = shiftDay(now, 0);
  const first = shiftDay(monday(today), -7 * (YEAR_WEEKS - 1));
  const byDay = new Map();
  for (const r of data.rows) {
    if (r.day < first) continue;
    const d = byDay.get(r.day) ?? { T: 0, cost: 0, n: 0 };
    d.T += r.T; d.cost += r.cost; d.n += r.n;
    byDay.set(r.day, d);
  }
  const msgs = new Map();
  let lastOlder = null;
  for (const a of data.older?.activity ?? []) {
    if (typeof a.date !== "string") continue;
    const d = dayMs(a.date);
    if (lastOlder === null || d > lastOlder) lastOlder = d;
    if (d >= first && !byDay.has(d) && (a.messageCount ?? 0) > 0) msgs.set(d, a.messageCount);
  }
  const byTok = stepper([...byDay.values()].map((d) => d.T)), byMsgs = stepper([...msgs.values()]);
  const steps = [];
  const vals = {};
  let busiest = null, firstActive = null, active = 0, streak = 0, run = 0;
  for (let c = 0; c < YEAR_WEEKS; c++) {
    for (let r = 0; r < 7; r++) {
      const d = shiftDay(first, c * 7 + r);
      const i = c * 7 + r;
      if (d > today) { steps.push(-1); continue; }
      const x = byDay.get(d);
      const m = msgs.get(d);
      if (x || m) {
        if (firstActive === null) firstActive = d;
        active++; run++; if (run > streak) streak = run;
      } else run = 0;
      if (x) {
        steps.push(x.T > 0 ? byTok(x.T) : 1); vals[i] = [x.T, round2(x.cost), 0];
        if (!busiest || x.T > busiest.T) busiest = { day: d, T: x.T };
        continue;
      }
      if (m) { steps.push(byMsgs(m)); vals[i] = [0, 0, m]; continue; }
      steps.push(0);
    }
  }
  let days = 0;
  if (firstActive !== null) days = Math.round((today - firstActive) / DAY_MS) + 1;
  // A month's name above the first week that starts in it.
  const months = [];
  let lastMonth = null;
  for (let c = 0; c < YEAR_WEEKS; c++) {
    const m = new Date(shiftDay(first, c * 7)).getMonth();
    if (m !== lastMonth) { if (c > 0 || new Date(first).getDate() <= 7) months.push([c, MONTHS[m]]); lastMonth = m; }
  }
  // What the colors stand on, with the days between the two kinds of record.
  let caption = "";
  if (lastOlder !== null && data.firstClaude !== null && data.firstClaude > lastOlder) {
    const date = (ms) => { const t = new Date(ms); return `${t.getDate()} ${MONTHS[t.getMonth()]}`; };
    caption = `Before ${date(data.firstClaude)}: Claude Code's message counts.`;
    const a = shiftDay(lastOlder, 1), b = shiftDay(data.firstClaude, -1);
    if (b >= a) {
      const ta = new Date(a), tb = new Date(b);
      const from = ta.getMonth() === tb.getMonth() ? String(ta.getDate()) : date(a);
      caption += a === b ? ` ${date(a)}: no record.` : ` ${from}\u2013${date(b)}: no record.`;
    }
  }
  // The column where Claude's own rows begin, after its message counts: drawn with a wider gap.
  let split = null;
  if (lastOlder !== null && data.firstClaude !== null && data.firstClaude > first) split = Math.floor(Math.round((data.firstClaude - first) / DAY_MS) / 7);
  return { first, today, steps, vals, months, caption, split, records: { busiest, active, days, streak } };
}

// "claude-opus-5-5" (Copilot's "claude-opus-5.5") is "Opus 5.5"; "gpt-5.1-codex-mini" is "GPT-5.1 Codex Mini".
export function modelName(id) {
  if (!id || id === "unknown") return "Unknown model";
  let m = /^claude-([a-z]+)-(\d+)(?:[-.](\d{1,2}))?(?:-\d{8})?$/.exec(id);
  if (m) return `${cap(m[1])} ${m[2]}${m[3] !== undefined ? "." + m[3] : ""}`;
  m = /^claude-(\d+)(?:-(\d{1,2}))?-([a-z]+)(?:-\d{8})?$/.exec(id);
  if (m) return `${cap(m[3])} ${m[1]}${m[2] !== undefined ? "." + m[2] : ""}`;
  m = /^gpt-([\d.]+)(?:-(.*))?$/.exec(id);
  if (m) return `GPT-${m[1]}${m[2] ? " " + m[2].split("-").map(cap).join(" ") : ""}`;
  return id.split("-").map(cap).join(" ");
}
function cap(s) { return s ? s[0].toUpperCase() + s.slice(1) : s; }

// A quota reported by another client has no per-project split of its own: no session of its
// account is on record. Linked to a built-in agent, it is that agent's own account read by
// another client, as the built-in reading is: the agent's sessions split it the same way
// (`split`), and the week keeps the built-in trail (subscriptions.js, joinWeek()).
export function importedViews(data, quotas, prefs, now, snapshotAt = now) {
  if (!quotas.length) return {};
  const native = { ...data };
  if (data.codex) {
    const short = codexFiveHour([data.codex.primary, data.codex.secondary], now);
    if (short) native.codex = { ...data.codex, fiveHour: { ...short, windowMs: short.windowMinutes * 60_000 }, shortAt: short.at ?? data.codex.at };
  }
  const views = {};
  // Keep hidden views so that showing a subscription requires no rescan.
  for (const q of subscriptionReadings(native, quotas, { ...prefs, hidden: {} }, now, true)) {
    if (!q.source) continue;
    const split = QUOTA_AGENT_IDS.includes(q.id);
    const rows = split && Array.isArray(data.rows) ? data.rows : [];
    const build = r => {
      // Select live windows at the current time, but keep the saved chart's
      // clock for each window that still comes from the snapshot.
      const weekAt = r.source === "CLI" ? now : snapshotAt;
      const w = weekView({ rows, [q.id]: { ...r, weeks: q.weeks } }, weekAt, q.id);
      return { ...w, source: r.source, ...(split && { split: true }), shortAt: r.shortAt, shortSource: r.shortSource,
        shortForecastAt: r.shortSource === "CLI" ? now : snapshotAt };
    };
    const w = views[q.id] = build(q);
    if (q.fallbacks) w.fallbacks = q.fallbacks.map(({ time, next }) => ({ time, view: build(next) }));
  }
  return views;
}

// Online balances are snapshots, never observations in the native cache's
// usage history. Only a confirmed link can amend its displayed balances.
// `data`: prepare()'s. With it, the reading linked to the cache is split among the CLI's
// projects as the cache's own is (`split`), and its month keeps the cache entry's trail.
export function onlineViews(cached, online, prefs, now, data = null) {
  const views = {};
  if (!online.length || !prefs.copilotOnline) return views;
  const cache = cached && { ...cached, ...cached.month };
  const at = time => copilotReadings(cache, online, { ...prefs, hidden: {} }, time);
  function build(q) {
    const split = q.id === "copilot" && Array.isArray(data?.rows);
    const month = q.pct == null ? null : { pct: q.pct, resets: q.resets, start: q.start,
      ...(split && { trail: q.trail, restarts: q.restarts, samples: q.samples }) };
    const lim = { ...q, month, months: q.id === "copilot" ? cached?.cacheMonths ?? [] : [] };
    const w = weekView({ rows: split ? data.rows : [], ...(split && data.credits && { credits: true }), copilot: lim }, now, "copilot");
    return { ...w, agent: q.id, source: q.source, tb: q.tb, ...(split && { split: true }) };
  }
  for (const q of at(now)) {
    if (!q.source) continue;
    const w = views[q.id] = build(q);
    if (q.id !== "copilot") continue;
    let current = q, time = now;
    while (true) {
      const resets = [current.resets, current.free?.chat?.resets, current.free?.completions?.resets];
      time = Math.min(...resets.filter(t => t > time));
      if (!Number.isFinite(time)) break;
      current = at(time).find(r => r.id === "copilot");
      (w.fallbacks ??= []).push({ time, view: build(current) });
    }
  }
  return views;
}
