import { h_flex, v_flex } from "gpui-base";
import { appHome, home, shared, setShared, window as app } from "herdr";
import { QUOTA_AGENTS, ONLINE_QUOTAS, agentOn } from "./usage-agents.js";
import { settingsSources, ONLINE_CHECKS, copilotTarget, hostName, HIDDEN_QUOTAS, QUOTA_LINKS, quotaPrefs, quotaId, subscriptionName, linkTargets, cliId, isCli, isCodexCli, pollReadings } from "./subscriptions.js";
import { simpleMode } from "./usage-mode.js";
import { button, caption, pathRow, row, section, toggle } from "./settings-ui.js";

function change(key, id, value) {
  const next = { ...shared(key) };
  if (value) next[id] = value;
  else delete next[id];
  setShared(key, next);
}

function controls(items) {
  return h_flex().flex_wrap().gap(12).items_center().children(items);
}

function labeledSwitch(t, id, label, title, on, click) {
  return h_flex().gap(7).items_center().child(caption(t, label)).child(toggle(t, id, title, on, click));
}

function age(at, now) {
  const minutes = Math.max(0, Math.floor((now - at) / 60_000));
  return minutes >= 1440 ? `${Math.floor(minutes / 1440)} d ago`
    : minutes >= 60 ? `${Math.floor(minutes / 60)} h ago` : minutes ? `${minutes} min ago` : "just now";
}

const CHECK_DEADLINE = 150_000;

// The settings view may be the only overlay still alive after a check was
// interrupted. Wake it once at the next deadline, without starting a poll.
function scheduleCheckDeadline(view, cx, now) {
  const deadlines = (shared(ONLINE_CHECKS) ?? []).filter(c => c.ok == null)
    .map(c => c.started + CHECK_DEADLINE).filter(end => end > now);
  const next = deadlines.length ? Math.min(...deadlines) : null;
  if (next === view.checkDeadline) return;
  view.checkDeadline = next;
  if (!next) return;
  cx.spawn(async task => {
    await task.sleep(next - now);
    if (view.checkDeadline === next) {
      view.checkDeadline = null;
      task.notify();
    }
  });
}

function checkStatus(online, enabled, masked, now) {
  if (shared(online.key) !== true) return "Online checks off.";
  if (!enabled) return "Online checks are paused.";
  const checks = (shared(ONLINE_CHECKS) ?? []).filter(c => c.id === online.id);
  if (!checks.length) return "Online checks on. Open Agent Usage and press R for the first check.";
  let retry = false;
  const lines = checks.map(c => {
    const host = hostName(c.host, masked);
    if (c.ok) return `${host} · quota received ${age(c.success, now)}`;
    const pending = c.ok == null && now - c.started < CHECK_DEADLINE;
    if (!pending) retry = true;
    const status = pending ? "Checking…" : (c.ok == null ? "Check interrupted" : "No quota returned") + " " + age(c.started, now);
    return `${host} · ${status}${c.success ? " · last success " + age(c.success, now) : ""}`;
  });
  if (retry) lines.push(`Check that ${online.id === "agy" ? online.name : online.name + " CLI"} is installed and signed in. Press R in Agent Usage to retry.`);
  return lines.join("\n");
}

