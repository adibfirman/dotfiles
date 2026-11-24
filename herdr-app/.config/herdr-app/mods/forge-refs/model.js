/**
 * Pure helpers for the References panel of forge. No I/O here: the panel reads the output of `forge refs list`
 * and the user's typed lines, then calls these to decide what to show and what to run.
 */

/**
 * The output of `forge refs list` as an array of { n, source, kind, file, title, bytes, binary, cut, fetched },
 * sorted by n. Returns null on empty text, bad JSON, or a value that is not an array. The caller keeps its cached list.
 */
export function parseRefs(stdout) {
  let list;
  try {
    list = JSON.parse(stdout);
  } catch {
    return null;
  }
  if (!Array.isArray(list)) return null;
  return [...list].sort((a, b) => a.n - b.n);
}

/**
 * Split text on newlines. Trim each line, drop empty lines, and drop exact duplicates. Keeps the first-seen order.
 */
export function splitLines(text) {
  const seen = new Set();
  const out = [];
  for (const raw of String(text ?? "").split("\n")) {
    const line = raw.trim();
    if (line && !seen.has(line)) {
      seen.add(line);
      out.push(line);
    }
  }
  return out;
}

/**
 * The lines of text, then each of the paths that is not already in them, appended once. Used for dropped files.
 */
export function addLines(text, paths) {
  const lines = splitLines(text);
  const have = new Set(lines);
  for (const p of paths) {
    if (!have.has(p)) {
      have.add(p);
      lines.push(p);
    }
  }
  return lines;
}

/** The extensions that the panel shows as an image. Same set as forge's refs.ts. */
const IMAGE_EXT = new Set(["png", "jpg", "jpeg", "gif", "webp"]);

/** True for a binary ref whose file name ends in an image extension (case does not matter). */
export function isImage(ref) {
  if (!ref.binary) return false;
  const dot = ref.file.lastIndexOf(".");
  if (dot < 0) return false;
  return IMAGE_EXT.has(ref.file.slice(dot + 1).toLowerCase());
}

/** "image" for an image ref, "open" for other binary, "text" for any other ref. */
export function refAction(ref) {
  if (isImage(ref)) return "image";
  return ref.binary ? "open" : "text";
}

/** "<n> B" below 1024 bytes, else "<n> KB" rounded. */
export function sizeLabel(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  return `${Math.round(bytes / 1024)} KB`;
}

/** The path of a ref's file inside a forge run. */
export function refPath(run, ref) {
  return `${run}/refs/${ref.file}`;
}

/** "cut at 200 KB" when the ref was cut, else null. */
export function cutNote(ref) {
  return ref.cut ? "cut at 200 KB" : null;
}

/** The refs in `after` whose n is not in `before`. */
export function newRefs(before, after) {
  const seen = new Set(before.map((r) => r.n));
  return after.filter((r) => !seen.has(r.n));
}

/** The new ref with the lowest n, or null when nothing is new. */
export function firstNew(before, after) {
  const fresh = newRefs(before, after);
  if (fresh.length === 0) return null;
  return fresh.reduce((low, r) => (r.n < low.n ? r : low));
}

/** FNV-1a, 32 bit, of a text: 8 hex characters. The same text always gives the same value. */
export function fnv1a(text) {
  let h = 0x811c9dc5;
  const s = String(text);
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return (h >>> 0).toString(16).padStart(8, "0");
}

/**
 * The path where the panel copies a ref to view it: data/forge-refs/view/<run folder name>-<hash of the full run
 * folder path>/<file>. The hash keeps 2 runs with the same folder name (in other repos) apart.
 */
export function viewPath(run, ref) {
  const full = String(run).replace(/\/+$/, "");
  const name = full.split("/").pop();
  return `data/forge-refs/view/${name}-${fnv1a(full)}/${ref.file}`;
}

/**
 * True when the copy must be written: there is no copy yet, or the copy bytes are unreadable (`dstBytes` is null),
 * or the two byte arrays differ in length or in any byte. The runtime has no stat, so bytes are compared.
 */
export function needsCopy(dstExists, srcBytes, dstBytes) {
  if (!dstExists || dstBytes == null) return true;
  if (srcBytes.length !== dstBytes.length) return true;
  for (let i = 0; i < srcBytes.length; i++) {
    if (srcBytes[i] !== dstBytes[i]) return true;
  }
  return false;
}

export const DETAIL_DEFAULT = 160, LIST_MIN = 30, DETAIL_MIN = 100;

/**
 * The detail height from the text of the prefs file (or null). Anything that is not a finite number above 0
 * (bad JSON, null, a string, 0, a negative, a file with only `listHeight`) gives DETAIL_DEFAULT.
 */
export function parseDetailHeight(raw) {
  let v;
  try {
    v = JSON.parse(raw)?.detailHeight;
  } catch {
    return DETAIL_DEFAULT;
  }
  return typeof v === "number" && Number.isFinite(v) && v > 0 ? v : DETAIL_DEFAULT;
}

