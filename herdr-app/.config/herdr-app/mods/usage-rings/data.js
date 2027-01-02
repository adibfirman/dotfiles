export function clampPct(value) {
  if (typeof value !== "number" || !Number.isFinite(value)) return null;
  return Math.round(Math.max(0, Math.min(100, value)));
}

function parseTime(value) {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && value) {
    const ms = Date.parse(value);
    if (Number.isFinite(ms)) return ms;
  }
  return null;
}

function normalizeBar(id, label, windowKind, leftPct, resetsAt, now) {
  if (leftPct === null) return null;
  if (resetsAt !== null && resetsAt <= now) {
    return { id, label, window: windowKind, leftPct: 100, resetsAt: null };
  }
  return { id, label, window: windowKind, leftPct, resetsAt };
}

export function formatReset(resetsAt, now) {
  if (typeof resetsAt !== "number" || !Number.isFinite(resetsAt) || resetsAt <= now) return null;
  const totalMinutes = Math.max(1, Math.ceil((resetsAt - now) / 60_000));
  const days = Math.floor(totalMinutes / 1440);
  const hours = Math.floor((totalMinutes % 1440) / 60);
  const minutes = totalMinutes % 60;
  if (days > 0) return `Resets in ${days}d ${hours}h`;
  if (hours > 0) return `Resets in ${hours}h ${minutes}m`;
  return `Resets in ${minutes}m`;
}

export function barTone(leftPct) {
  if (leftPct === null || leftPct === undefined) return "dim";
  if (leftPct < 15) return "crit";
  if (leftPct <= 40) return "warn";
  return "ok";
}

export function parseClaudeUsage(raw, now = Date.now()) {
  let doc = raw;
  if (typeof raw === "string") {
    try { doc = JSON.parse(raw); } catch { return null; }
  }
  if (!doc || typeof doc !== "object") return null;

  const bars = [];
  if (Array.isArray(doc.limits) && doc.limits.length > 0) {
    for (const item of doc.limits) {
      if (!item || typeof item !== "object") continue;
      const used = typeof item.percent_precise === "number" ? item.percent_precise : item.percent;
      const leftPct = clampPct(typeof used === "number" ? 100 - used : null);
      const resetsAt = parseTime(item.resets_at);
      if (item.kind === "session") {
        const bar = normalizeBar("session", "Session", "5h", leftPct, resetsAt, now);
        if (bar) bars.push(bar);
      } else if (item.kind === "weekly_all") {
        const bar = normalizeBar("weekly_all", "Weekly", "weekly", leftPct, resetsAt, now);
        if (bar) bars.push(bar);
      } else if (item.kind === "weekly_scoped") {
        const scopeName = item.scope?.model?.display_name ?? item.scope_key ?? "Scoped";
        const bar = normalizeBar(`weekly_scoped:${item.scope_key ?? scopeName}`, `${scopeName} weekly`, "weekly", leftPct, resetsAt, now);
        if (bar) bars.push(bar);
      }
    }
  } else {
    if (doc.five_hour && typeof doc.five_hour === "object") {
      const used = typeof doc.five_hour.utilization_precise === "number" ? doc.five_hour.utilization_precise : doc.five_hour.utilization;
      const bar = normalizeBar("session", "Session", "5h", clampPct(typeof used === "number" ? 100 - used : null), parseTime(doc.five_hour.resets_at), now);
      if (bar) bars.push(bar);
    }
    if (doc.seven_day && typeof doc.seven_day === "object") {
      const used = typeof doc.seven_day.utilization_precise === "number" ? doc.seven_day.utilization_precise : doc.seven_day.utilization;
      const bar = normalizeBar("weekly_all", "Weekly", "weekly", clampPct(typeof used === "number" ? 100 - used : null), parseTime(doc.seven_day.resets_at), now);
      if (bar) bars.push(bar);
    }
  }

  if (bars.length === 0) return null;
  const session = bars.find((b) => b.id === "session") ?? null;
  const weeklyAll = bars.find((b) => b.id === "weekly_all") ?? null;
  return {
    provider: "claude",
    name: "Claude",
    outerPct: session?.leftPct ?? null,
    innerPct: weeklyAll?.leftPct ?? null,
    groups: [{ name: null, bars }],
  };
}

export function parseAgyUsage(raw, now = Date.now()) {
  let doc = raw;
  if (typeof raw === "string") {
    try { doc = JSON.parse(raw); } catch { return null; }
  }
  const rawGroups = doc?.command?.data?.groups;
  if (!Array.isArray(rawGroups) || rawGroups.length === 0) return null;

  const groups = [];
  const fiveHourPcts = [];
  const weeklyPcts = [];

  for (const g of rawGroups) {
    if (!g || !Array.isArray(g.buckets)) continue;
    const bars = [];
    const sorted = [...g.buckets].sort((a, b) => (a?.window === "5h" ? 0 : 1) - (b?.window === "5h" ? 0 : 1));
    for (const b of sorted) {
      if (!b || (b.window !== "5h" && b.window !== "weekly")) continue;
      const leftPct = clampPct(typeof b.remaining_fraction === "number" ? b.remaining_fraction * 100 : null);
      const label = b.window === "5h" ? "Session" : "Weekly";
      const bar = normalizeBar(b.id ?? `${g.name}:${b.window}`, label, b.window, leftPct, parseTime(b.reset_time), now);
      if (!bar) continue;
      bars.push(bar);
      if (b.window === "5h") fiveHourPcts.push(bar.leftPct);
      if (b.window === "weekly") weeklyPcts.push(bar.leftPct);
    }
    if (bars.length > 0) {
      groups.push({ name: g.name ?? null, bars });
    }
  }

  if (groups.length === 0) return null;
  return {
    provider: "agy",
    name: "Agy",
    outerPct: fiveHourPcts.length ? Math.min(...fiveHourPcts) : null,
    innerPct: weeklyPcts.length ? Math.min(...weeklyPcts) : null,
    groups,
  };
}

export function arcSegments(cx, cy, r, pct) {
  if (typeof pct !== "number" || !Number.isFinite(pct) || pct <= 0) return [];
  const start = { x: cx, y: cy - r };
  if (pct >= 99.5) {
    return [
      { from: start, to: { x: cx, y: cy + r } },
      { from: { x: cx, y: cy + r }, to: start },
    ];
  }
  const theta = (pct / 100) * 2 * Math.PI;
  const end = {
    x: cx + r * Math.sin(theta),
    y: cy - r * Math.cos(theta),
  };
  if (theta <= Math.PI) {
    return [{ from: start, to: end }];
  }
  const bottom = { x: cx, y: cy + r };
  return [
    { from: start, to: bottom },
    { from: bottom, to: end },
  ];
}
