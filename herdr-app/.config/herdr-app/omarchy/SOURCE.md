# Omarchy layout for Herdr

Copied from https://github.com/shafiqimtiaz/herdr-omarchy at commit `1d5420f` (2026-12-18), after a read-only review of every file.

Licenses:
- `LICENSE-omarchy` is the license file that repo ships (Omarchy, MIT).
- `mods/omarchy-tabs/` keeps its `NOTICE` and `LICENSE-APACHE` (adapted from Herdr's tabs mod, Apache 2.0).
- `mods/omarchy-changes/` and `mods/omarchy-files/` keep `CHARMED-LICENSE.md` (MIT).

Changes from upstream:
- Left out: `omarchy-mod-manager`, `omarchy-toast`, `omarchy-ai-usage`, `extensions/`, `scripts/`, the tests, and the repo's `keys.json` (its `layout:omarchy` section is merged into `keys.json` by hand).
- `omarchy-bar`: no updater (`update.js` removed), no browser button, no zoom border, no left menu/sidebar/search icons (shows only the selected space name/folder/branch/machine); `fit()` sets `bar-left` to `weight: 1` and keeps macOS desktop wallpaper support in `wallpaper.js`.
- `omarchy-chrome`: no Mods row; adds sidebar fold logic and Lucide SVG icons used by forge mods.
- `omarchy-close`: closing the last tab or pane of a space opens the `omarchy-dialog` "Close space?" confirmation instead of creating a replacement shell tab; `keys.json` binds `cmd-w` and `cmd-shift-w` to `omarchy-close`.
- `omarchy-tabs`: no reopen scan on macOS.
- `omarchy-spaces`, `forge-runs`, and `omarchy-agents`: always expanded in `sidebar-stack` (no section fold chevrons or header counts; counts appear in left-rail hover tooltips, with status dots on Agents and Runs).
- `omarchy-spaces`: tree rows in place of the number badge, always-expanded worktree repo groups with clickable deduplicated parent repo rows, and online/offline machine headers polled every 3 s.
- `omarchy-settings` and `omarchy-themes`: keep `omarchy-bar.match-wallpaper` on theme change and macOS desktop wallpaper note.
- `omarchy-picker`: keeps shared `frame.js`/`frame-math.js` (synced with `forge-picker`).
- `layouts/omarchy.json`: keeps `agent-notify` toast, `copy-toast`, 2-column sidebar with a `50px` left `rail` (`usage-rings`: panel switcher, Claude/Agy rings with hover cards, footer actions) and `sidebar-stack` (`spaces`, `runs`, `agents`, `machine-stats`), merged single `options` object (fixing upstream duplicate `"options"` key), and `starship` theme.

To update: diff a fresh clone against these files, review the changes, then copy them by hand.
