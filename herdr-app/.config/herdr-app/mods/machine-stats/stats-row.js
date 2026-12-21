// The vitals row: CPU, GPU, RAM and disk, each an icon and its figure over a thin load bar.
// Power and temperature go on the machine's header line (statsSide). A click on the row opens
// the detail card.
// Drawn by machine-stats' own panel and by spaces-sidebar under each machine header:
//   const s = currentStats(shared(STATS_KEY), machine);
//   header.child(statsSide(s, theme(), { mod: MOD }));   // null without power and temperature
//   if (s) items.push(statsRow(s, theme(), { id: machine ?? "local", machine, mod: MOD }));
// `mod` is the folder the icons are read from (stat-*.svg, the same files in both mods).
// The same file is in machine-stats and spaces-sidebar (a mod imports from its own folder only,
// docs/check-shared.py): change both copies together.
import { div, svg } from "gpui-kit";
import { v_flex, h_flex, Popover } from "gpui-base";
import * as alias from "./alias.js";

/** The shared-state key the collector publishes under: { machines: { [name, or "" here]: stats } }. */
export const STATS_KEY = "machine-stats";

// The collector stamps each machine's figures with `at` when it publishes, and publishes again at
// least every HEARTBEAT_MS while it reads. Shared state outlives the collector (it is saved with
// Herdr's state), so figures older than STALE_MS are an old sample, not current ones: after the
// collector was removed, or from before Herdr restarted.
export const HEARTBEAT_MS = 60 * 1000;
export const STALE_MS = 3 * HEARTBEAT_MS;

/** One machine's published figures, or null when there are none or they are stale. */
export function currentStats(value, machine, now = Date.now()) {
  const s = value?.machines?.[machine ?? ""];
  return s && typeof s.at === "number" && now - s.at < STALE_MS ? s : null;
}

// The machine header's type size.
const SIZE = 11;
const SIZE_COMPACT = 10;
// With four columns the row is two pairs, CPU with GPU and RAM with the disk, and the second
// goes under the first once both no longer fit side by side: a pair is never narrower than
// this, room for two columns of two digits. In the Spaces sidebar that is under about 218 px (seen: one line at 222, two at 214).
const PAIR_W = 88;
const PAIR_W_COMPACT = 80;
const GAP = 8;

const pct = (v) => (v == null ? "–" : `${Math.round(v)}%`);
const int = (v) => Math.round(v);

// Where a figure turns to the first and the second high color: a load from 70% and 85%, a
// disk's fill from 85% and 95% (a disk three quarters full is no news).
const LOAD = [70, 85];
const FULL = [85, 95];

// A high figure's color, or null below the first mark: magenta, then bright magenta. Not yellow
// and red, which the sidebar uses for Working and Needs you. Theme colors, so light and dark
// both read. By the figure as drawn (rounded), so "70%" is never in the under-70 color.
function high(v, t, [first, second] = LOAD) {
  if (v == null) return null;
  const n = Math.round(v);
  return n >= second ? t.ansi13 : n >= first ? t.ansi5 : null;
}

// A figure is plain ink until it is high: the color is the bar's, blue for a load and neutral
// for a disk, and both take the high color together. A failed read's last figures are dim.
const kinds = (t) => ({ load: { marks: LOAD, fill: t.ansi4 }, disk: { marks: FULL, fill: t.muted } });
function inks(v, t, kind, failed) {
  const k = kinds(t)[kind];
  const hot = high(v, t, k.marks);
  return failed ? { text: t.dim, fill: t.dim } : { text: hot ?? t.foreground, fill: hot ?? k.fill };
}

const PRESSURE_LEVELS = { normal: "Normal", warn: "Warn", critical: "Critical" };
function pressureInks(v, level, t, failed) {
  if (failed) return { text: t.dim, fill: t.dim };
  if (level === "critical") return { text: t.ansi13, fill: t.ansi13 };
  if (level === "warn") return { text: t.ansi5, fill: t.ansi5 };
  if (level === "normal") return { text: t.foreground, fill: t.ansi4 };
  return inks(v, t, "load", false);
}

