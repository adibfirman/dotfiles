// agent-notify: Herdr's toast, plus the same alert as a system notification.
//
// Based on the `toast` mod shipped with Herdr (herdr-app, Apache License 2.0).
// Changed in this dotfiles repo: init() also sends a toast that has a click
// action (Herdr's own agent alerts: "needs you", "finished") to the system,
// only while Herdr is not in front. Toasts without an action (for example
// "Copied") stay in the app. The in-app toast is unchanged.
// - macOS: Herdr Notify.app, built by `notifier/build.sh` in the app home. It
//   skips the banner while Herdr is the front app, because `window().active`
//   may read false in this toast overlay. A click brings Herdr to the front and
//   runs the same action with `herdr-app do`.
// - Linux: notify-send, behind the `window().active` check only (not tested).
//   A click runs the same action from this mod.
//
// Runs programs: which, herdr-notify (macOS), notify-send (Linux).

import { View, div, image } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { props, closeOverlay, run, theme, exec, home, window as appWindow } from "herdr";

const DOT = { error: "blocked", warning: "working", success: "done", info: "accent" };
const NOTIFIER = "/.local/share/herdr-notify/Herdr Notify.app/Contents/MacOS/herdr-notify";
const NTFY_SKIP_TITLES = new Set(["Forge done", "Forge notice"]);
const NTFY_SCRIPT = [
  'if [ -n "$SECRETS_PROFILE" ] && [ -f "$HOME/.zshrc_secrets_$SECRETS_PROFILE" ]; then',
  '  . "$HOME/.zshrc_secrets_$SECRETS_PROFILE"',
  'elif [ -f "$HOME/.zshrc_secrets" ]; then',
  '  . "$HOME/.zshrc_secrets"',
  'fi',
  '[ -n "$NTFY_URL" ] && [ -n "$NTFY_TOPIC" ] || exit 0',
  'payload="{\\"topic\\":\\"$NTFY_TOPIC\\",$1"',
  'if [ -n "$NTFY_TOKEN" ]; then',
  '  exec curl -fsS --max-time 5 -H "Content-Type: application/json" -H "Authorization: Bearer $NTFY_TOKEN" -d "$payload" "${NTFY_URL%/}/"',
  'else',
  '  exec curl -fsS --max-time 5 -H "Content-Type: application/json" -d "$payload" "${NTFY_URL%/}/"',
  'fi',
].join("\n");

// Herdr Notify runs herdr-app in a new process with a short PATH, so it needs
// the full path to herdr-app.
async function herdrApp() {
  const r = await exec("/usr/bin/which", ["herdr-app"]);
  return r.code === 0 ? r.stdout.trim() : null;
}

async function toMac(title, body, a) {
  const cli = await herdrApp();
  if (!cli) return false;
  const r = await exec(home() + NOTIFIER, [
    "post", `herdr:${a.args?.terminal ?? title}`, title, body, cli, a.name, JSON.stringify(a.args ?? {}),
  ], { timeout: 10000 });
  return (r.stdout ?? "").includes("skipped:");
}

// notify-send --wait returns when the notification closes, and prints
// "default" when it was clicked. exec waits at most 10 minutes.
async function toLinux(title, body, a) {
  const r = await exec("notify-send", [
    "--app-name=Herdr", "--action=default=Open", "--wait", "--", title, body,
  ], { timeout: 600000 });
  if (r.stdout.trim() === "default") run(a.name, a.args ?? {});
}

function shouldSendNtfy(p) {
  return !NTFY_SKIP_TITLES.has(p.title ?? "");
}

async function toNtfy(title, body, level) {
  const priority = level === "error" ? 4 : 3;
  const rest = JSON.stringify({ title, message: body, priority }).slice(1);
  await exec("/bin/sh", ["-c", NTFY_SCRIPT, "_", rest], { timeout: 8000 });
}

async function toSystem(p) {
  const a = p.action;
  if (!a?.name) return;
  const w = appWindow();
  if (w.active) return; // Herdr is in front: the in-app toast is enough
  const title = p.title || "Herdr";
  const body = p.body || title;
  const sendNtfy = shouldSendNtfy(p);
  if (w.platform === "macos") {
    let skipped = false;
    try {
      skipped = await toMac(title, body, a);
    } catch (_) {
    }
    if (!skipped && sendNtfy) {
      await toNtfy(title, body, p.level).catch(() => {});
    }
  } else if (w.platform === "linux") {
    const tasks = [toLinux(title, body, a)];
    if (sendNtfy) tasks.push(toNtfy(title, body, p.level));
    await Promise.allSettled(tasks);
  }
}

export default class AgentNotify extends View {
  init(_props, cx) {
    const p = props() ?? {};
    cx.spawn(async (_cx) => {
      try {
        await toSystem(p);
      } catch (_) {
        // The notifier is missing or failed: the in-app toast still shows.
      }
    });
  }

  render(cx) {
    const t = theme();
    const p = props() ?? {};
    const login = /^([a-z0-9][a-z0-9_.-]{0,31}) needs login; run hc machine login \1$/.exec(p.body ?? "");
    const command = login ? `hc machine login ${login[1]}` : null;
    return h_flex()
      .id("toast")
      .size_full()
      .px(18)
      .gap(12)
      .items_center()
      .bg(t.popover)
      .cursor_pointer()
      .hover((s) => s.bg(t.hover))
      .on_click(() => {
        if (p.action?.name) run(p.action.name, p.action.args ?? {});
        closeOverlay(p.overlay);
      })
      .child(p.icon ? image(p.icon).w(18).h(18).flex_none() : div().size(8).rounded(4).flex_none().bg(t[DOT[p.level] ?? "accent"]))
      .child(
        v_flex()
          .flex_1()
          .overflow_hidden()
          .child(div().truncate().font_semibold().text_size(13).text_color(t.foreground).child(login ? `${login[1]} needs a login: run` : p.title ?? ""))
          .when(!login && Boolean(p.body), (el) => el.child(div().truncate().text_size(12).text_color(t.muted).child(p.body ?? "")))
          .when(Boolean(login), (el) => el.child(h_flex().gap(8).items_center()
            .child(div().flex_1().min_w(0).truncate().tooltip(command).text_size(12).text_color(t.muted).child(command))
            .child(div().id("toast-login-copy").flex_none().px(6).py(3).rounded(4).bg(t.raised)
              .text_size(12).text_color(t.foreground).cursor_pointer().hover(s => s.bg(t.hover))
              .on_click((_e, cx) => { cx.stop_propagation(); cx.write_to_clipboard(command); this.copied = true; cx.notify(); })
              .child(this.copied ? "Copied" : "Copy")))),
      );
  }
}
