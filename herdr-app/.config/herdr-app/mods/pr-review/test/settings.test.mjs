import test from "node:test";
import assert from "node:assert/strict";
import {
  DEFAULTS,
  SETTINGS_FILE,
  channelsText,
  normalizeSettings,
  parseChannels,
  settingsText,
  step,
} from "../settings.js";

test("R44: the settings file name is settings.json", () => {
  assert.equal(SETTINGS_FILE, "settings.json");
});

test("R45: no settings gives the defaults", () => {
  const s = normalizeSettings(null);
  assert.deepEqual(s, DEFAULTS);
  assert.notEqual(s, DEFAULTS);
  assert.notEqual(s.channels, DEFAULTS.channels);
  assert.equal(JSON.parse(settingsText(null)).fetch_minutes, 15);
});

test("R46: fetch_minutes stays between 5 and 120", () => {
  assert.equal(step("fetch_minutes", 5, -1), 5);
  assert.equal(step("fetch_minutes", 120, 1), 120);
  assert.equal(step("fetch_minutes", 15, 1), 16);
});

test("R47: check_minutes stays between 1 and 60", () => {
  assert.equal(step("check_minutes", 1, -1), 1);
  assert.equal(step("check_minutes", 60, 1), 60);
});

test("R48: max_reviews stays between 1 and 5", () => {
  assert.equal(step("max_reviews", 1, -1), 1);
  assert.equal(step("max_reviews", 5, 1), 5);
});

test("R49: look_back_days only gives 1, 3, 7, 14 and 30", () => {
  assert.equal(step("look_back_days", 7, 1), 14);
  assert.equal(step("look_back_days", 30, 1), 30);
  assert.equal(step("look_back_days", 1, -1), 1);
  assert.equal(step("look_back_days", 7, -1), 3);
});

test("R50: a channel list needs one or more channels that start with # and have no spaces", () => {
  assert.equal(parseChannels("#a, #b").ok, true);
  assert.deepEqual(parseChannels("#a, #b").channels, ["#a", "#b"]);
  assert.equal(parseChannels("").ok, false);
  assert.equal(parseChannels("a").ok, false);
  assert.equal(parseChannels("#a b c").ok, false);
  assert.equal(channelsText(["#a", "#b"]), "#a, #b");
});

test("normalizeSettings repairs bad values", () => {
  const s = normalizeSettings({ fetch_minutes: 500, look_back_days: 6, channels: ["x"], toasts: "yes", sound: true });
  assert.equal(s.fetch_minutes, 120);
  assert.equal(s.look_back_days, 7);
  assert.deepEqual(s.channels, ["#review-pr"]);
  assert.equal(s.toasts, false);
  assert.equal(s.sound, true);
});
