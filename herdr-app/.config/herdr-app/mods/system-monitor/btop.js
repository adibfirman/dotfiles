export const SORT = { cpu: "cpu lazy", mem: "memory" };

export const LABEL = "system-monitor=btop";

const SPLIT = LABEL.indexOf("=");
const LABEL_KEY = LABEL.slice(0, SPLIT);
const LABEL_VALUE = LABEL.slice(SPLIT + 1);

export const SCRIPT = `dir="\${XDG_CACHE_HOME:-$HOME/.cache}/herdr-app"
conf="$dir/btop-$1.conf"
user="\${XDG_CONFIG_HOME:-$HOME/.config}/btop/btop.conf"
if mkdir -p "$dir" && {
  if [ -f "$user" ]; then
    grep -v -E '^[[:space:]]*(shown_boxes|proc_sorting|save_config_on_exit)[[:space:]]*=' "$user"
    true
  fi
  printf '%s\\n' 'shown_boxes = "proc"' "proc_sorting = \\"$2\\"" 'save_config_on_exit = false'
} > "$conf"; then
  exec btop -c "$conf"
fi
exec btop
`;

export function btopRunArgs(metric, cwd) {
  return [
    "run",
    "--bg",
    "--json",
    "--no-notify",
    "--no-parent",
    "--rm",
    "--label",
    LABEL,
    "--cwd",
    cwd,
    "--",
    "sh",
    "-c",
    SCRIPT,
    "sh",
    metric,
    SORT[metric],
  ];
}

export function barTitle(metric) {
  return metric === "cpu" ? "Processes by CPU" : "Processes by memory";
}

export function isOld(terminal, startMs) {
  return typeof terminal?.created_ms === "number" && terminal.created_ms < startMs;
}

export function isOrphan(terminal, startMs) {
  return isOld(terminal, startMs) && terminal.labels?.[LABEL_KEY] === LABEL_VALUE;
}
