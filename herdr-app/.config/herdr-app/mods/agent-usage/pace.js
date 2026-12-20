// The default schedule preserves the original weekly forecast. All schedules use
// local time. Quota readings and the recent burst always use real timestamps.
import { DEFAULT_WEEK, averageMinutes } from "./forecast-schedule.js";

export const DAY_START_HOUR = DEFAULT_WEEK[0][0][0] / 60;
export const WEEK_MS = 7 * 86_400_000;
export const HOUR_MS = 3_600_000;
// One usable day: the elapsed time is never taken as less, so the week's first hours don't
// project to several hundred percent.
export const USABLE_DAY_MS = (24 - DAY_START_HOUR) * HOUR_MS;
const PACE_MAX_DAYS = 10;
// Copilot's monthly window: the loops below take up to this many days for it (maxDays). The
// weekly limits keep PACE_MAX_DAYS, as the statusline does.
export const MONTH_MAX_DAYS = 33;
// At or over this projected reading the pace is tight.
export const PACE_TIGHT_AT = 85;
export const PACE_SEGMENTS = 5;

// The burst: the rate of the last stretch, shown only when it empties the limit soon.
export const BURN_KEEP_MS = 90 * 60_000;
const BURN_MIN_SPAN_MS = 20 * 60_000;
const BURN_MIN_RISE = 2;
const BURN_HORIZON_MS = 8 * HOUR_MS;

export function localMidnight(ms) {
  const m = new Date(ms);
  m.setHours(0, 0, 0, 0);
  return m.getTime();
}

// With setHours, not by adding 24 hours: a day with a clock change is 23 or 25 hours long.
export function nextLocalMidnight(ms) {
  const m = new Date(ms);
  m.setHours(24, 0, 0, 0);
  return m.getTime();
}

// Find the first change of UTC offset in a local day. Most days have none.
// Search real timestamps so an ambiguous local time never picks a side.
function offsetEnd(start, end, offset) {
  if (new Date(end - 1).getTimezoneOffset() === offset) return end;
  let lo = start, hi = end - 1;
  while (hi - lo > 1) {
    const mid = Math.floor((lo + hi) / 2);
    if (new Date(mid).getTimezoneOffset() === offset) lo = mid;
    else hi = mid;
  }
  return hi;
}

// Build the active parts of a window once. The same spans drive the elapsed
// fraction, run-out time, budget, ruler ticks and chart. Clamp to the actual
// window since resets need not fall on a day boundary.
export function activeTime(from, to, maxDays = PACE_MAX_DAYS, schedule = null) {
  const spans = [];
  let total = 0;
  let day = localMidnight(from);
  for (let i = 0; i < maxDays && day < to; i++) {
    const end = nextLocalMidnight(day);
    const date = new Date(day);
    const periods = (schedule ?? DEFAULT_WEEK)[(date.getDay() + 6) % 7];
    // Map the same wall-clock periods onto each side of a clock change,
    // in chronological order. Missing minutes have no intersection and
    // repeated minutes count on each pass only when scheduled.
    const midnight = Date.UTC(date.getFullYear(), date.getMonth(), date.getDate());
    let part = day;
    while (part < end) {
      const offset = new Date(part).getTimezoneOffset();
      const until = offsetEnd(part, end, offset);
      const base = midnight + offset * 60_000;
      for (const [a, b] of periods) {
        const start = Math.max(from, part, base + a * 60_000);
        const stop = Math.min(to, until, base + b * 60_000);
        if (stop <= start) continue;
        spans.push([start, stop]);
        total += stop - start;
      }
      part = until;
    }
    day = end;
  }
  const dayMs = schedule ? averageMinutes(schedule) * 60000 : USABLE_DAY_MS;
  return new ActiveTime(from, to, spans, total, dayMs);
}

class ActiveTime {
  constructor(from, to, spans, total, dayMs) {
    Object.assign(this, { from, to, spans, total, dayMs });
  }

  elapsed(t) {
    let n = 0;
    for (const [a, b] of this.spans) {
      if (t <= a) break;
      n += Math.min(t, b) - a;
    }
    return n;
  }

  after(t, ms) {
    for (const [a, b] of this.spans) {
      if (b <= t) continue;
      const start = Math.max(a, t);
      if (ms <= b - start) return Math.trunc(start + ms);
      ms -= b - start;
    }
    return null;
  }

  firstDay(t) { return this.elapsed(t) < this.dayMs; }

  even(t) { return this.total ? 100 * this.elapsed(t) / this.total : 0; }

  // Walk the spans once, even for a month with several breaks each day.
  line(start, end, value) {
    const points = [[start, value(0)]];
    let used = 0;
    for (const [a, b] of this.spans) {
      if (b <= start || a >= end) continue;
      if (a > points[points.length - 1][0]) points.push([a, value(used)]);
      used += Math.min(b, end) - Math.max(start, a);
      points.push([Math.min(b, end), value(used)]);
    }
    if (points[points.length - 1][0] < end) points.push([end, value(used)]);
    return points;
  }
}