function linkPage(view, t, source, targets, cache, prefs, name) {
  const back = cx => {
    view.linking = null;
    view.handle?.focus();
    cx.notify();
  };
  const page = v_flex().w_full().gap(14)
    .child(h_flex().child(button(t, "back-subscriptions", "Back to subscriptions", back)));
  const { id, cacheTarget } = view.linking;
  if (!source || !targets.length || (isCli(id) && cacheTarget !== copilotTarget(cache))) {
    return page.child(caption(t, "The available sources changed. Go back and check the accounts again."));
  }
  page.child(section(t, "Link " + name(id),
    "Choose a subscription only if you’ve confirmed it uses the same account. Each window uses the freshest available reading. The combined quota has no project estimates."));
  if (isCli(id)) page.child(caption(t, "Copilot CLI doesn’t identify your login. Unlink before you change CLI accounts on this machine."));
  for (const target of targets) {
    const hidden = prefs.hidden[target] === true;
    const host = isCli(id) ? `Cache · ${hostName(cache.cacheMachine, prefs.masked)}. ` : "";
    const detail = hidden ? "Hidden. Linking will turn Show on for the combined subscription."
      : "Show here controls both sources after linking.";
    const replaces = prefs.links[target];
    const warning = replaces ? " Linking here removes this source’s unavailable link." : "";
    page.child(row(t, name(target), host + detail + warning,
      button(t, "confirm-" + target, hidden ? "Same account · link and show" : "Same account", cx => {
        // The confirmation may outlive a file scan or a change in permissions.
        const current = settingsSources(shared);
        const live = quotaPrefs(shared);
        if (live.links[target] !== replaces || live.links[id] !== prefs.links[id] ||
            (live.hidden[target] === true) !== hidden) return back(cx);
        if (isCli(id)) {
          if (!live.copilotOnline || !agentOn(shared, "copilot") || cacheTarget !== copilotTarget(current.copilot) ||
              !current.online?.some(q => cliId(q) === id)) return back(cx);
        } else {
          const files = [...(current.quotas ?? []), ...live.codexSources];
          const q = files.find(item => quotaId(item) === id);
          if (!q || !linkTargets(q, files, live.links).includes(target) ||
              files.some(item => live.links[quotaId(item)] === id)) return back(cx);
        }
        const links = { ...live.links, [id]: cacheTarget ?? target };
        if (replaces) delete links[target];
        if (hidden) change(HIDDEN_QUOTAS, target, false);
        setShared(QUOTA_LINKS, links);
        back(cx);
      }), target));
  }
  return page;
}

