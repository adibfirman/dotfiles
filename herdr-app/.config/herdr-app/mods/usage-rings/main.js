import { View, div, image, svg, PathBuilder } from "gpui-kit";
import { h_flex, v_flex, HoverCard } from "gpui-base";
import {
  agents,
  checking,
  exec,
  home,
  layout,
  layoutOptions,
  readTextFile,
  run,
  settings,
  shared,
  spaces,
  theme,
  updates,
  window as app,
} from "herdr";
import { parseClaudeUsage, parseAgyUsage, formatReset, barTone, arcSegments } from "./data.js";

const CLAUDE_CACHE = () => `${home()}/.claude/.usage-cache.json`;
const CLAUDE_TICK_MS = 60_000;
const CLAUDE_STALE_MS = 5 * 60_000;
const AGY_POLL_MS = 5 * 60_000;

const RING_SIZE = 34;
const RING_CENTER = RING_SIZE / 2;
const OUTER_R = 14.8;
const INNER_R = 10.8;
const STROKE_W = 2.2;

const PROVIDERS = {
  claude: { name: "Claude", icon: "icons/claude.svg", accent: "#e3814f" },
  agy: { name: "Agy", icon: "icons/antigravity.svg", accent: "#38bdf8" },
};

const NAV_ITEMS = [
  { id: "spaces", label: "Spaces", icon: "mods/omarchy-chrome/folder.svg" },
  { id: "runs", label: "Runs", icon: "mods/omarchy-chrome/forge.svg" },
  { id: "agents", label: "Agents", icon: "mods/omarchy-chrome/terminal.svg" },
  { id: "machine-stats", label: "Stats", icon: "mods/usage-rings/activity.svg" },
];

const REFRESH_ICON = "mods/usage-rings/refresh.svg";
const MONO = () => settings()?.font_family ?? "JetBrains Mono";
const usageOn = () => (shared("powertools.features") ?? layoutOptions()).agent_usage !== false;

const CLAUDE_REFRESH_SH = `CACHE="$HOME/.claude/.usage-cache.json"
TOK=$(security find-generic-password -s "Claude Code-credentials" -w 2>/dev/null | jq -r '.claudeAiOauth.accessToken // empty')
[ -n "$TOK" ] || exit 1
curl -s -m 8 \
  -H "Authorization: Bearer $TOK" \
  -H "anthropic-beta: oauth-2025-04-20" \
  "https://api.anthropic.com/api/oauth/usage" -o "$CACHE.tmp" 2>/dev/null \
  && jq -e '.five_hour and .seven_day' "$CACHE.tmp" >/dev/null 2>&1 \
  && mv "$CACHE.tmp" "$CACHE" 2>/dev/null
rc=$?
rm -f "$CACHE.tmp" 2>/dev/null
exit $rc`;

const AGY_USAGE_SH = `PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"
exec agy usage --json`;

function findNode(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const hit = findNode(child, id);
    if (hit) return hit;
  }
  return null;
}

function activePanelId() {
  const root = layout();
  const sidebar = findNode(root, "sidebar");
  if (!sidebar || sidebar.hidden) return null;
  const stack = findNode(sidebar, "sidebar-stack");
  return stack?.active ?? null;
}

function selectPanel(id) {
  const active = activePanelId();
  if (active === id) {
    run("layout.hide", { id: "sidebar" });
    return;
  }
  run("layout.select", { stack: "sidebar-stack", child: id });
  run("layout.show", { id: "sidebar" });
}

function buildArcPath(r, pct) {
  const segs = arcSegments(RING_CENTER, RING_CENTER, r, pct);
  if (segs.length === 0) return null;
  const builder = PathBuilder.stroke(STROKE_W).move_to(segs[0].from.x, segs[0].from.y);
  for (const s of segs) {
    builder.arc_to(r, r, 0, false, true, s.to.x, s.to.y);
  }
  return builder.build();
}