export function usableMsBetween(from, to, maxDays, schedule) {
  return activeTime(from, to, maxDays, schedule).total;
}

export function addUsableMs(from, ms, maxDays, schedule) {
  return activeTime(from, Infinity, maxDays, schedule).after(from, ms);
}

export function pace(pct, resets, now, windowMs = WEEK_MS, maxDays, schedule) {
  return forecast(pct, now, activeTime(resets - windowMs, resets, maxDays, schedule));
}

export function forecast(pct, now, time) {
  if (pct == null || !time.to || time.to <= now) return null;
  if (pct >= 100) return { state: "out" };
  const { total, dayMs } = time;
  // A short window can fall entirely on days off.
  if (!total) return { state: "ok", projected: pct, runsOutAt: null, budgetPerDay: null, rate: 0 };
  const spent = time.elapsed(now);
  const elapsed = Math.min(total, Math.max(spent, dayMs));
  const projected = pct * total / elapsed;
  const at = projected > 100 ? time.after(now, (100 - pct) * elapsed / pct) : null;
  const runsOutAt = at !== null && at < time.to ? at : null;
  const left = total - spent;
  const budgetPerDay = left >= dayMs ? (100 - pct) * dayMs / left : null;
  return { state: "ok", projected, runsOutAt, budgetPerDay, rate: pct / elapsed };
}

// The five-segment gauge: more filled, more to spare at the reset.
//   ≤50 ▰▰▰▰▰   ≤70 ▰▰▰▰▱   <85 ▰▰▰▱▱   ≥85 ▰▰▱▱▱ tight   runs out early ▰▱▱▱▱ over
export function verdict(p) {
  if (p.state === "out") return { filled: 0, level: "out" };
  if (p.runsOutAt) return { filled: 1, level: "over" };
  if (p.projected >= PACE_TIGHT_AT) return { filled: 2, level: "tight" };
  return { filled: p.projected > 70 ? 3 : p.projected > 50 ? 4 : 5, level: "ok" };
}

// Rounded down, so the figure never overstates what can be spent.
export function formatBudget(v) {
  return String(v >= 10 ? Math.floor(v) : Math.floor(v * 10) / 10);
}

export function formatRate(v) {
  return String(v >= 10 ? Math.round(v) : Math.round(v * 10) / 10);
}

// → null, or { perHour, runsOutAt }. The statusline works this out at the moment of a reading;
// here the reading is the one its cache file holds, so `at` (when it was written) stands for
// that moment, and a burst whose end has already passed is no longer one.
export function burn(week, at, now) {
  if (!week || week.pct == null || !week.resets || !Array.isArray(week.samples)) return null;
  const samples = week.samples.filter((s) => Array.isArray(s) && Number.isFinite(s[0]) && Number.isFinite(s[1]) && s[0] <= at && at - s[0] <= BURN_KEEP_MS);
  const peak = samples.reduce((m, s) => Math.max(m, s[1]), week.pct);
  const current = Math.max(week.pct, peak);
  if (current >= 100) return null;
  let base = null;
  for (const s of samples) if (at - s[0] >= BURN_MIN_SPAN_MS) base = s;
  if (!base || current - base[1] < BURN_MIN_RISE) return null;
  const perHour = (current - base[1]) / ((at - base[0]) / HOUR_MS);
  const msLeft = (100 - current) / perHour * HOUR_MS;
  if (msLeft > BURN_HORIZON_MS) return null;
  const runsOutAt = Math.trunc(at + msLeft);
  if (runsOutAt <= now || runsOutAt >= week.resets) return null;
  return { perHour, runsOutAt };
}

export function evenAt(start, end, t, maxDays, schedule) {
  return activeTime(start, end, maxDays, schedule).even(t);
}

// Every boundary of a break is a change of slope.
export function bends(from, to, maxDays, schedule) {
  return activeTime(from, to, maxDays, schedule).line(from, to, n => n).map(([t]) => t);
}

export function chartForecast(time, pct, now, historyStart = time.from, p = forecast(pct, now, time)) {
  const { to, total } = time;
  const even = time.line(historyStart, to, n => total ? 100 * n / total : 0);
  let projection = null;
  if (p?.state === "ok") {
    const left = total - time.elapsed(now);
    // During the first active day the projection still ends at the floored estimate.
    const rate = p.runsOutAt ? p.rate : left > 0 ? (p.projected - pct) / left : 0;
    projection = time.line(now, p.runsOutAt ?? to, n => Math.min(100, pct + rate * n));
  }
  return { pace: p, verdict: p ? verdict(p) : null, even, projection };
}