const icon = (mod, name) => svg(`mods/${mod}/stat-${name}.svg`).flex_none();

// A load bar: a thin track on `border`, filled by the figure.
function bar(v, fill, t, h) {
  const n = v == null ? 0 : Math.round(Math.min(100, Math.max(0, v)));
  return div().flex_none().w_full().h(h).rounded(h / 2).bg(t.border).overflow_hidden()
    .when(n > 0, el => el.child(div().h_full().w(`${n}%`).rounded(h / 2).bg(fill)));
}

// One column of the row: the icon and its figure, over the bar. The icon's name is its tooltip.
function col(name, tip, v, kind, t, { id, mod, failed, size, ink: customInk }) {
  const ink = customInk ?? inks(v, t, kind, failed);
  return v_flex().id(`stats-${id}-${name}`).flex_1().min_w(0).gap(3).tooltip(tip)
    .child(h_flex().gap(4).items_center()
      .child(icon(mod, name).size(size + 1).text_color(failed ? t.dim : t.muted))
      .child(div().min_w(0).truncate().font_semibold().text_color(ink.text).child(pct(v))))
    .child(bar(v, ink.fill, t, 2));
}

// The detail card, in the sidebar's own face, with every figure and path in the mono one.
// Load bars and per-core bars take the row's colors. It is kept calm: one pattern a line (what
// it is, then its figure flush right), full ink for a section's name, its percentage and a
// disk's path only, and a hairline between sections.
const MONO = "Geist Mono";
const CARD_W = 380;
// Per-core bars: each core a small box, filled from the bottom by its load, so an idle core is
// still a visible empty box.
const CORE_W = 5;
const CORE_H = 14;
// The cores' label ("P-cores") and a disk's percentage ("100%") each keep one width, so the
// boxes of two clusters start together and the percentages end together.
const CORE_LABEL_W = 44;
const PCT_W = 32;
// A disk's free space and its size, each in a column: room for "1.72 TB" and "52.3 GB".
const SIZE_W = 54;
// A load bar's height on the card, and a disk's, one of several; the row's is 2.
const BAR_H = 4;
const DISK_BAR_H = 3;
const OS = { mac: "macOS", linux: "Linux", windows: "Windows" };

const GiB = 2 ** 30;
const gb = (b) => { const g = b / GiB; return g >= 100 ? `${Math.round(g)}` : g.toFixed(1); };
const clock = (mhz) => (mhz >= 1000 ? `${(mhz / 1000).toFixed(2)} GHz` : `${Math.round(mhz)} MHz`);
function upFor(sec) {
  const h = Math.floor(sec / 3600);
  if (h < 1) return "up <1h";
  const d = Math.floor(h / 24);
  return d ? `up ${d}d ${h % 24}h` : `up ${h}h`;
}

// A word in the sidebar's face; a figure or a path in the mono one.
const span = (text, color) => div().flex_none().text_color(color).child(text);
const mono = (text, color) => span(text, color).font_family(MONO);
// Two ends of one line: what is on the left, and what is flush right.
const ends = (left, right) => h_flex().gap(8).items_center().whitespace_nowrap()
  .child(h_flex().flex_1().min_w(0).gap(6).items_center().children([left].flat().filter(Boolean)))
  .children([right].flat().filter(Boolean));

const coreBars = (loads, t, failed) => h_flex().flex_wrap().gap(2).children(loads.map(v => {
  const h = Math.round((Math.min(100, Math.max(0, v ?? 0)) / 100) * CORE_H);
  return v_flex().flex_none().w(CORE_W).h(CORE_H).justify_end().rounded(1).bg(t.border)
    .when(h > 0, el => el.child(div().w_full().h(h).rounded(1).bg(inks(v, t, "load", failed).fill)));
}));

// "Intel(R) Core(TM) i7-10700 CPU @ 2.90GHz" -> "Intel Core i7-10700": the marks, "CPU" and the
// base clock (the card shows the clock now) take room the name needs.
const cpuLabel = (n) => n.replace(/\((R|TM|C)\)/gi, "").replace(/@.*$/, "").replace(/\s+\d+-Core Processor\s*$/i, "")
  .replace(/\b(CPU|Processor)\b/gi, "").replace(/\s+/g, " ").trim() || n;