function toneColor(leftPct, t) {
  const tone = barTone(leftPct);
  if (tone === "crit") return t.ansi1;
  if (tone === "warn") return t.ansi3;
  if (tone === "ok") return t.ansi2;
  return t.dim;
}

function ringColor(leftPct, accent, t) {
  if (leftPct === null || leftPct === undefined) return t.dim;
  if (leftPct < 15) return t.ansi1;
  return accent;
}

export default class UsageRings extends View {
  init(_props, cx) {
    this.claude = null;
    this.agy = null;
    this.agyAt = 0;
    this.claudeBusy = false;
    this.agyBusy = false;
    this.timer = null;
    this.outerTrack = buildArcPath(OUTER_R, 100);
    this.innerTrack = buildArcPath(INNER_R, 100);
    if (!checking()) this.start(cx);
  }

  start(cx) {
    if (this.timer || !usageOn()) return;
    this.timer = cx.timer.every(CLAUDE_TICK_MS, (cx) => {
      if (!usageOn()) return this.stop();
      if (app()?.active === false) return;
      cx.spawn(async (cx) => this.pollAll(cx, false));
    });
    cx.spawn(async (cx) => this.pollAll(cx, false));
  }

  stop() {
    this.timer?.cancel();
    this.timer = null;
  }

  close() {
    this.stop();
  }

  async pollAll(cx, force) {
    await Promise.all([
      this.pollClaude(cx, force),
      this.pollAgy(cx, force),
    ]);
  }

  async readClaudeCache() {
    try {
      const text = await readTextFile(CLAUDE_CACHE());
      if (!text) return null;
      return parseClaudeUsage(text, Date.now());
    } catch {
      return null;
    }
  }

  async claudeCacheAgeMs() {
    try {
      const mac = app()?.platform !== "linux";
      const r = await exec("stat", mac ? ["-f", "%m", CLAUDE_CACHE()] : ["-c", "%Y", CLAUDE_CACHE()], { timeout: 5000 });
      const sec = Number(r.stdout.trim());
      if (r.code === 0 && Number.isFinite(sec)) return Math.max(0, Date.now() - sec * 1000);
    } catch {}
    return Infinity;
  }

  async pollClaude(cx, force) {
    if (this.claudeBusy || !usageOn()) return;
    this.claudeBusy = true;
    if (force) cx.notify();
    try {
      const cached = await this.readClaudeCache();
      if (cached) {
        this.claude = cached;
        cx.notify();
      }
      const age = await this.claudeCacheAgeMs();
      if (force || !cached || age >= CLAUDE_STALE_MS) {
        const r = await exec("sh", ["-c", CLAUDE_REFRESH_SH], { timeout: 12_000 });
        if (r.code === 0) {
          const fresh = await this.readClaudeCache();
          if (fresh) this.claude = fresh;
        }
      }
    } catch {} finally {
      this.claudeBusy = false;
      cx.notify();
    }
  }

  async pollAgy(cx, force) {
    if (this.agyBusy || !usageOn()) return;
    const now = Date.now();
    if (!force && this.agy && now - this.agyAt < AGY_POLL_MS) return;
    this.agyBusy = true;
    if (force) cx.notify();
    try {
      const r = await exec("sh", ["-c", AGY_USAGE_SH], { timeout: 15_000 });
      if (r.code === 0 && r.stdout) {
        const parsed = parseAgyUsage(r.stdout, Date.now());
        if (parsed) {
          this.agy = parsed;
          this.agyAt = Date.now();
        }
      }
    } catch {} finally {
      this.agyBusy = false;
      cx.notify();
    }
  }

  renderNavButton(item, active, count, dotColor, t) {
    const tip = typeof count === "number" && count > 0 ? `${item.label} (${count})` : item.label;
    return div()
      .id(`rail-nav-${item.id}`)
      .relative()
      .size(34)
      .flex_none()
      .flex()
      .items_center()
      .justify_center()
      .rounded(7)
      .cursor_pointer()
      .tooltip(tip)
      .bg(active ? t.surface : t.foreground + "00")
      .text_color(active ? t.foreground : t.muted)
      .hover((st) => st.bg(active ? t.surface : t.hover).text_color(t.foreground))
      .on_click(() => selectPanel(item.id))
      .child(svg(item.icon).size(16).flex_none())
      .when(Boolean(dotColor), (d) =>
        d.child(div().absolute().top(5).right(5).size(6).rounded_full().bg(dotColor))
      );
  }

