import { View, div } from "gpui-kit";
import { v_flex, h_flex, InputState, Input } from "gpui-base";
import { theme, props, closeOverlay } from "herdr";
import { ERROR_COLOR, channelsText, dialogView, parseChannels, step, toggleEdit } from "./settings.js";
import { currentSettings, saveSettings } from "./io.js";

// row, stepper and toggle are copied from omarchy-settings/controls.js: a mod does not import from another mod folder.

// One setting: what it is on the left, the control on the right.
function row(t, title, about, control) {
  return h_flex()
    .w_full()
    .gap(16)
    .py(12)
    .items_center()
    .border_b(1)
    .border_color(t.border)
    .child(
      v_flex()
        .flex_1()
        .min_w(0)
        .gap(3)
        .child(div().text_size(14).text_color(t.foreground).child(title))
        .when(Boolean(about), (el) => el.child(div().text_size(12.5).line_height("18px").text_color(t.dim).child(about))),
    )
    .child(div().flex_none().child(control));
}

// − value +
function stepper(t, id, value, onMinus, onPlus) {
  const b = (k, label, f) =>
    div()
      .id(`${id}-${k}`)
      .w(28)
      .h(28)
      .flex()
      .items_center()
      .justify_center()
      .cursor_pointer()
      .text_size(15)
      .text_color(t.muted)
      .hover((s) => s.bg(t.hover).text_color(t.foreground))
      .on_click(f)
      .child(label);
  return h_flex()
    .items_center()
    .rounded(0)
    .border_1()
    .border_color(t.border)
    .bg(t.raised)
    .overflow_hidden()
    .child(b("minus", "−", onMinus))
    .child(div().w(54).text_size(13).text_color(t.foreground).flex().justify_center().child(value))
    .child(b("plus", "+", onPlus));
}

function toggle(t, id, on, onClick) {
  return div()
    .id(id)
    .w(36)
    .h(20)
    .rounded(0)
    .p(2)
    .cursor_pointer()
    .bg(on ? t.accent : t.hover)
    .flex()
    .when(on, (el) => el.justify_end())
    .on_click(onClick)
    .child(div().w(16).h(16).rounded(0).bg(on ? t.accent_foreground : t.muted));
}

const TOGGLES = [
  ["auto_fetch", "Auto Slack fetch", "Fetch new review requests from Slack on a timer."],
  ["auto_check", "Auto GitHub check", "Check the PRs on the board for new commits and comments on a timer."],
  ["auto_review", "Auto review", "Start a review for each new PR on its own."],
];

const STEPPERS = [
  ["fetch_minutes", "Fetch every (min)"],
  ["check_minutes", "Check every (min)"],
  ["max_reviews", "Max reviews at once"],
  ["look_back_days", "Look back (days)"],
];

const TAIL_TOGGLES = [
  ["toasts", "Toasts", "Show a toast when a review ends or a PR needs you."],
  ["sound", "Sound", "Play a sound with each toast."],
];

const CHANNELS_HINT = "each channel starts with # and has no spaces";

export class SettingsView extends View {
  init(_props, cx) {
    this.channelsBad = false;
    this.error = null;
    this.channelsIn = InputState.new({ placeholder: "#review-pr, #other" });
    this.channelsIn.set_value(channelsText(currentSettings().channels));
    this.channelsIn.on("change", (_e, cx) => {
      const { ok, channels } = parseChannels(this.channelsIn.value());
      this.channelsBad = !ok;
      if (ok) this.save((s) => ({ ...s, channels }), cx);
      cx.notify();
    });
  }

  // Each click saves at once. There is no Save button.
  save(edit, cx) {
    saveSettings(edit)
      .then(() => {
        this.error = null;
        cx.notify();
      })
      .catch((err) => {
        this.error = String(err?.message ?? err);
        cx.notify();
      });
  }

  flip(key, cx) {
    this.save(toggleEdit(key), cx);
  }

  move(key, dir, cx) {
    this.save((s) => ({ ...s, [key]: step(key, s[key], dir) }), cx);
  }

  toggleRow(t, s, [key, title, about]) {
    return row(t, title, about, toggle(t, `prs-${key}`, Boolean(s[key]), (_e, cx) => this.flip(key, cx)));
  }

  stepperRow(t, s, [key, title]) {
    return row(
      t,
      title,
      null,
      stepper(
        t,
        `prs-${key}`,
        String(s[key]),
        (_e, cx) => this.move(key, -1, cx),
        (_e, cx) => this.move(key, 1, cx),
      ),
    );
  }

  render() {
    const t = theme();
    const s = currentSettings();
    const view = dialogView(this.channelsBad, Boolean(this.error));
    return v_flex()
      .id("pr-review-settings")
      .w_full()
      .min_h(0)
      .p(18)
      .bg(t.popover)
      .text_color(t.foreground)
      .child(
        h_flex()
          .items_center()
          .child(div().flex_1().text_size(15).font_semibold().child("Review PR settings"))
          .child(
            div()
              .id("prs-close")
              .px(6)
              .py(2)
              .rounded(0)
              .text_size(11)
              .text_color(t.dim)
              .cursor_pointer()
              .hover((s2) => s2.bg(t.hover).text_color(t.foreground))
              .on_click(() => closeOverlay(props().overlay))
              .child("Close"),
          ),
      )
      .children(TOGGLES.map((def) => this.toggleRow(t, s, def)))
      .children(STEPPERS.map((def) => this.stepperRow(t, s, def)))
      .child(
        row(
          t,
          "Slack channels",
          "Separate channels with a comma.",
          Input.new(this.channelsIn)
            .w(240)
            .h(30)
            .px(10)
            .items_center()
            .rounded(0)
            .border_1()
            .border_color(this.channelsBad ? t[ERROR_COLOR] : t.input)
            .bg(t.background)
            .text_size(13)
            .text_color(t.foreground),
        ),
      )
      .when(view.hint, (el) => el.child(div().pt(6).text_size(12).text_color(t[ERROR_COLOR]).child(CHANNELS_HINT)))
      .children(TAIL_TOGGLES.map((def) => this.toggleRow(t, s, def)))
      .when(view.error, (el) => el.child(div().pt(8).text_size(12).text_color(t[ERROR_COLOR]).child(this.error)));
  }
}