/**
 * The detail height to draw: `want`, at least DETAIL_MIN and at most the room that leaves LIST_MIN for the list.
 * DETAIL_MIN wins when the room is too small. Without a usable `space` only the minimum applies.
 * The wanted value itself is never changed by this call.
 */
export function clampDetailHeight(want, space) {
  if (typeof space !== "number" || !Number.isFinite(space) || space <= 0) return Math.max(DETAIL_MIN, want);
  return Math.max(DETAIL_MIN, Math.min(want, space - LIST_MIN));
}

/** The text of the prefs file for a detail height. */
export function detailPrefsText(height) {
  return JSON.stringify({ detailHeight: height });
}

function text(b, o, n) {
  return String.fromCharCode(...b.slice(o, o + n));
}
function be16(b, o) {
  return (b[o] << 8) | b[o + 1];
}
function le16(b, o) {
  return b[o] | (b[o + 1] << 8);
}
function be32(b, o) {
  return ((b[o] << 24) | (b[o + 1] << 16) | (b[o + 2] << 8) | b[o + 3]) >>> 0;
}
function le24(b, o) {
  return b[o] | (b[o + 1] << 8) | (b[o + 2] << 16);
}
function le32(b, o) {
  return (b[o] | (b[o + 1] << 8) | (b[o + 2] << 16) | (b[o + 3] << 24)) >>> 0;
}

function pngSize(b) {
  if (b.length < 24 || b[0] !== 0x89 || text(b, 1, 3) !== "PNG") return null;
  return { w: be32(b, 16), h: be32(b, 20) };
}

function gifSize(b) {
  if (b.length < 10 || text(b, 0, 4) !== "GIF8") return null;
  return { w: le16(b, 6), h: le16(b, 8) };
}

function jpegSize(b) {
  if (b.length < 4 || b[0] !== 0xff || b[1] !== 0xd8) return null;
  let i = 2;
  while (i + 1 < b.length) {
    if (b[i] !== 0xff) return null;
    const m = b[i + 1];
    if (m === 0xff) {
      i += 1;
      continue;
    }
    if (m >= 0xc0 && m <= 0xcf && m !== 0xc4 && m !== 0xc8 && m !== 0xcc) {
      if (i + 8 >= b.length) return null;
      return { w: be16(b, i + 7), h: be16(b, i + 5) };
    }
    if (m === 0xd8 || m === 0xd9 || m === 0x01 || (m >= 0xd0 && m <= 0xd7)) {
      i += 2;
      continue;
    }
    if (i + 3 >= b.length) return null;
    i += 2 + be16(b, i + 2);
  }
  return null;
}

function webpSize(b) {
  if (b.length < 30 || text(b, 0, 4) !== "RIFF" || text(b, 8, 4) !== "WEBP") return null;
  const kind = text(b, 12, 4);
  if (kind === "VP8 ") return { w: le16(b, 26) & 0x3fff, h: le16(b, 28) & 0x3fff };
  if (kind === "VP8L") {
    const bits = le32(b, 21);
    return { w: (bits & 0x3fff) + 1, h: ((bits >>> 14) & 0x3fff) + 1 };
  }
  if (kind === "VP8X") return { w: le24(b, 24) + 1, h: le24(b, 27) + 1 };
  return null;
}

/**
 * The width and height of a PNG, GIF, JPEG, or WebP file, read from its header bytes.
 * Returns null for unknown bytes, short bytes, or a size that is not above 0.
 */
export function imageSize(bytes) {
  const size = pngSize(bytes) ?? gifSize(bytes) ?? jpegSize(bytes) ?? webpSize(bytes);
  return size && size.w > 0 && size.h > 0 ? size : null;
}

/** The size that fits in a square of `room` pixels on its longer side. Never scales up. */
export function fitSize(w, h, room) {
  const k = Math.min(1, room / w);
  return { w: Math.round(w * k), h: Math.round(h * k) };
}

function pad2(n) {
  return String(n).padStart(2, "0");
}

/** The file name for a pasted image: pasted-YYYYMMDD-HHMMSS.png, from the local time of `date`. */
export function pasteName(date) {
  const day = `${date.getFullYear()}${pad2(date.getMonth() + 1)}${pad2(date.getDate())}`;
  const time = `${pad2(date.getHours())}${pad2(date.getMinutes())}${pad2(date.getSeconds())}`;
  return `pasted-${day}-${time}.png`;
}

/**
 * Tracks which view copies are current in this panel. An image is drawn only after its copy is current
 * (draw-after-copy). Whether a copy must be written is decided by needsCopy.
 */
export function viewTracker() {
  const copied = new Set();
  return {
    /** Record that the panel wrote, or found current, the copy at `path`. */
    markCopied(path) {
      copied.add(path);
    },
    /** True only when the copy at `path` is current. */
    ready(path) {
      return copied.has(path);
    },
    /** The number of paths that the panel wrote. */
    copies() {
      return copied.size;
    },
  };
}

/** The path when the copy command exited with code 0, else null. The panel adds a form line only for a path. */
export function pasteLine(code, path) {
  return code === 0 ? path : null;
}