  renderFooterButton(id, icon, label, action, hasDot, t) {
    return div()
      .id(`rail-footer-${id}`)
      .relative()
      .size(32)
      .flex_none()
      .flex()
      .items_center()
      .justify_center()
      .rounded(7)
      .cursor_pointer()
      .tooltip(label)
      .text_color(t.muted)
      .hover((st) => st.bg(t.hover).text_color(t.foreground))
      .on_click(action)
      .child(svg(icon).size(15).flex_none())
      .when(Boolean(hasDot), (d) =>
        d.child(div().absolute().top(5).right(5).size(6).rounded_full().bg(t.accent))
      );
  }

  renderRing(id, data, t) {
    const meta = PROVIDERS[id];
    const outerPct = data?.outerPct ?? null;
    const innerPct = data?.innerPct ?? null;
    const outerArc = outerPct !== null ? buildArcPath(OUTER_R, outerPct) : null;
    const innerArc = innerPct !== null ? buildArcPath(INNER_R, innerPct) : null;

    const ring = div()
      .id(`usage-ring-icon-${id}`)
      .relative()
      .w(RING_SIZE)
      .h(RING_SIZE)
      .flex_none()
      .cursor_pointer()
      .rounded_full()
      .hover((st) => st.bg(t.hover));

    if (this.outerTrack) ring.child(window.paint_path(this.outerTrack, t.border).absolute().top(0).left(0).size_full());
    if (this.innerTrack) ring.child(window.paint_path(this.innerTrack, t.border).absolute().top(0).left(0).size_full());
    if (outerArc) ring.child(window.paint_path(outerArc, ringColor(outerPct, meta.accent, t)).absolute().top(0).left(0).size_full());
    if (innerArc) ring.child(window.paint_path(innerArc, ringColor(innerPct, meta.accent, t)).absolute().top(0).left(0).size_full());

    ring.child(
      div()
        .absolute()
        .top(0)
        .left(0)
        .size_full()
        .flex()
        .items_center()
        .justify_center()
        .child(image(meta.icon).w(13).h(13).flex_none())
    );
    return ring;
  }

  renderCard(id, data, busy, t) {
    const meta = PROVIDERS[id];
    const now = Date.now();
    const mono = MONO();

    const header = h_flex()
      .items_center()
      .gap(8)
      .child(image(meta.icon).w(16).h(16).flex_none())
      .child(div().flex_1().min_w(0).font_semibold().text_size(13).text_color(t.foreground).child(meta.name))
      .child(
        div()
          .id(`usage-refresh-${id}`)
          .p(4)
          .rounded(5)
          .cursor_pointer()
          .hover((st) => st.bg(t.hover))
          .on_click((_e, cx) => {
            if (id === "claude") cx.spawn(async (cx) => this.pollClaude(cx, true));
            else cx.spawn(async (cx) => this.pollAgy(cx, true));
          })
          .child(svg(REFRESH_ICON).w(13).h(13).text_color(busy ? t.dim : t.muted))
      );

    const card = v_flex()
      .w(300)
      .p(12)
      .gap(10)
      .rounded(9)
      .bg(t.popover)
      .border_1()
      .border_color(t.border)
      .text_color(t.foreground)
      .child(header);

    if (!data || !data.groups.length) {
      return card.child(
        div().text_size(12).text_color(t.muted).child(busy ? "Refreshing…" : "No reading yet")
      );
    }

    for (const group of data.groups) {
      const section = v_flex().gap(8);
      if (group.name) {
        section.child(div().text_size(11).font_semibold().text_color(t.muted).child(group.name));
      }
      for (const bar of group.bars) {
        const resetText = formatReset(bar.resetsAt, now);
        const fillColor = toneColor(bar.leftPct, t);
        const barRow = v_flex()
          .gap(4)
          .child(
            h_flex()
              .items_center()
              .gap(6)
              .child(div().font_family(mono).font_semibold().text_size(13).text_color(t.foreground).child(`${bar.leftPct}%`))
              .child(div().flex_1().min_w(0).truncate().text_size(12).text_color(t.muted).child(`${bar.label} left`))
              .when(Boolean(resetText), (d) =>
                d.child(div().flex_none().text_size(11).text_color(t.dim).child(resetText))
              )
          )
          .child(
            div()
              .relative()
              .w_full()
              .h(4)
              .rounded(2)
              .bg(t.border)
              .child(
                div()
                  .absolute()
                  .left(0)
                  .top(0)
                  .h_full()
                  .w(`${Math.max(0, Math.min(100, bar.leftPct))}%`)
                  .rounded(2)
                  .bg(fillColor)
              )
          );
        section.child(barRow);
      }
      card.child(section);
    }

    return card;
  }

