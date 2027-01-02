# Herdr Powertools mod (`machine-stats`)

Copied from https://github.com/stefanoginella/herdr-powertools at commit `b18642e` (2026-12-20).

Licenses:
- `LICENSE` and `NOTICE` are the Apache 2.0 license files that repo ships.

Changes from upstream:
- Included package: `packages/machine-stats/mods/machine-stats/` (omitting `*.test.mjs`). `agent-usage` was removed and replaced by the local `usage-rings` mod.
- Remapped `mods/workspace-chrome/*.svg` paths to `mods/omarchy-chrome/`.
- `machine-stats/main.js`: `pl(18)`/`pr(10)`/`pt(10)` padding aligned with Omarchy sidebar headers, and stacks all connected machines vertically in the full-height `sidebar-stack` panel (no dropdown picker).
- `machine-stats/parse.js`, `stats-row.js`, `stat-pressure.svg`: replace GPU in the sidebar row with Memory Pressure across all OSes, render each metric as a stacked full-width row (`<icon> <label>` + right-aligned `%` over a `4px` bar), and add a Memory pressure section under CPU in the detail card while keeping GPU.