export function subscriptionSettings(view, t, cx) {
  if (view.guide || view.setup === "claude" || view.setup === "pi") return localSetup(view, t);
  const prefs = quotaPrefs(shared);
  const name = id => subscriptionName(id, prefs.masked);
  const limits = settingsSources(shared);
  const quotas = [...(limits.quotas ?? []), ...prefs.codexSources];
  const now = Date.now();
  if (cx) scheduleCheckDeadline(view, cx, now);
  const cliRows = prefs.copilotOnline && agentOn(shared, "copilot") ? limits.online ?? [] : [];
  const value = id => agentOn(shared, id) ? limits[id] : null;
  const cache = value("copilot");
  const cacheTarget = copilotTarget(cache);
  const readings = pollReadings(value("claude"), value("codex"), now, cache, value("agy"), limits.quotas ?? [], { ...prefs, hidden: {} }, cliRows);
  const sources = new Map([...quotas.map(q => [quotaId(q), q]), ...cliRows.map(q => [cliId(q), q])]);
  const targets = id => isCli(id) ? (cacheTarget ? ["copilot"] : []) : linkTargets(sources.get(id), quotas, prefs.links);
  const destination = id => {
    const saved = prefs.links[id];
    if (isCli(id)) return cacheTarget && saved === cacheTarget ? "copilot" : null;
    return saved && targets(id).includes(saved) ? saved : null;
  };
  const incoming = new Map();
  for (const id of sources.keys()) {
    const target = destination(id);
    if (!target) continue;
    if (!incoming.has(target)) incoming.set(target, []);
    incoming.get(target).push(name(id));
  }
  const combined = id => {
    const names = incoming.get(id);
    if (!names) return "";
    const r = readings.find(r => r.id === id);
    const windows = r?.week && r.fiveHour && r.weekFrom !== r.shortFrom
      ? ` Weekly from ${name(r.weekFrom)}, five-hour from ${name(r.shortFrom)}.` : "";
    return `Includes ${names.join(", ")}. Show controls the combined subscription.${windows}`;
  };
  if (view.linking) {
    const id = view.linking.id;
    return linkPage(view, t, sources.get(id), sources.has(id) && !incoming.has(id) ? targets(id) : [], cache, prefs, name);
  }
  const content = v_flex().w_full().gap(22);
  const simple = view.helpers?.simple !== false && simpleMode(shared);
  const views = simple ? "limits dialog and sidebar" : "dashboard and sidebar";
  const visibility = id => labeledSwitch(t, "visible-" + id, "Show", "Show " + name(id) + " on the " + views,
    prefs.hidden[id] !== true, () => change(HIDDEN_QUOTAS, id, !prefs.hidden[id]));
  const setupLink = (id, label) => button(t, "setup-" + id, label, cx => {
    view.setup = id;
    view.handle?.focus();
    cx.notify();
  });
  const subs = section(t, simple ? "Limits dialog and sidebar" : "Dashboard and sidebar", simple
    ? "Hidden limits still update. Simple mode checks only this computer. Returning to the dashboard also allows online checks on connected machines."
    : "Hidden limits still update. Online checks run here and on connected machines. They’re off by default.",
    controls([setupLink("claude", "Set up Claude"), setupLink("pi", "Set up Pi")]));
  for (const a of QUOTA_AGENTS) {
    const reading = readings.find(r => r.id === a.id);
    const resets = [reading?.week, reading?.fiveHour, ...(reading?.shorts ?? []), reading, ...Object.values(reading?.free ?? {})]
      .map(r => r?.resets).filter(Boolean);
    const expired = resets.length && resets.every(time => time <= now);
    const online = ONLINE_QUOTAS.find(q => q.id === a.id);
    const actions = [];
    const enabled = agentOn(shared, a.id);
    let detail = !enabled ? "To read this agent, turn it on in Collection." : a.limit;
    if (online) {
      const { key, name } = online;
      const allowed = shared(key) === true;
      if (enabled && a.id === "codex") detail = "Sessions offline or ChatGPT via Codex CLI.";
      if (enabled && a.id === "agy" && !allowed) detail = "Limits require an online check. Usage works offline.";
      if (enabled && a.id === "copilot" && cache?.at) {
        detail = `${cacheTarget ? "Cache" : "Session reading"} · ${hostName(cache.cacheMachine, prefs.masked)}`;
      }
      detail += "\n" + checkStatus(online, enabled, prefs.masked, now);
      actions.push(labeledSwitch(t, "online-" + a.id, "Check online", "Allow online " + name + " quota checks via " + online.method,
        allowed, () => setShared(key, shared(key) !== true)));
    }
    if (expired) detail += "\nWaiting for a new reading after reset.";
    if (incoming.has(a.id)) detail += "\n" + combined(a.id);
    actions.push(visibility(a.id));
    subs.child(row(t, online?.name ?? a.name, detail, controls(actions), a.id));
  }
  const accounts = section(t, "Additional sources",
    simple ? "To refresh local limits, open Agent Usage and press R. Link only apps that use the same account."
      : "To refresh, press R in Agent Usage. Link only sources for the same account.");
  if (!sources.size) accounts.child(caption(t, "No additional readings yet. For Pi, send a message after setup. Some replies contain no limits."));
  for (const [id, q] of sources) {
    const saved = prefs.links[id];
    const dest = destination(id);
    const actions = [];
    if (saved) actions.push(button(t, "unlink-" + id, "Unlink", () => change(QUOTA_LINKS, id, null)));
    if (!dest && !incoming.has(id) && targets(id).length) {
      actions.push(button(t, "link-" + id, saved ? "Review link…" : "Link…", cx => {
        view.linking = { id, cacheTarget: isCli(id) ? cacheTarget : null };
        view.handle?.focus();
        cx.notify();
      }));
    }
    if (!dest) actions.push(visibility(id));
    const reset = Math.max(q.week?.resets ?? 0, q.fiveHour?.resets ?? 0, q.resets ?? 0,
      q.free?.chat?.resets ?? 0, q.free?.completions?.resets ?? 0);
    const state = q.unlimited ? "Unlimited" : reset <= now ? "Awaiting reading"
      : (now - q.at >= 21_600_000 ? "Stale · " : "Read ") + age(q.at, now);
    const association = dest ? `Linked to ${name(dest)} · ${prefs.hidden[dest] ? "hidden" : "shown"} there`
      : incoming.has(id) ? combined(id)
      : isCodexCli(id) && !q.key ? "Separate · CLI returned no account ID"
      : isCli(id) && !cacheTarget ? "Separate · no identifiable cache"
      : saved ? (isCli(id) ? "Cache changed. Confirm the account again." : "Linked source unavailable")
      : "Unlinked";
    accounts.child(row(t, name(id), `${association} · ${state}`, controls(actions), id));
  }
  for (const [id, target] of Object.entries(prefs.links)) {
    if (sources.has(id) || !(id.startsWith("q:") || isCli(id) || isCodexCli(id))) continue;
    const detail = isCodexCli(id) ? "Previous Codex login or unavailable CLI · saved link to " + name(target)
      : isCli(id) ? "CLI unavailable · saved Copilot link" : `Unavailable · linked to ${name(target)}`;
    accounts.child(row(t, name(id), detail, button(t, "unlink-" + id, "Unlink", () => change(QUOTA_LINKS, id, null)), id));
  }
  return content.child(subs).child(accounts).child(localSetup(view, t));
}

