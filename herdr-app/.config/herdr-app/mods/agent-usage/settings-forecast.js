// One local schedule for all subscriptions. Edit a day and optionally apply it
// to others in the same save. Changes stay in this dialog until Save.
import { div } from "gpui-kit";
import { h_flex, v_flex, InputState } from "gpui-base";
import { shared, setShared } from "herdr";
import { DEFAULT_WEEK, SCHEDULE, readSchedule, validWeek } from "./forecast-schedule.js";
import { button, caption, input, section } from "./settings-ui.js";

const days = ["Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"];
const pad = n => String(n).padStart(2, "0");
const clock = n => pad(Math.floor(n / 60)) + ":" + pad(n % 60);
const current = () => readSchedule(shared) ?? DEFAULT_WEEK;

function minutes(text) {
  const match = /^(\d{1,2}):([0-5]\d)$/.exec(text.trim());
  return match ? Number(match[1]) * 60 + Number(match[2]) : NaN;
}

export default class ForecastSettings {
  edit(day, cx) {
    this.day = day;
    this.targets = new Set([day]);
    this.periods = [];
    this.error = "";
    this.initial = current();
    for (const range of this.initial[day]) this.add(...range);
    cx.notify();
  }

  add(start, end) {
    const field = n => {
      const state = InputState.new({ value: n == null ? "" : clock(n), placeholder: "HH:MM" });
      state.on("submit", (_e, cx) => this.save(cx));
      return state;
    };
    this.periods.push([field(start), field(end)]);
  }

  remove(index) {
    for (const field of this.periods.splice(index, 1)[0]) field.release();
    this.error = "";
  }

  cancel(cx) {
    while (this.periods.length) this.remove(0);
    this.day = null;
    cx.notify();
  }

  save(cx) {
    const ranges = this.periods.map(pair => pair.map(field => minutes(field.value()))).sort((a, b) => a[0] - b[0]);
    const week = current();
    const next = week.map((day, i) => this.targets.has(i) ? ranges : day);
    if (ranges.some(([a, b]) => !(a < b && b <= 1440))) {
      this.error = "Enter times like 09:00 and 17:30. End later the same day, by 24:00.";
    } else if (ranges.some(([start], i) => i && start < ranges[i - 1][1])) {
      this.error = "Time ranges cannot overlap.";
    } else if (!validWeek(next)) {
      this.error = "Keep at least one active period in the week.";
    } else if ([...this.targets].some(i => JSON.stringify(week[i]) !== JSON.stringify(this.initial[i]))) {
      this.error = "These hours changed elsewhere. Cancel and reopen the day to see them.";
    } else {
      setShared(SCHEDULE, JSON.stringify(next) === JSON.stringify(DEFAULT_WEEK) ? null : next);
      this.cancel(cx);
      return;
    }
    cx.notify();
  }

  render(t) {
    if (this.day != null) return this.editor(t);
    const week = current();
    const list = v_flex().gap(6).w_full();
    const reset = week === DEFAULT_WEEK ? null : button(t, "forecast-reset", "Restore defaults", () => setShared(SCHEDULE, null));
    list.child(section(t, "Active hours", "Weekly and monthly forecasts use these local hours for all agents. Usage during breaks still counts.", reset));
    for (const [i, day] of week.entries()) {
      const label = day.map(([a, b]) => clock(a) + "–" + clock(b)).join("   ·   ");
      list.child(h_flex().w_full().flex_none().items_center().gap(10).px(14).py(7).rounded(8).bg(t.surface)
        .child(div().w(92).flex_none().font_semibold().child(days[i]))
        .child(caption(t, label || "Off", label ? t.foreground : t.muted).flex_1().min_w(0))
        .child(button(t, "forecast-edit-" + i, "Edit", cx => this.edit(i, cx)).accessibility_label("Edit " + days[i])));
    }
    return list.child(caption(t, "Edit a day to add breaks or copy its hours to other days. Five-hour limits and recent surges use the clock.").pt(5));
  }

  editor(t) {
    const el = v_flex().gap(10).w_full()
      .child(section(t, days[this.day], "Use local time from 00:00 to 24:00. Add a period after each break. Remove all periods for a day off."));
    if (!this.periods.length) el.child(caption(t, "Off all day"));
    this.periods.forEach(([start, end], i) => {
      const field = (label, state) => h_flex().items_center().gap(8).child(caption(t, label)).child(div().w(85).child(input(t, state)));
      el.child(h_flex().flex_none().items_center().flex_wrap().gap(12).px(12).py(8).rounded(8).bg(t.surface)
        .child(field("From", start)).child(field("To", end))
        .child(button(t, "forecast-remove-" + i, "Remove period " + (i + 1), cx => { this.remove(i); cx.notify(); }, "x")));
    });
    el.child(h_flex().child(button(t, "forecast-add", "Add period", cx => {
      this.add();
      this.error = "";
      this.periods[this.periods.length - 1][0].focus();
      cx.notify();
    })));
    const copy = h_flex().flex_wrap().gap(6);
    days.forEach((name, i) => {
      if (i === this.day) return;
      const on = this.targets.has(i);
      copy.child(button(t, "forecast-copy-" + i, name.slice(0, 3), cx => {
        if (on) this.targets.delete(i);
        else this.targets.add(i);
        cx.notify();
      }, null, on).accessibility_label("Also apply to " + name + (on ? ", selected" : "")));
    });
    el.child(div().pt(6).font_semibold().child("Also apply to")).child(copy);
    if (this.error) el.child(caption(t, this.error, t.blocked));
    return el.child(h_flex().pt(6).gap(8)
      .child(button(t, "forecast-save", "Save", cx => this.save(cx), null, true))
      .child(button(t, "forecast-cancel", "Cancel", cx => this.cancel(cx))));
  }
}
