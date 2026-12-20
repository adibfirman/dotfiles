// Embedded in Power Tools Settings. A standalone Agent Usage installation
// wraps these same controls in its own dialog. Neither starts a collector.
import { div } from "gpui-kit";
import { h_flex, v_flex } from "gpui-base";
import { closeOverlay, settings, theme } from "herdr";
import { button, segmented } from "./settings-ui.js";
import { subscriptionSettings } from "./settings-subscriptions.js";
import { collectionSettings } from "./settings-collection.js";
import ForecastSettings from "./settings-forecast.js";
import ModelSettings from "./settings-models.js";
import { usesOtherRules } from "./usage-agents.js";

const tabs = [["subscriptions", "Subscriptions"], ["collection", "Collection"], ["models", "Models"], ["forecast", "Forecast"]];

export default class UsageSettings {
  init(p, cx, handle = null) {
    this.overlay = p.overlay;
    this.tab = tabs.some(([id]) => id === p.tab) ? p.tab : "subscriptions";
    this.setup = ["claude", "pi", "devcontainers"].includes(p.setup) ? p.setup : null;
    this.guide = this.tab === "subscriptions" && p.setup === "statusline";
    this.handle = handle ?? cx.focus_handle();
    if (!handle) this.handle.focus();
    this.models = new ModelSettings();
    this.models.init();
    if (this.tab === "models" && usesOtherRules(p.agent) && typeof p.model === "string" && p.model) {
      this.models.openModel(p.agent, p.model, cx);
    }
  }

  select(tab, cx) {
    this.tab = tab;
    this.guide = false;
    this.setup = null;
    this.linking = null;
    this.handle.focus();
    cx.notify();
  }

  back(cx) {
    if (this.tab === "forecast" && this.forecast?.day != null) this.forecast.cancel(cx);
    else if (this.guide) this.guide = false;
    else if (this.linking) this.linking = null;
    else if (this.setup) this.setup = null;
    else return false;
    this.handle.focus();
    cx.notify();
    return true;
  }

  pageId() {
    if (this.tab === "forecast" && this.forecast?.day != null) return "forecast-edit";
    return this.linking ? "link" : this.guide ? "statusline" : this.setup || this.tab;
  }

  tabs(t) {
    return segmented(t, "usage-tab", tabs, this.tab, (id, cx) => this.select(id, cx));
  }

  content(t, cx) {
    if (this.tab === "forecast") {
      if (this.helpers?.forecast === false) return div().child("Update Agent Usage to customize forecast hours.");
      this.forecast ??= new ForecastSettings();
      return this.forecast.render(t);
    }
    return this.tab === "models" ? this.models.render(t)
      : this.tab === "collection" ? collectionSettings(t, this.setup, this.helpers?.simple !== false) : subscriptionSettings(this, t, cx);
  }

  render(cx) {
    const t = theme();
    const height = (globalThis.window?.viewport_size?.().height ?? 900) / (settings()?.zoom || 1);
    const close = () => closeOverlay(this.overlay);
    return v_flex().id("usage-settings").w_full().h(Math.min(806, Math.max(1, height * 0.85 - 2))).min_h(0)
      .bg(t.popover).text_color(t.foreground).text_size(13).track_focus(this.handle).tab_index(0).tab_stop(false)
      .on_key_down((e, cx) => {
        if (e.key !== "escape") return;
        cx.stop_propagation();
        if (!this.back(cx)) close();
      })
      .child(h_flex().flex_none().px(22).pt(16).pb(14).gap(12).items_center().flex_wrap()
        .child(div().flex_1().min_w(165).text_size(19).font_semibold().child("Agent Usage Settings"))
        .child(this.tabs(t))
        .child(button(t, "close-usage-settings", "Close settings", close, "x")))
      .child(div().id("usage-tab-body-" + this.pageId()).flex_1().min_h(0).overflow_y_scrollbar()
        .child(v_flex().px(22).pt(4).pb(24).child(this.content(t, cx))));
  }
}