// Sizes in GB, in TB from 1000 GB on (a 2 TB disk reads 1.79 TB, not 1834 GB): the unit and
// the figure's form are the total's, so both figures of a pair read in the same unit.
function sized(total) {
  const tb = total >= 1000 * GiB;
  return { unit: tb ? "TB" : "GB", f: (b) => (tb ? (b / 2 ** 40).toFixed(2) : gb(b)) };
}
// "18.2 / 63.9 GB"
const usedOf = (used, total) => { const { unit, f } = sized(total); return `${f(used)} / ${f(total)} ${unit}`; };
// "45.7 GB": a part of `total`, in the total's unit.
const sizeOf = (b, total = b) => { const { unit, f } = sized(total); return `${f(b)} ${unit}`; };

// A section's first line: its icon and name, what it is (a chip's name, a size) and, flush
// right, its figure.
function heading(mod, name, label, t, { detail, value, ink } = {}) {
  return h_flex().gap(6).items_center().whitespace_nowrap()
    .child(icon(mod, name).size(13).text_color(t.muted))
    .child(span(label, t.foreground).font_semibold())
    .child(h_flex().flex_1().min_w(0).gap(5).items_center().children([detail].flat().filter(Boolean)))
    .when(value != null, el => el.child(mono(value, ink ?? t.foreground).font_semibold()));
}
const section = (...lines) => v_flex().gap(7).children(lines.filter(Boolean));
const words = (text, color) => div().min_w(0).truncate().text_color(color).child(text);

// While names are hidden, no name a disk's mount path or label holds is drawn: any part of a
// path can be an account's, a client's or a project's ("/home/alice/Storage/blue",
// "/mnt/client-name", "/Volumes/Alice Backup"). What stays is what names no one: "/", a Windows
// drive's letter, and a first folder every Unix has (STANDARD: "/mnt", "/media", "/home"...).
// A home folder with its account is "~", a removable disk's account goes
// ("/media/<account>/<label>", "/run/media/<account>/<label>"), and every other part of the
// path, like a label, is a made-up name from alias.js ("~/Archive/Clients", "/mnt/Prototypes").
const STANDARD = new Set([
  "bin", "boot", "dev", "etc", "home", "lib", "lib32", "lib64", "libx32", "media", "mnt", "opt", "proc",
  "root", "run", "sbin", "srv", "sys", "tmp", "usr", "var", "Users", "Volumes",
]);

/**
 * One card's made-up names: a name gets the same one wherever it comes on the card, and two
 * different names never get the same one (as the sidebar's folders: alias.js, `folder()`), so
 * "/mnt/a" and "/mnt/b" don't read alike. Given in the order asked: the same disks, the same names.
 */
export function madeUp() {
  const made = new Map(), taken = new Set();
  return (name) => {
    if (!made.has(name)) {
      // alias.js gives a name of spaces no name at all, and can give a name itself ("Hardware" is
      // one of its folders, in any case): neither is drawn. The next free one instead.
      const real = name.trim().toLowerCase(), avoid = new Set(taken);
      let n = alias.folder(real ? name : `blank ${name.length}`, avoid);
      while (n.toLowerCase() === real) {
        avoid.add(n);
        n = alias.folder(name, avoid);
      }
      taken.add(n);
      made.set(name, n);
    }
    return made.get(name);
  };
}

