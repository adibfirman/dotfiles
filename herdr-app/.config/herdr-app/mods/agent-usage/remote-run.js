// Every remote host runs collect.mjs from .cache/herdr-agent-usage/collect-<hash>-<bytes>.mjs
// in its home. Passing the script to `node -e` exceeds the Windows 32k-character command-line
// limit and the Linux 128 KiB single-argument limit on systems with 4 KiB pages.
//
// Nothing is remembered between calls. Each run checks, in the same `sh` call that starts `node`,
// that the file is there with its full size; when it isn't, the script is copied again and run
// once more. A copy is written in pieces that each fit a command line, to a `.part` of its own
// (two hosts copying at once never write the same file), checked for its size, then renamed.
// Kept apart from main.js so it runs under `node --test`: `exec` is Herdr's, or a stand-in.

export const REMOTE_DIR = ".cache/herdr-agent-usage";
export const REMOTE_CHUNK = 12_000;
// The exit code that says "no copy, or not a whole one": node itself doesn't use it.
const MISSING = 97;
// A copy no host has run for this many days is deleted, as is a `.part` left for an hour.
const KEEP_DAYS = 14;

export function fnv(text) {
  let h = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) { h ^= text.charCodeAt(i); h = Math.imul(h, 0x01000193) >>> 0; }
  return h.toString(16).padStart(8, "0");
}

// The text's length in UTF-8 bytes, what `wc -c` counts there.
export function utf8Length(text) {
  let n = 0;
  for (let i = 0; i < text.length; i++) {
    const c = text.charCodeAt(i);
    if (c < 0x80) n += 1;
    else if (c < 0x800) n += 2;
    else if (c >= 0xd800 && c <= 0xdbff && i + 1 < text.length) { n += 4; i++; }
    else n += 3;
  }
  return n;
}

export function prepareRemote(text) {
  const bytes = String(utf8Length(text));
  return { text, bytes, path: `${REMOTE_DIR}/collect-${fnv(text)}-${bytes}.mjs` };
}

// Runs the file with node when it is there and whole ("$1", "$2" bytes), else exits MISSING. A
// machine without node says so first, and gets no copy. A run touches the file, so a copy that
// some host still runs is never old enough to be deleted.
const RUN = `f=$1; n=$2; tz=$3; shift 3
command -v node >/dev/null 2>&1 || { echo "node: not found" >&2; exit 127; }
[ -f "$f" ] && [ "$(wc -c < "$f" | tr -d ' ')" = "$n" ] || exit ${MISSING}
touch "$f" 2>/dev/null
[ -n "$tz" ] && export TZ="$tz"
exec node "$f" "$@"`;

const FIRST = `mkdir -p "$(dirname "$1")" && printf %s "$2" > "$1"`;
const MORE = `printf %s "$2" >> "$1"`;
// The part has its full size: it becomes the copy. Then copies no host has run for a while, and
// parts left by a copy that stopped, are deleted.
const DONE = `p=$1; f=$2; n=$3
if [ "$(wc -c < "$p" | tr -d ' ')" != "$n" ]; then rm -f "$p"; echo "the copy has the wrong size" >&2; exit 1; fi
mv -f "$p" "$f" || exit 1
d=$(dirname "$f")
find "$d" -name 'collect-*.mjs' ! -name "$(basename "$f")" -mtime +${KEEP_DAYS} -exec rm -f {} + 2>/dev/null
find "$d" -name '*.part' -mmin +60 -exec rm -f {} + 2>/dev/null
true`;

function firstLine(r, fallback) { return ((r.stderr || "").trim().split("\n")[0]) || fallback; }

// Copies the script to `path` on the machine. Throws when a step fails.
async function copyScript(exec, on, { text, path, bytes }, { chunk = REMOTE_CHUNK, timeout = 30_000 } = {}) {
  const t = { on, timeout };
  const part = `${path}.${Date.now().toString(36)}${Math.random().toString(36).slice(2, 8)}.part`;
  let i = 0;
  do {
    let end = Math.min(i + chunk, text.length);
    // Never split a surrogate pair between two pieces.
    const c = text.charCodeAt(end - 1);
    if (end < text.length && c >= 0xd800 && c <= 0xdbff) end--;
    const r = await exec("sh", ["-c", i === 0 ? FIRST : MORE, "sh", part, text.slice(i, end)], t);
    if (r.code !== 0) throw new Error(firstLine(r, `copy failed, exit code ${r.code}`));
    i = end;
  } while (i < text.length);
  const r = await exec("sh", ["-c", DONE, "sh", part, path, bytes], t);
  if (r.code !== 0) throw new Error(firstLine(r, `copy failed, exit code ${r.code}`));
}

// Runs the prepared collector on the machine with these flags and answers what `exec` did.
// `tz` is the time zone the rows are given, or null.
export async function runRemote(exec, on, collector, flags, { tz = null, timeout, chunk, current } = {}) {
  const { path, bytes } = collector;
  const run = () => {
    // Permissions may have changed during the asynchronous copy.
    if (current && !current()) throw new Error("Collection settings changed");
    return exec("sh", ["-c", RUN, "sh", path, bytes, tz ?? "", ...flags], { on, timeout });
  };
  const r = await run();
  if (r.code !== MISSING) return r;
  // A copy can take many round trips. Check before each piece and the final rename.
  await copyScript((...args) => {
    if (current && !current()) throw new Error("Collection settings changed");
    return exec(...args);
  }, on, collector, { chunk });
  return run();
}
