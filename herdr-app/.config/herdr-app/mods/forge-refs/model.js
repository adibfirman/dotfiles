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

/** "open" for a binary ref, "text" for any other ref. */
export function refAction(ref) {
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