/** A disk's mount as drawn: itself, or while names are hidden with every name in it made up. */
export function mountShown(mount, namesHidden, fake = madeUp()) {
  if (!namesHidden || /^[A-Za-z]:$/.test(mount)) return mount;
  // Not a path and not a drive letter: nothing of it is known to be no one's name.
  if (!mount.startsWith("/")) return fake(mount);
  let parts = mount.split("/").filter(Boolean), head = "";
  if ((parts[0] === "home" || parts[0] === "Users") && parts.length > 1) { head = "~"; parts = parts.slice(2); }
  else if (parts[0] === "media") { head = "/media"; parts = parts.slice(parts.length > 2 ? 2 : 1); }
  else if (parts[0] === "run" && parts[1] === "media") { head = "/run/media"; parts = parts.slice(parts.length > 3 ? 3 : 2); }
  else if (STANDARD.has(parts[0])) { head = `/${parts[0]}`; parts = parts.slice(1); }
  return [head, ...parts.map(fake)].join("/") || "/";
}

/** A disk's label as drawn: itself, or a made-up name while names are hidden. */
export const labelShown = (label, namesHidden, fake = madeUp()) => (label && namesHidden ? fake(label) : label);

function card(s, t, { title, local, mod, namesHidden }) {
  const m = s.more ?? {};
  // A failed read keeps the last figures, dimmed.
  const failed = Boolean(s.error);
  const ink = failed ? t.dim : t.foreground;
  const soft = failed ? t.dim : t.muted;
  const load = (v) => inks(v, t, "load", failed);
  const full = (v) => inks(v, t, "disk", failed);
  // Every line under a section's first is one of these: what it is, and its figure flush right.
  const pair = (label, value) => ends(span(label, t.muted), mono(value, soft));

  const head = h_flex().gap(6).items_center().whitespace_nowrap()
    .child(svg(`mods/omarchy-chrome/${local ? "monitor" : "server"}.svg`).size(13).flex_none().text_color(t.muted))
    .child(div().flex_1().min_w(0).truncate().font_semibold().text_color(t.foreground).child(title))
    .child(span([OS[s.os] ?? s.os ?? "?", m.uptime != null && upFor(m.uptime)].filter(Boolean).join(" · "), t.dim));
  const rule = () => div().flex_none().w_full().h(1).bg(t.border);

  // "P-cores ▮▮▮▮▮▮  1.48 GHz": the boxes wrap under each other when a machine has many.
  const cores = (label, loads, mhz) => ends(
    [span(label, t.muted).w(CORE_LABEL_W), div().flex_1().min_w(0).child(coreBars(loads, t, failed))],
    mhz != null && mono(clock(mhz), soft));
  const cpu = section(
    heading(mod, "cpu", "CPU", t, { detail: m.cpuName && words(cpuLabel(m.cpuName), t.muted), value: pct(s.cpu), ink: load(s.cpu).text }),
    bar(s.cpu, load(s.cpu).fill, t, BAR_H),
    ...(m.clusters ?? []).map(k => cores(`${k.label}-cores`, k.cores, k.mhz)),
    m.cores?.length > 0 && cores("Cores", m.cores, m.cpuMHz),
    !(m.cores?.length > 0) && m.cpuMHz != null && pair("Clock", clock(m.cpuMHz)),
  );

  const pInk = pressureInks(s.memPressure, s.memPressureLevel, t, failed);
  const pLevel = PRESSURE_LEVELS[s.memPressureLevel] ?? null;
  const pressure = s.memPressure != null && section(
    heading(mod, "pressure", "Memory pressure", t, { detail: pLevel && words(pLevel, t.muted), value: pct(s.memPressure), ink: pInk.text }),
    bar(s.memPressure, pInk.fill, t, BAR_H),
  );

  const gpuName = m.gpuName ?? (s.os === "mac" && /^Apple/.test(m.cpuName ?? "") ? `${cpuLabel(m.cpuName)} GPU` : null);
  const gpu = (s.gpu != null || gpuName) && section(
    heading(mod, "gpu", "GPU", t, { detail: gpuName && words(gpuName, t.muted), value: s.gpu != null ? pct(s.gpu) : null, ink: load(s.gpu).text }),
    s.gpu != null && bar(s.gpu, load(s.gpu).fill, t, BAR_H),
    m.vramTotal != null && m.vramUsed != null && pair("VRAM", usedOf(m.vramUsed, m.vramTotal)),
    m.gpuMem != null && pair("Unified memory", `${gb(m.gpuMem)} GB`),
    m.gpuMHz != null && pair("Clock", clock(m.gpuMHz)),
  );

  const ramSizes = m.ramTotal != null && m.ramUsed != null;
  const ram = section(
    heading(mod, "ram", "RAM", t, { detail: ramSizes && mono(sizeOf(m.ramTotal), t.muted), value: pct(s.ram), ink: load(s.ram).text }),
    bar(s.ram, load(s.ram).fill, t, BAR_H),
    ramSizes && pair("Used", sizeOf(m.ramUsed, m.ramTotal)),
    ramSizes && pair("Free", sizeOf(m.ramTotal - m.ramUsed, m.ramTotal)),
    m.swapTotal > 0 && m.swapUsed != null && pair("Swap", usedOf(m.swapUsed, m.swapTotal)),
  );

  // Every local disk when the machine lists them (the system one first, as the row's), else the
  // system disk alone. One set of made-up names for the whole card: a name two disks share reads
  // the same on both, and two names never read the same.
  const fake = madeUp();
  // A table: the path, then what is free, the disk's size and how full it is, each in a column of
  // its own under the section's first line, and the disk's bar under them. The path gives way first.
  const cell = (el, w) => h_flex().flex_none().w(w).justify_end().child(el);
  const cells = (free, size, used) => [cell(free, SIZE_W), cell(size, SIZE_W), cell(used, PCT_W)];
  const diskLine = (d) => {
    const p = d.system && s.disk != null ? s.disk : (100 * (d.total - d.free)) / d.total;
    return v_flex().gap(5)
      .child(h_flex().gap(6).items_center().whitespace_nowrap()
        .child(h_flex().flex_1().min_w(0).gap(6).items_center().children([
          div().min_w(0).truncate().font_family(MONO).text_color(ink).child(mountShown(d.mount, namesHidden, fake)),
          d.label && words(labelShown(d.label, namesHidden, fake), t.muted), d.kind && span(d.kind, t.dim)].filter(Boolean)))
        .children(cells(mono(sizeOf(d.free, d.total), soft), mono(sizeOf(d.total), soft), mono(pct(p), full(p).text))))
      .child(bar(p, full(p).fill, t, DISK_BAR_H));
  };
  const disk = m.disks?.length
    ? section(heading(mod, "disk", "Disks", t).children(cells(span("free", t.dim), span("size", t.dim), span("used", t.dim))), ...m.disks.map(diskLine))
    : section(
      heading(mod, "disk", "Disk", t, { detail: m.diskKind && span(m.diskKind, t.muted), value: pct(s.disk), ink: full(s.disk).text }),
      bar(s.disk, full(s.disk).fill, t, BAR_H),
      m.diskTotal != null && m.diskFree != null && pair("Free", sizeOf(m.diskFree, m.diskTotal)),
      m.diskTotal != null && pair("Size", sizeOf(m.diskTotal)));

  // Where the power and the temperature are read from, and the power's split, beside each name.
  const split = [["CPU", s.cpuW], ["GPU", s.gpuW]].filter(([, w]) => w != null).map(([n, w]) => `${n} ${int(w)} W`);
  const power = s.watts != null && heading(mod, "power", "Power", t, { detail: words([s.wattsFrom, ...split].filter(Boolean).join(" · "), t.muted), value: `${int(s.watts)} W`, ink });
  const temp = s.temp != null && heading(mod, "temp", "Temperature", t, { detail: s.tempFrom && words(s.tempFrom, t.muted), value: `${int(s.temp)}°C`, ink });
  const vitals = (power || temp) && section(power, temp);
  const err = failed && h_flex().gap(6).items_center().child(span("!", t.ansi5)).child(words(namesHidden ? "last read failed" : `last read failed: ${s.error}`, t.dim));

  // Sections apart, each under a hairline: the space between two is wider than inside one.
  const parts = [cpu, pressure, gpu, ram, disk, vitals, err].filter(Boolean).flatMap((part) => [rule(), part]);
  return v_flex().w(CARD_W).p(14).gap(12).text_size(11)
    .bg(t.popover).border_1().border_color(t.border).rounded(8).shadow_lg()
    .children([head, ...parts]);
}

