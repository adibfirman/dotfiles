// Edits to keys.json: which binding wins, what a new key would take over, and undo.

// The more specific section wins, as Herdr does it.
const order = (layout) => ["terminal", `layout:${layout}`, "global"];
// Bound to this, a key goes to the program in the terminal: Herdr's way to switch a key off. Updates
// add back keys that are missing, so an unwanted key is switched off and not deleted.
export const OFF = "terminal";

const MODS = ["ctrl", "alt", "shift", "super"];
// Programs in a terminal live on these.
const PROGRAM = new Set("acdeklruwz[".split("").map((k) => `ctrl-${k}`));
const RESERVED = "ctrl-alt-shift-escape"; // Herdr's own way out; nothing can rebind it.

// A key event as keys.json writes it, or null while only modifiers are down.
export function chord(event, platform) {
  const key = event.key?.toLowerCase();
  if (!key || ["control", "ctrl", "alt", "shift", "super", "meta", "platform", "cmd", "function", "fn"].includes(key)) return null;
  const m = event.modifiers ?? {};
  const on = { ctrl: m.control ?? m.ctrl, alt: m.alt, shift: m.shift, super: m.platform ?? m.cmd ?? m.super };
  return [...MODS.filter((k) => on[k]).map((k) => (k === "super" && platform === "macos" ? "cmd" : k)), key].join("-");
}

// "shift-ctrl-T" and "ctrl-shift-t" are one key.
export function normal(keys) {
  const parts = keys.endsWith("--") ? [...keys.slice(0, -2).split("-"), "-"] : keys === "-" ? ["-"] : keys.split("-");
  const key = parts.pop().toLowerCase();
  const mods = parts.map((p) => (p === "cmd" ? "super" : p === "control" ? "ctrl" : p.toLowerCase()));
  return [...MODS.filter((m) => mods.includes(m)), key].join("-");
}

// Why a key can't be used, or null.
export function refuse(keys) {
  const k = normal(keys);
  if (k === RESERVED) return "Herdr keeps this key for its reset.";
  if (!/^(ctrl|alt|super)-/.test(k) && !/^(shift-)?f\d+$/.test(k)) return "Add Ctrl, Alt or Super, or use a function key. Alone, this key types.";
  return null;
}

const spelled = (section, keys) => Object.keys(section ?? {}).find((k) => normal(k) === normal(keys));

// What the key does now while `layout` shows: { section, keys, action }, or null when it is free.
export function holder(file, layout, keys) {
  for (const section of order(layout)) {
    const own = spelled(file[section], keys);
    if (own) return file[section][own] === OFF ? null : { section, keys: own, action: file[section][own] };
  }
  return null;
}

// What to know before using this key for something else: lines of text, none when it is free.
export function warnings(file, layout, keys, label) {
  const k = normal(keys), out = [];
  const held = holder(file, layout, keys);
  if (held) out.push(`Now: ${label(held.action)}. That will stop using this key.`);
  if (PROGRAM.has(k)) out.push("Terminal programs use this key. They will no longer get it.");
  if (k.startsWith("super-")) out.push("Your desktop may take Super keys before Herdr sees them.");
  return out;
}

// Puts `action` on `keys`, moving it off `from` when given. Returns the new file.
export function bind(file, layout, section, action, keys, from = null) {
  const next = copy(file);
  const write = (name) => {
    next[name] ??= {};
    next[name][spelled(next[name], keys) ?? keys] = action;
  };
  if (from) next[section][from] = OFF;
  write(section);
  // A section that wins over this one would keep the key for itself.
  const sections = order(layout), at = sections.indexOf(section);
  for (const name of sections.slice(0, Math.max(at, 0))) if (spelled(next[name], keys)) write(name);
  return next;
}

export function unbind(file, section, keys) {
  const next = copy(file);
  next[section][keys] = OFF;
  return next;
}

// The keys two versions of the file differ in, as [section, key, before]; before is null for a new key.
export function changes(before, after) {
  const out = [];
  for (const section of new Set([...Object.keys(before), ...Object.keys(after)]))
    for (const key of new Set([...Object.keys(before[section] ?? {}), ...Object.keys(after[section] ?? {})])) {
      const a = before[section]?.[key] ?? null;
      if (JSON.stringify(a) !== JSON.stringify(after[section]?.[key] ?? null)) out.push([section, key, a]);
    }
  return out;
}

export function revert(file, list) {
  const next = copy(file);
  for (const [section, key, before] of list) {
    next[section] ??= {};
    if (before === null) delete next[section][key];
    else next[section][key] = before;
  }
  return next;
}

// Herdr runs a bound key before this mod sees it, so pressing a taken one would close a tab, say.
// While a key is being changed, this section sends every bound key here instead. It works only
// while the Keybindings dialog has the keyboard, so one left behind by a crash does no harm.
export const GUARD = "mod:omarchy-keys";

export function guarded(file) {
  const next = unguarded(file), all = {};
  for (const section of Object.values(next)) for (const keys of Object.keys(section)) all[keys] = `omarchy-keys.press:${keys}`;
  return { ...next, [GUARD]: all };
}

export function unguarded(file) {
  const next = copy(file);
  delete next[GUARD];
  return next;
}

function copy(value) {
  return JSON.parse(JSON.stringify(value));
}