// Keep the real file names for copying. During screen sharing hide both the
// user's home and any custom Herdr home, including paths outside that home.
function setupPaths() {
  const windows = app()?.platform === "windows";
  const hidden = shared("names.hidden") === true;
  const path = (root, suffix, maskedRoot) => {
    const full = root.replace(windows ? /[\\/]+$/ : /\/+$/, "") + "/" + suffix;
    const value = windows && /^[A-Za-z]:|^\\\\/.test(full) ? full.replaceAll("/", "\\") : full;
    return { value, display: hidden ? maskedRoot + "/" + suffix : value };
  };
  return {
    hidden, windows,
    claude: path(appHome(), "mods/agent-usage/claude-statusline.mjs", "…"),
    settings: path(home(), ".claude/settings.json", "~"),
    pi: path(appHome(), "mods/agent-usage/pi-quotas.js", "…"),
    destination: path(home(), ".pi/agent/extensions/pi-quotas.js", "~"),
  };
}

function localSetup(view, t) {
  const paths = setupPaths();
  const setup = v_flex().w_full().gap(18).flex_none();
  const copy = (key, label, text) => button(t, key, view.copied === key ? "Copied" : label, cx => {
    cx.write_to_clipboard(text);
    view.copied = key;
    cx.notify();
    cx.timer.after(2200, cx => { if (view.copied === key) { view.copied = null; cx.notify(); } });
  });
  const file = paths.claude.value;
  const quoted = paths.windows ? '"' + file.replaceAll("\\", "/") + '"' : "'" + file.replaceAll("'", "'\\''") + "'";
  const config = { statusLine: { type: "command", command: "node " + quoted } };
  const focused = view.setup === "claude" || view.setup === "pi";
  const guide = view.helpers?.claude !== false && button(t, "claude-guide",
    view.guide ? (focused ? "Back to Claude setup" : "Back to subscriptions") : "Custom statusline", cx => {
      view.guide = !view.guide;
      view.handle?.focus();
      cx.notify();
    });
  if (view.guide && view.helpers?.claude !== false) {
    const example = { statusLine: { type: "command", command: config.statusLine.command + " -- node /path/to/previous.mjs" } };
    return v_flex().w_full().gap(14)
      .child(h_flex().child(guide))
      .child(section(t, "Keep your current display", "If your statusline already writes the Agent Usage cache, keep it as it is.")
        .when(paths.windows, el => el.child(caption(t, "On Windows, use an .exe or node with a script path. The wrapper can’t run .cmd or .bat files directly.")))
        .child(row(t, "Wrap your command",
          "Replace node /path/to/previous.mjs in the example with your executable and arguments. Put pipes or redirects in a separate script. Merge statusLine into ~/.claude/settings.json. The helper forwards the original input.",
          copy("claude-example", "Copy example", JSON.stringify(example, null, 2)))))
      .child(section(t, "Write your own cache", "Read the statusline JSON from stdin. Save ~/.claude/statusline/.usage-cache.json after a reply. Print your normal display to stdout.")
        .child(row(t, "From Claude Code to the cache", fields, copy("claude-format", "Copy format guide", cacheGuide)))
        .child(caption(t, "Use percentages from 0 to 100 and Unix milliseconds. Skip missing windows. If neither is present, leave the file alone.")))
      .child(caption(t, "Restart Claude Code, send a message and refresh Agent Usage. Only replies with rate limits can update the cache."));
  }
  if (focused) setup.child(h_flex().child(button(t, "back-subscriptions", "Back to subscriptions", cx => {
    view.setup = null;
    view.handle?.focus();
    cx.notify();
  })));
  const notice = paths.hidden ? " Paths are hidden on screen. Copy uses the full paths." : "";
  if (view.setup !== "pi") {
    const claude = section(t, "Claude Code statusline", "Already seeing limits? Keep your setup. If you have a statusLine command, choose Custom statusline to keep your display. Only use Copy JSON for a new statusline. Merge just the statusLine entry and keep your other settings." + notice);
    if (view.helpers?.claude !== false) {
      claude.child(pathRow(t, "Claude Code settings file", paths.settings.display,
        controls([guide, copy("claude", "Copy JSON", JSON.stringify(config, null, 2))])))
        .child(pathRow(t, "Helper used by the copied command", paths.claude.display,
          copy("claude-path", "Copy path", paths.claude.value)))
        .child(caption(t, "Restart Claude Code and send a message. Open Agent Usage and press R. Session history works without this step."));
    } else claude.child(caption(t, "Update Agent Usage to install the Claude Code helper."));
    setup.child(claude);
  }
  if (view.setup === "claude") return setup;
  const pi = section(t, "Pi extension", "Copy the file itself to Pi’s extensions folder. The buttons only copy paths." + notice);
  if (view.helpers?.pi !== false) {
    pi.child(pathRow(t, "1. Copy this file", paths.pi.display, copy("pi", "Copy source path", paths.pi.value)))
      .child(pathRow(t, "2. Save the copy here", paths.destination.display, copy("pi-destination", "Copy destination path", paths.destination.value)))
      .child(caption(t, "Create the extensions folder if needed. Keep the filename pi-quotas.js."))
      .child(row(t, "3. Using multiple Pi profiles?",
        "Set PI_HERDR_ACCOUNT before starting Pi. Use a unique label like work or personal. Profiles with the same or no label overwrite readings and share links for that provider.",
        copy("pi-account", "Copy variable name", "PI_HERDR_ACCOUNT")))
      .child(caption(t, "Use 1–24 lowercase letters, digits or dashes. Start with a letter or digit. Invalid labels prevent saving."))
      .child(row(t, "4. Reload Pi and check for a reading", "Restart Pi if you set a label. Otherwise run /reload in Pi. Send a message. Open Agent Usage and press R. Look for Pi under Subscriptions → Additional sources.",
        copy("pi-reload", "Copy /reload", "/reload")))
      .child(caption(t, "Pi saves limits only when replies include them. If OpenAI omits them, enable Check online for Codex with the same ChatGPT login in Codex CLI. Copy the file again after updates."));
  } else pi.child(caption(t, "Update Agent Usage to install the Pi helper."));
  return setup.child(pi);
}

const fields = `rate_limits.seven_day.used_percentage → sevenDay
rate_limits.seven_day.resets_at × 1000 → sevenDayResets
rate_limits.five_hour.used_percentage → fiveHour
rate_limits.five_hour.resets_at × 1000 → fiveHourResets`;

const cacheGuide = `Agent Usage reads ~/.claude/statusline/.usage-cache.json
Read Claude Code's statusline JSON from stdin. Keep your normal display on stdout.
Map these fields to a JSON object in the cache file.

${fields}

Percentages are numbers from 0 to 100. Reset times are Unix milliseconds.
Omit missing windows. Leave the cache alone when neither window is present.
Replace the file atomically. The dates below are examples. Use the actual reset times.

Example cache
{"sevenDay":42,"sevenDayResets":1800259200000,"fiveHour":11,"fiveHourResets":1800007200000}
`;