// "HDD" when the machine says its disk spins; "SSD" otherwise, as before the card knew.
const diskLabel = (s) => (s.more?.diskKind === "HDD" ? "HDD" : "SSD");

/**
 * A machine's power and temperature, for the right end of its header line: "⚡18W 🌡35°", or
 * null when the machine tells neither. `t` is theme(); `mod` is the folder the icons are in.
 */
export function statsSide(s, t, { mod = "machine-stats", compact = false } = {}) {
  if (!s || (s.watts == null && s.temp == null)) return null;
  const size = compact ? SIZE_COMPACT : SIZE;
  const ink = s.error ? t.dim : t.muted;
  const item = (name, text) => h_flex().flex_none().gap(2).items_center()
    .child(icon(mod, name).size(size).text_color(t.dim))
    .child(div().text_color(ink).child(text));
  return h_flex().flex_none().gap(6).items_center().text_size(size)
    .when(s.watts != null, (el) => el.child(item("power", `${int(s.watts)}W`)))
    .when(s.temp != null, (el) => el.child(item("temp", `${int(s.temp)}°`)));
}

/**
 * One machine's row. `s` is what the collector published for it; `t` is theme().
 * Options: `id` (unique per row), `compact` (smaller type), `px` (side padding),
 * `namesHidden` (hide names is on), `machine` (its name, null for this computer),
 * `mod` (the folder the icons are in).
 */
