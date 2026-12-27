# Herdr Powertools mods (`agent-usage` and `machine-stats`)

Copied from https://github.com/stefanoginella/herdr-powertools at commit `b18642e` (2026-12-20).

Licenses:
- `LICENSE` and `NOTICE` are the Apache 2.0 license files that repo ships.

Changes from upstream:
- Included packages: `packages/agent-usage/mods/agent-usage/` and `packages/machine-stats/mods/machine-stats/` (omitting `*.test.mjs`).
- Remapped `mods/workspace-chrome/*.svg` paths to `mods/omarchy-chrome/` and `mods/pane/close.svg` to `mods/omarchy-chrome/x.svg`.
- `agent-usage/local-run.js`: resolve `node` from nvm, mise, volta, asdf, and Homebrew paths for macOS GUI launches.
- `agent-usage/mod.json`: dialog `height` set to `0.8`.
- `agent-usage/limits.js`: sidebar `widgetRows` picks the shortest window (e.g. 5h) per subscription.
- `agent-usage/glance.js`: Omarchy square bars, `pl(18)`/`pr(14)` padding, compact height (`44`/`58`/`80` px auto-resize), pace tick hidden, wider label column, and footer row hidden.
- `machine-stats/main.js`: `pl(18)`/`pr(10)`/`pt(10)` padding aligned with Omarchy sidebar headers, and a controlled header `Popover` machine picker (persisted in `machine-stats.selected`, with CPU/RAM/Disk summary rows and alert-tinted chevron) so the 86 px tile shows one machine at a time when multiple machines are connected.
- `machine-stats/parse.js`, `stats-row.js`, `stat-pressure.svg`: replace GPU in the sidebar row with Memory Pressure across all OSes, and add a Memory pressure section under CPU in the detail card while keeping GPU.