  render(cx) {
    const showUsage = usageOn();
    if (!showUsage && this.timer) this.stop();
    if (showUsage && !checking() && !this.timer) {
      cx.spawn(async (cx) => {
        await cx.sleep(0);
        if (usageOn()) this.start(cx);
      });
    }

    const t = theme();
    const active = activePanelId();
    const liveAgents = agents() ?? [];
    const agentDot = liveAgents.some((a) => a.status === "blocked")
      ? t.blocked
      : liveAgents.some((a) => a.status === "working")
        ? t.accent
        : null;

    const counts = {
      spaces: (spaces() ?? []).length,
      runs: Number(shared("sidebar.counts.runs")) || 0,
      agents: shared("sidebar.counts.agents") ?? liveAgents.length,
    };

    const runStatus = shared("sidebar.status.runs");
    const runsDot = runStatus === "blocked" ? t.blocked : runStatus === "working" ? t.accent : null;

    const topNav = v_flex().items_center().gap(6);
    for (const item of NAV_ITEMS) {
      const dot = item.id === "agents" ? agentDot : item.id === "runs" ? runsDot : null;
      topNav.child(this.renderNavButton(item, active === item.id, counts[item.id] ?? 0, dot, t));
    }

    const bottom = v_flex().items_center().gap(8);
    if (showUsage) {
      const rings = v_flex().items_center().gap(6);
      const items = [
        ["claude", this.claude, this.claudeBusy],
        ["agy", this.agy, this.agyBusy],
      ];
      for (const [id, data, busy] of items) {
        rings.child(
          HoverCard.new(`usage-hover-${id}`)
            .anchor("left_center")
            .open_delay(150)
            .close_delay(250)
            .trigger(this.renderRing(id, data, t))
            .content(div().pl(10).child(this.renderCard(id, data, busy, t)))
        );
      }
      bottom.child(rings);
      bottom.child(div().w(24).h(1).bg(t.border));
    }

    const footer = v_flex()
      .items_center()
      .gap(4)
      .child(this.renderFooterButton("add", "mods/omarchy-chrome/plus.svg", "Add machine", () => run("mod.open", { name: "omarchy-machine-add" }), false, t))
      .child(this.renderFooterButton("keys", "mods/omarchy-chrome/keyboard.svg", "Keybindings", () => run("mod.open", { name: "omarchy-keys" }), false, t))
      .child(this.renderFooterButton("settings", "mods/omarchy-chrome/settings.svg", "Settings", () => run("mod.open", { name: "omarchy-settings" }), Boolean(updates().app.ready), t));
    bottom.child(footer);

    return v_flex()
      .id("rail-root")
      .size_full()
      .py(10)
      .items_center()
      .bg(t.chrome)
      .child(topNav)
      .child(div().flex_1())
      .child(bottom);
  }
}