export function statsRow(s, t, { id = "local", compact = false, px = 8, namesHidden = false, machine = null, mod = "machine-stats" } = {}) {
  const size = compact ? SIZE_COMPACT : SIZE;
  // Any figure is worth a row: a cut read can bring the disk alone ("–" for the rest).
  if (!s || (s.cpu == null && s.ram == null && s.disk == null)) {
    return h_flex().id(`stats-${id}`).flex_none().px(px).pb(5).text_size(size).text_color(t.dim)
      .when(Boolean(s?.error), (el) => el.tooltip(namesHidden ? "couldn't read this machine" : s.error))
      .child(s?.error ? "stats unavailable" : "reading stats…");
  }
  const o = { id, mod, failed: Boolean(s.error), size };
  const cpu = col("cpu", "CPU", s.cpu, "load", t, o);
  const ram = col("ram", "RAM", s.ram, "load", t, o);
  const disk = col("disk", diskLabel(s), s.disk, "disk", t, o);
  const pair = (a, b) => h_flex().flex_1().min_w(compact ? PAIR_W_COMPACT : PAIR_W).gap(GAP).items_start().child(a).child(b);
  const row = h_flex().id(`stats-${id}`).flex_none().px(px).pt(3).pb(5).mb(2).gap_x(GAP).gap_y(6).items_start().text_size(size)
    .rounded(6).cursor_pointer().hover((st) => st.bg(t.hover))
    // Four columns: two pairs, which wrap into two lines on a very narrow sidebar.
    .when(s.memPressure != null, (el) => el.flex_wrap()
      .child(pair(cpu, col("pressure", "Memory pressure", s.memPressure, "load", t, { ...o, ink: pressureInks(s.memPressure, s.memPressureLevel, t, o.failed) })))
      .child(pair(ram, disk)))
    // No memory pressure reading: three columns fit down to the rail's width, so they stay on one line.
    .when(s.memPressure == null, (el) => el.child(cpu).child(ram).child(disk));
  // While names are hidden the card is titled by the OS's place, not the machine's name.
  const title = machine == null ? "This computer" : namesHidden ? "Remote" : machine;
  // A click opens the card, and a click outside it or Escape closes it: the pointer crosses the
  // row on its way to the spaces, where a card on hover kept opening unasked.
  // flex_none: the list's other children don't shrink; without it a list long enough to scroll
  // squashes the row.
  return Popover.new(`stats-card-${id}`).anchor("top_left")
    .flex_none().trigger(row).content(card(s, t, { title, local: machine == null, mod, namesHidden }));
}
