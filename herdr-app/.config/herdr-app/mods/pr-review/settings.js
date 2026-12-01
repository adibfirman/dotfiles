// Pure settings logic for the pr-review mod: defaults, steppers, channel parsing, and repair.
export const SETTINGS_FILE = "settings.json";

export const DEFAULTS = {
  channels: ["#review-pr"],
  look_back_days: 7,
  auto_fetch: false,
  fetch_minutes: 15,
  auto_check: false,
  check_minutes: 2,
  auto_review: false,
  max_reviews: 2,
  toasts: false,
  sound: false,
};

export const LOOK_BACK = [1, 3, 7, 14, 30];

export const LIMITS = {
  fetch_minutes: [5, 120],
  check_minutes: [1, 60],
  max_reviews: [1, 5],
};

// The theme colors that the herdr docs list. A mod reads only these.
export const DOCUMENTED_COLORS = [
  "popover",
  "foreground",
  "dim",
  "hover",
  "input",
  "background",
  "border",
  "muted",
  "raised",
  "accent",
  "accent_foreground",
  "blocked",
];

// The documented color for an error text and an invalid border.
export const ERROR_COLOR = "blocked";

export function flipValue(v) {
  return !v;
}

export function toggleEdit(key) {
  return (s) => ({ ...s, [key]: flipValue(s[key]) });
}

export function dialogView(bad, failed) {
  return { hint: Boolean(bad), error: Boolean(failed) };
}

const CHANNEL_RE = /^#\S+$/;

export function validChannels(list) {
  return Array.isArray(list) && list.length >= 1 && list.every((c) => typeof c === "string" && CHANNEL_RE.test(c));
}

export function parseChannels(text) {
  const list = String(text ?? "")
    .split(/[,\s]+/)
    .map((c) => c.trim())
    .filter(Boolean);
  return { ok: validChannels(list), channels: list };
}

export function channelsText(list) {
  return list.join(", ");
}

function clamp(value, [min, max]) {
  return Math.min(max, Math.max(min, value));
}

function nearestLookBack(value) {
  return LOOK_BACK.reduce((best, d) => (Math.abs(d - value) < Math.abs(best - value) ? d : best), LOOK_BACK[0]);
}

export function step(key, value, dir) {
  if (key === "look_back_days") {
    const i = LOOK_BACK.indexOf(nearestLookBack(value));
    return LOOK_BACK[Math.min(LOOK_BACK.length - 1, Math.max(0, i + dir))];
  }
  if (LIMITS[key]) return clamp(value + dir, LIMITS[key]);
  return value;
}

export function normalizeSettings(raw) {
  const out = { ...DEFAULTS, channels: [...DEFAULTS.channels] };
  if (!raw || typeof raw !== "object") return out;
  for (const key of Object.keys(DEFAULTS)) {
    if (!(key in raw)) continue;
    const v = raw[key];
    if (key === "channels") {
      if (validChannels(v)) out.channels = [...v];
    } else if (typeof v === typeof DEFAULTS[key] && (typeof v !== "number" || Number.isFinite(v))) {
      out[key] = v;
    }
  }
  for (const key of Object.keys(LIMITS)) out[key] = clamp(Math.round(out[key]), LIMITS[key]);
  out.look_back_days = nearestLookBack(out.look_back_days);
  return out;
}

export function settingsText(s) {
  return JSON.stringify(normalizeSettings(s), null, 2) + "\n";
}
