import { appHome, exec, home, readTextFile } from "herdr";
import { H, DAY } from "./time.js";

const json = async path => {
  try { return JSON.parse((await readTextFile(path.startsWith("/") ? path : `${home()}/${path}`)) ?? "null"); } catch { return null; }
};
const isoOf = ms => (ms ? new Date(ms).toISOString() : null);
const spanName = s => (s >= 7 * DAY ? "Weekly limit" : `${Math.round(s / H)}-hour limit`);
const spanShort = s => (s >= DAY ? `${Math.round(s / DAY)}d` : `${Math.round(s / H)}h`);
const win = (span, used, resetsAt, extra) => ({ short: spanShort(span), long: spanName(span), span, used: Math.round(used), resets_at: resetsAt, ...extra });

// Quota endpoints, each on the provider's own host. `creds` never leaves fetch time.
export const PROVIDERS = {
  claude: {
    name: "Claude",
    color: "#D97757",
    async usage(c) {
      const res = await fetch("https://api.anthropic.com/api/oauth/usage", {
        headers: { Authorization: `Bearer ${c.token}`, "anthropic-beta": "oauth-2025-04-20", Accept: "application/json" },
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      const span = { session: 5 * H, weekly_all: 7 * DAY, weekly_scoped: 7 * DAY };
      if (Array.isArray(data.limits)) {
        return data.limits.filter(l => span[l.kind]).map(l => {
          const model = l.scope?.model?.display_name;
          const w = win(span[l.kind], l.percent, l.resets_at);
          return model ? { ...w, short: `7d ${model}`, long: `Weekly ${model} limit` } : w;
        });
      }
      return [["five_hour", 5 * H], ["seven_day", 7 * DAY]]
        .filter(([k]) => typeof data[k]?.utilization === "number")
        .map(([k, s]) => win(s, data[k].utilization, data[k].resets_at));
    },
  },
  codex: {
    name: "Codex",
    color: "#7A9DFF",
    async usage(c) {
      const res = await fetch("https://chatgpt.com/backend-api/wham/usage", {
        headers: { Authorization: `Bearer ${c.token}`, "ChatGPT-Account-Id": c.account ?? "", Accept: "application/json" },
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const rl = (await res.json()).rate_limit ?? {};
      return [rl.primary_window, rl.secondary_window].filter(w => w && typeof w.used_percent === "number")
        .map(w => win(w.limit_window_seconds * 1e3, w.used_percent, isoOf(w.reset_at * 1e3)));
    },
  },
  openai: { name: "ChatGPT", color: "#7A9DFF" },
  // Read through `agy usage` rather than an HTTP call: see antigravityUsage.
  antigravity: { name: "Antigravity", color: "#4285F4" },
  // Kimi Code's managed plan: the same GET Kimi's own /usage panel makes. used_ratio is 0..1.
  kimi: {
    name: "Kimi",
    color: "#2FD36B",
    async usage(c) {
      const res = await fetch(`${c.base}/usages`, {
        headers: { Authorization: `Bearer ${c.token}`, Accept: "application/json" },
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const u = (await res.json())?.usages ?? {};
      const ratio = e => (e && Number.isFinite(Number(e.used_ratio)) ? Number(e.used_ratio) : null);
      const out = [];
      for (const [k, span] of [["limit_5h", 5 * H], ["limit_7d", 7 * DAY]]) {
        const r = ratio(u[k]);
        if (r !== null) out.push(win(span, r * 100, u[k].reset_time || null));
      }
      const m = ratio(u.limit_month_total);
      if (m !== null) out.push(win(30 * DAY, m * 100, u.limit_month_total.reset_time || null, { short: "mo", long: "Monthly limit", monthly: true }));
      return out;
    },
  },
  copilot: {
    name: "Copilot",
    color: "#a371f7",
    async usage(c) {
      const res = await fetch("https://api.github.com/copilot_internal/user", {
        headers: { Authorization: `token ${c.token}`, Accept: "application/json" },
      });
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const data = await res.json();
      const label = { premium_interactions: "premium", chat: "chat", completions: "completions" };
      return Object.entries(data.quota_snapshots ?? {}).filter(([k, q]) => label[k] && !q.unlimited)
        .map(([k, q]) => win(30 * DAY, 100 - q.percent_remaining, data.quota_reset_date_utc,
          { short: k === "premium_interactions" ? "mo" : label[k], long: `Monthly ${label[k]} requests`, monthly: true }));
    },
  },
};

// Antigravity (`agy`): `agy usage --json` reports the quota its own /usage shows, run on the machine
// the pane is on, where agy keeps and renews its login. Each model group (Gemini; Claude and GPT) has a
// 5-hour and a weekly limit. The group holding the model agy is set to comes first, so the bar's two
// meters are its 5h and 7d; the popup lists the other group's too.
const AGY_SPAN = { "5h": 5 * H, weekly: 7 * DAY };
const AGY_SCRIPT = 'out=$(agy usage --json) || { printf %s "$out" >&2; exit 1; }; printf "%s\n" "$out"; cat "$HOME/.gemini/antigravity-cli/settings.json" 2>/dev/null; exit 0';

export function antigravityWindows(usage, model) {
  const groups = usage?.command?.data?.groups;
  if (!Array.isArray(groups)) throw new Error("agy usage gave no quota");
  const base = typeof model === "string" ? model.replace(/\s*\([^)]*\)\s*$/, "").trim() : "";
  const inUse = g => Boolean(base) && String(g?.description ?? "").includes(base);
  const ordered = [...groups.filter(inUse), ...groups.filter(g => !inUse(g))];
  return ordered.flatMap((g, i) => {
    const family = String(g?.name ?? "").replace(/\s+models$/i, "").trim() || "Antigravity";
    return (Array.isArray(g?.buckets) ? g.buckets : [])
      .filter(b => AGY_SPAN[b?.window] && Number.isFinite(b.remaining_fraction))
      .sort((a, b) => AGY_SPAN[a.window] - AGY_SPAN[b.window])
      .map(b => {
        const w = win(AGY_SPAN[b.window], (1 - b.remaining_fraction) * 100, b.reset_time || null);
        return { ...w, short: i ? `${w.short} ${family.split(" ")[0]}` : w.short, long: `${family} ${w.long.toLowerCase()}` };
      });
  });
}

async function antigravityUsage(machine) {
  const r = await exec("bash", ["-lc", AGY_SCRIPT], { on: machine, timeout: 30000 });
  const out = r?.stdout ?? "";
  if (r?.code !== 0) {
    const why = (r?.stderr || out).trim().split("\n").pop();
    throw new Error(r?.code === 127 ? `agy not found${machine ? ` on ${machine}` : ""}` : `agy usage failed${why ? `: ${why}` : ""}`);
  }
  const nl = out.indexOf("\n");
  let usage, settings = null;
  try { usage = JSON.parse(nl < 0 ? out : out.slice(0, nl)); } catch { throw new Error("agy usage gave no quota"); }
  try { settings = JSON.parse(out.slice(nl + 1)); } catch { /* no settings: keep agy's group order */ }
  return antigravityWindows(usage, settings?.model);
}

// Multi-provider harnesses: which provider they use, and where their logins live.
const HARNESS = {
  pi: { auth: ".pi/agent/auth.json" },
  opencode: { auth: ".local/share/opencode/auth.json" },
};
const UNDER = { anthropic: "claude", "openai-codex": "codex", openai: "codex", "github-copilot": "copilot" };

// On macOS, Claude Code keeps its login in the Keychain instead of .credentials.json. A config
// folder other than ~/.claude adds "-<first 8 hex of sha256(folder)>" to the service name.
// Read through `security` at fetch time and never stored.
async function keychainClaude(dir) {
  const script = '[ "$(uname)" = Darwin ] || exit 1; s="Claude Code-credentials"; [ "$1" = "$HOME/.claude" ] || s="$s-$(printf %s "$1" | shasum -a 256 | cut -c1-8)"; security find-generic-password -s "$s" -w';
  const r = await exec("sh", ["-c", script, "_", dir]).catch(() => null);
  if (r?.code !== 0) return null;
  try { return JSON.parse(r.stdout); } catch { return null; }
}

// Rebuilt from the plain source record each fetch, so the popup copy can refresh too.
async function creds(src) {
  const f = src.from;
  if (f.claude) {
    const o = ((await json(`${f.claude}/.credentials.json`)) ?? (await keychainClaude(f.claude)))?.claudeAiOauth;
    if (!o?.accessToken) throw new Error(`no Claude Code login in ${f.claude.replace(home(), "~")}`);
    return { token: o.accessToken, expires: o.expiresAt };
  }
  if (f.codex) {
    const t = (await json(".codex/auth.json"))?.tokens;
    if (!t?.access_token) throw new Error("no Codex ChatGPT login in ~/.codex");
    return { token: t.access_token, account: t.account_id };
  }
  if (f.kimi) {
    // Read only: Kimi refreshes this 15-minute token itself, under its own lock, while it runs.
    const t = await json(".kimi-code/credentials/kimi-code.json");
    if (!t?.access_token) throw new Error("no Kimi Code login in ~/.kimi-code");
    const config = await readTextFile(`${home()}/.kimi-code/config.toml`).catch(() => null);
    const base = /https:\/\/api\.kimi\.ai\/coding\/v1/.test(config ?? "") ? "https://api.kimi.ai/coding/v1" : "https://api.kimi.com/coding/v1";
    return { token: t.access_token, base, expires: Number(t.expires_at) * 1000 || undefined };
  }
  if (f.copilot) {
    const gh = (await json(".config/github-copilot/oauth.json"))?.["https://github.com/login/oauth"]?.[0]?.accessToken;
    const apps = Object.values({ ...(await json(".config/github-copilot/hosts.json")), ...(await json(".config/github-copilot/apps.json")) });
    const token = gh ?? apps.find(a => a?.oauth_token)?.oauth_token;
    if (!token) throw new Error("no GitHub Copilot login in ~/.config/github-copilot");
    return { token };
  }
  const e = (await json(HARNESS[f.harness].auth))?.[f.entry];
  if (e?.type !== "oauth") throw new Error(`no ${f.entry} login in ${f.harness}`);
  return { token: src.provider === "copilot" ? e.refresh : e.access, account: e.accountId, expires: e.expires };
}

const claudeDirs = [".claude", ".claude-personal"];
const claudeLabel = dir => (dir.split("/").pop().replace(/^\.claude-?/, "") || "claude");

const capital = s => s[0].toUpperCase() + s.slice(1);
const OMARCHY_USAGE_MAX_AGE = 12 * 60e3;
const OMARCHY_WINDOWS = { "5h window": 5 * H, "Weekly (7-day)": 7 * DAY };

function omarchyUsage(cache) {
  const fetchedAt = cache?.limitsFetchedAt, now = Date.now();
  if (cache?.ready !== true || cache.limitsStale !== false || !Number.isFinite(fetchedAt)
      || fetchedAt > now || now - fetchedAt > OMARCHY_USAGE_MAX_AGE || !Array.isArray(cache.limits)) {
    throw new Error("Omarchy subscription limits are stale or unavailable");
  }
  const limits = cache.limits.filter(limit => Object.hasOwn(OMARCHY_WINDOWS, limit?.label));
  if (!limits.length) throw new Error("Omarchy subscription limits are unavailable");
  if (new Set(limits.map(limit => limit.label)).size !== limits.length) {
    throw new Error("Omarchy subscription limits are invalid");
  }
  const windows = limits.map(({ label, percent, resetsAt }) => {
    const reset = typeof resetsAt === "string" && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(resetsAt) ? Date.parse(resetsAt) : NaN;
    if (!Number.isFinite(percent) || percent < 0 || percent > 1 || !Number.isFinite(reset)) {
      throw new Error("Omarchy subscription limits are invalid");
    }
    return win(OMARCHY_WINDOWS[label], percent * 100, new Date(reset).toISOString());
  });
  return { windows, fetched: new Date(fetchedAt).toISOString() };
}

const omarchySource = v => ({
  id: "omarchy.codex", provider: "openai", agent: v.program.name,
  label: "Omarchy", sub: "Omarchy's ChatGPT subscription; OpenCode account not verified",
  icon: v.program.icon, tint: v.program.tint, from: { omarchy: "codex", harness: "opencode", entry: "openai" },
});

// settings.json's "claude_labels" ({ "~/.claude": "Work" }) names a profile outright. Otherwise its
// organization ("Flexspring"), or "Personal" for the "<email>'s Organization" a personal account
// gets, else the folder's name. ~/.claude keeps its state in ~/.claude.json, other folders inside.
async function claudeName(dir) {
  const own = (await json(`${appHome()}/settings.json`))?.claude_labels?.[dir.replace(home(), "~")];
  if (typeof own === "string" && own) return own;
  const file = dir === `${home()}/.claude` ? `${home()}/.claude.json` : `${dir}/.claude.json`;
  const text = await readTextFile(file).catch(() => null);
  let org;
  try { org = JSON.parse(text ?? "{}")?.oauthAccount?.organizationName; } catch { /* mid-write or broken: the folder's name */ }
  if (!org) return capital(claudeLabel(dir));
  return /'s Organization$/.test(org) ? "Personal" : org;
}

function labelled(v, why) {
  return { id: `none.${v.program.key}`, agent: v.program.name, label: v.program.name, icon: v.program.icon, tint: v.program.tint, note: why ?? "no usage API" };
}

export async function sourcesFor(v, claudeDirOf, usageSource, isCurrent = () => true) {
  const key = v.program.key, agent = v.program.name;
  const icon = v.program.icon, tint = v.program.tint;
  if (key === "claude" || key === "claude-code") {
    const dir = await claudeDirOf(v.terminal);
    const dirs = dir ? [dir] : claudeDirs.map(d => `${home()}/${d}`);
    return Promise.all(dirs.map(async d => ({ id: `claude.${claudeLabel(d)}`, provider: "claude", agent, label: await claudeName(d), sub: d.replace(home(), "~"), icon, tint, from: { claude: d } })));
  }
  if (key === "codex") return [{ id: "codex", provider: "codex", agent, label: "codex", sub: "ChatGPT plan", icon, tint, from: { codex: true } }];
  if (key === "antigravity") {
    // "<machine>/<id>" is a terminal on another machine: agy is asked there.
    const slash = v.terminal?.indexOf("/") ?? -1;
    const machine = slash > 0 ? v.terminal.slice(0, slash) : null;
    return [{ id: `antigravity.${machine ?? "local"}`, provider: "antigravity", agent, label: "antigravity", sub: machine ? `agy on ${machine}` : "agy", icon, tint, from: { antigravity: machine } }];
  }
  if (/^kimi/.test(key)) return [{ id: "kimi", provider: "kimi", agent, label: "Kimi", sub: "Kimi Code plan", icon, tint, from: { kimi: true } }];
  if (key === "copilot") return [{ id: "copilot", provider: "copilot", agent, label: "copilot", sub: "GitHub Copilot", icon, tint, from: { copilot: true } }];
  const h = HARNESS[key];
  if (!h) return [labelled(v)];
  const isPi = key === "pi";
  const [piProvider, model, , defaultProfile] = v.piModel ?? [];
  if (isPi && !model) return [labelled(v, "model unavailable")];
  const fields = isPi ? { model } : {};
  const config = isPi ? null : await json(".config/opencode/opencode.json");
  const entry = isPi ? piProvider : (typeof config?.model === "string" ? config.model.split("/")[0] : null);
  if (!isCurrent()) return [];
  if (key === "opencode" && usageSource === "omarchy"
      && (entry === "openai" || (!entry && config?.providers?.openai))) return [omarchySource(v)];
  if (!isCurrent()) return [];
  const provider = Object.hasOwn(UNDER, entry) ? UNDER[entry] : null;
  if (isPi && provider && (defaultProfile !== true || v.terminal?.includes("/"))) {
    return [{ ...labelled(v, "quota unavailable for this Pi profile"), ...fields }];
  }
  const auth = provider ? (await json(h.auth))?.[entry] : null;
  if (!provider || auth?.type !== "oauth") {
    const source = { ...labelled(v, `${entry ?? "its provider"}: no usage API`), ...fields };
    return key === "opencode" ? [{ ...source, from: { harness: key, entry: entry ?? null } }] : [source];
  }
  // Same ChatGPT account as Codex's own login: share its numbers and its fresher token.
  if (provider === "codex" && auth.accountId && auth.accountId === (await json(".codex/auth.json"))?.tokens?.account_id) {
    return [{ ...fields, id: "codex", provider, agent, label: key, sub: `via ${entry} (Codex login)`, icon, tint, from: { codex: true, ...(key === "opencode" ? { harness: key, entry } : {}) } }];
  }
  return [{ ...fields, id: `${key}.${provider}`, provider, agent, label: key, sub: `via ${entry}`, icon, tint, from: { harness: key, entry } }];
}

export async function fetchUsage(src, withMetadata = false) {
  let result;
  if (src.from?.omarchy === "codex") result = omarchyUsage(await json(".local/state/omarchy/agents/usage/codex.json"));
  else if (src.provider === "antigravity") result = { windows: await antigravityUsage(src.from.antigravity) };
  else {
    const c = await creds(src);
    if (c.expires && c.expires < Date.now()) throw new Error(`token expired, use ${src.agent} to refresh it`);
    result = { windows: await PROVIDERS[src.provider].usage(c) };
  }
  return withMetadata ? result : result.windows;
}
