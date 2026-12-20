// Herdr keeps the installed mod on Windows even when local commands run in WSL.
import { appHome, exec, settings, window } from "herdr";
import { sh } from "./sh.js";

export const collectorPath = () => `${appHome()}/mods/agent-usage/collect.mjs`;

// One launch keeps conversion and collection under the same timeout. Pass the
// path and flags as separate arguments, including spaces and shell characters.
const WSL = `file=$(wslpath -a -u "$1") || exit 1
case "$file" in /*) ;; *) echo "wslpath did not return an absolute collector path" >&2; exit 1 ;; esac
shift
exec node "$file" "$@"`;

// macOS GUI apps start with a minimal PATH that omits nvm, mise, volta, and Homebrew.
const POSIX_NODE = `PATH="$HOME/.volta/bin:$HOME/.local/share/mise/shims:$HOME/.asdf/shims:/opt/homebrew/bin:/usr/local/bin:$PATH"
if ! command -v node >/dev/null 2>&1; then
  for d in "$HOME"/.nvm/versions/node/*/bin; do
    [ -x "$d/node" ] && PATH="$d:$PATH"
  done
fi
exec node "$@"`;

export function runLocal(flags, timeout) {
  const file = collectorPath();
  if (settings()?.wsl) return sh(["-c", WSL, "sh", file.replaceAll("/", "\\"), ...flags], { timeout });
  if (window()?.platform === "windows") return exec("node", [file, ...flags], { timeout });
  return exec("sh", ["-c", POSIX_NODE, "sh", file, ...flags], { timeout });
}
