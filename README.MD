# Dotfiles

My cross-platform development environment setup — consistent across macOS and Linux.

## Table of Contents

- [Overview](#overview)
- [What's Included](#whats-included)
- [Prerequisites](#prerequisites)
- [Installation](#installation)
- [Component Setup](#component-setup)
- [FAQ & Troubleshooting](#faq--troubleshooting)

## Overview

This repository contains system configurations managed with [GNU Stow](https://www.gnu.org/software/stow/) for symlink management. Designed to work seamlessly on both macOS and Linux (Arch-based distributions).

## What's Included

| Component | Configuration |
|-----------|---------------|
| **Editor** | Neovim (Lua-based config with Lazy.nvim) |
| **Terminal** | Ghostty, Alacritty |
| **Shell** | Zsh + Zinit plugin manager |
| **Prompt** | Starship |
| **Multiplexer** | Tmux + TPM |
| **Agent Multiplexer** | Herdr |
| **AI Assistant** | Pi (unified harness migration), OpenCode (with RTK integration), Claude skills, T3 Code |

## Prerequisites

### Core Tools

| Tool | macOS | Arch Linux | Purpose |
|------|-------|------------|---------|
| Git | Pre-installed | `pacman -S git` | Version control |
| GNU Stow | `brew install stow` | `yay -S stow` | Symlink management |
| Zsh | `brew install zsh` | `yay -S zsh` | Shell |
| [Kode Mono Font](https://fonts.google.com/specimen/Kode+Mono) | Manual install | Manual install | Terminal font |

### Terminal & Shell

| Tool | macOS | Arch Linux |
|------|-------|------------|
| Starship | `brew install starship` | `yay -S starship` |
| Tmux | `brew install tmux` | `yay -S tmux` |
| FZF | `brew install fzf` | `yay -S fzf` |
| Ripgrep | `brew install ripgrep` | `yay -S ripgrep` |
| fd | `brew install fd` | `yay -S fd` |

### Development Tools

| Tool | Installation | Notes |
|------|--------------|-------|
| [Bob (Neovim version manager)](https://github.com/MordechaiHadad/bob) | `cargo install bob-nvim` | Install Rust/Cargo first |
| [UV](https://docs.astral.sh/uv/) | `curl -LsSf https://astral.sh/uv/install.sh | sh` | Python package manager |
| UVX | (comes with UV) | Python tool runner |
| Tree-sitter | `brew install tree-sitter` / `yay -S tree-sitter` | Required for Neovim |
| Lua | `brew install lua` / `yay -S lua` | Scripting |
| Luarocks | [GitHub](https://github.com/luarocks/luarocks) | Lua package manager |
| Stylua | `brew install stylua` / `yay -S stylua` | Lua formatter |
| CMake | `brew install cmake` / `yay -S cmake` | Build tool |

### Version Managers

| Tool | Installation |
|------|--------------|
| [NVM](https://github.com/nvm-sh/nvm) (Node) | curl script or package manager |
| [GVM](https://github.com/moovweb/gvm) (Go) | curl script |

### Git & Docker Tools

| Tool | macOS | Arch Linux |
|------|-------|------------|
| [Lazygit](https://github.com/jesseduffield/lazygit) | `brew install lazygit` | `yay -S lazygit` |
| [Lazydocker](https://github.com/jesseduffield/lazydocker) | `brew install lazydocker` | `yay -S lazydocker` |
| Colima | `brew install colima` | — | Docker Desktop alternative for macOS |

### Additional Tools

| Tool | Installation | Purpose |
|------|--------------|---------|
| [OpenCode](https://opencode.ai/) | See website | AI coding assistant |
| [Pi](https://pi.dev/) | `curl -fsSL https://pi.dev/install.sh \| sh` | Target unified AI coding harness |
| [Antigravity CLI](https://antigravity.google/) | `curl -fsSL https://antigravity.google/cli/install.sh \| bash -s -- --skip-path` | Google Antigravity terminal agent CLI (`agy`) |
| T3 Code | Manual install (desktop app) | Desktop coding workspace for AI agents (`stow t3code`) |
| [Herdr](https://herdr.dev/) | `brew install herdr` / `curl -fsSL https://herdr.dev/install.sh \| sh` | Terminal-native multi-repo/worktree agent workspace manager |
| [Herdr App](https://herdr.dev/) | `brew install --cask herdr-app` / `curl -fsSL https://releases.herdr.dev/app/install.sh \| sh` | Herdr desktop app, keyboard-driven with a `ctrl-s` which-key popup |
| Herdr Notify | built by `check-prerequisites.sh` (macOS, needs `xcode-select --install`) / `yay -S libnotify` (Linux) | System notifications for Herdr App agent alerts |
| [terminal-notifier](https://github.com/julienXX/terminal-notifier) | `brew install terminal-notifier` | Terminal Herdr system notifications (`[ui.toast] delivery = "system"`): a click brings the terminal to the front (macOS only) |
| [RTK](https://github.com/rtk-ai/rtk) | `brew install rtk` / [install script](https://github.com/rtk-ai/rtk#installation) | CLI proxy for LLM token savings (60-90%) |
| Tectonic | `yay -S tectonic` | LaTeX engine |
| Mermaid CLI | `pnpm add -g @mermaid-js/mermaid-cli` | Diagram generation |
| ImageMagick | `brew install imagemagick` / `yay -S imagemagick` | Image processing |
| xclip | `sudo apt install xclip` | Clipboard support (Linux) |
| [Bun](https://bun.sh/) | `curl -fsSL https://bun.sh/install \| bash` | Runs the forge CLI |
| [Bend](https://bend-lang.com/) | `curl -fsSL https://bend-lang.com/install.sh \| sh` | Checks the proofs of a spec's invariants for forge |
| Forge CLI | `stow forge` | Agents grill, verify, and build a change; you approve the spec |
| android-emu | `stow android-emu` | Android emulator and Android builds on a remote hc machine, shown with scrcpy (`android-emu start`) |

## Installation

```bash
# Clone repository
git clone https://github.com/yourusername/dotfiles.git ~/.dotfiles
cd ~/.dotfiles

# Stow individual components
stow nvim
stow zshrc
stow tmux
stow ghostty
stow starship
stow agents
stow pi
# etc.

# Or stow all at once
stow */
```

## Component Setup

### Neovim

```bash
# Install Neovim via Bob (requires Rust/Cargo)
cargo install bob-nvim
bob install 0.11.2
```

### Tmux

After installing `tmux`, run the plugin installation script:

```bash
./tmux/check-plugins.sh
```

This installs TPM (Tmux Plugin Manager) and all configured plugins.

### Zsh

The Zsh configuration uses [Zinit](https://github.com/zdharma-continuum/zinit) for plugin management. It will auto-install on first shell startup.

The `pm` command selects a package manager from the nearest lockfile, checking Bun, pnpm, Yarn, then npm, and defaults to pnpm. Use it for dependency and lifecycle commands such as `pm install`, `pm add`, and `pm run`.

### Pi

Pi is the target unified harness for work and personal AI workflows. The existing Claude and OpenCode configurations remain available while skills, MCP integrations, and other workflows are migrated incrementally.

After installing Pi, stow its global configuration:

```bash
stow agents pi
pi
```

Use `/login` during the first interactive session, or provide credentials through your existing secrets workflow. Provider credentials are never stored in this repository.

### Agents

`agents/.agents/` holds the rules and the skills that every agent harness shares:

```bash
stow agents
```

- `AGENTS.md` is the one rules file. Claude Code, Antigravity CLI, OpenCode, and Pi all point to it.
- `rules/` has one file per topic. `AGENTS.md` says when to read which one.
- `skills/` has my own skills. They name the skills from other repos, which are only in a vault on another machine. An agent reads them with `hc file read`.
- `hooks/homelab-state.sh` tells each session if that vault can be read.
- `sync/sync-skills.py` updates the vault from the repos in `sync/skills.json`. It shows the difference, and writes it to the vault after a `y`. No copy stays on this machine.

### Claude

The Claude MCP servers live in `claude/.claude/mcp-servers.json`. The `claude` alias in `zshrc/.zshrc_aliases` loads them with `--mcp-config`.

```bash
stow agents claude zshrc
```

Requirements:

- `fff-mcp` on `PATH`. `check-prerequisites.sh` checks it.
- `playwright-cli` on `PATH`: `npm i -g @playwright/cli@0.1.23`. `check-prerequisites.sh` checks it. The matching skill is in the vault, pinned to tag `v0.1.23` in `agents/.agents/sync/skills.json` (see `sync-skills.py` there). On a CLI upgrade, bump both the npm version and the tag.
- `DATABASE_URL` (dbhub) and `PLAYWRIGHT_MCP_EXTENSION_TOKEN` (`playwright-cli attach --extension=chrome`) exported from `~/.zshrc_secrets`. See `zshrc/.zshrc_secrets_examples`.

### Herdr

After installing Herdr and stowing this package:

```bash
stow herdr
```

Install recommended agent integrations:

```bash
herdr integration install opencode
herdr integration install claude
```

Verify:

```bash
herdr integration status
```

Herdr-created worktrees are stored under:

```txt
~/.herdr/worktrees
```

For mobile/remote usage, attach over SSH using Herdr remote mode.

### Herdr App

The desktop app reads `~/.config/herdr-app/`, not the Herdr `config.toml`. Stow the package:

```bash
stow herdr-app
```

`ctrl-s` opens the which-key popup (`mods/which-key/`). Its keys are in `mods/which-key/map.json`. `ctrl-s w` starts repeat mode, and `ctrl-s ctrl-s` sends `ctrl-s` to the terminal.

The `my-main` layout (`layouts/my-main.json`, a clone of the shipped `main` layout) adds two mods:

- `mods/agent-notify/` replaces the shipped toast. When the Herdr window is not active, agent alerts also go to the system. On macOS they go through Herdr Notify, a small app that `notifier/build.sh` builds in `~/.local/share/herdr-notify/` (based on [cockpit](https://github.com/quaresc/cockpit)'s notifier, MIT). Allow "Herdr Notify" once in System Settings → Notifications. On Linux they go through `notify-send`. A click opens the agent.
- `mods/copy-toast/` shows a "Copied" toast after a copy. Herdr itself copies a terminal selection when you release the mouse, on macOS and Linux (hold Shift when the program in the pane takes the mouse). The mod only watches the clipboard for up to 30 s after a left press.

The `omarchy` layout (`layouts/omarchy.json`) is the daily layout. It comes from [herdr-omarchy](https://github.com/shafiqimtiaz/herdr-omarchy) (commit `168840b`, the Omarchy desktop look, MIT). `omarchy/SOURCE.md` lists what changed. `cmd-shift-l` cycles through the layouts, `my-main` included. It uses the same `agent-notify` and `copy-toast` mods, and two more of our own:

- `mods/claude-usage/` shows the Claude Code limits in the top bar: 5 hours, the weekly limit of one model, and the weekly limit of all models. It reads `~/.claude/.usage-cache.json`, which `claude/.claude/statusline.sh` writes once a minute while a Claude Code session runs, so the mod never reads a login token.
- `mods/system-monitor/` shows the CPU and memory use of the local machine, in percent, in the top bar. It updates every 5 s and works on macOS and Linux.

### Forge

Forge automates a change from request to commits. Claude agents grill the request until every decision has an answer, Bend checks the spec's invariants, you approve the spec at one gate, and agents implement it in waves with 2 gates per wave (tests, review) and a spec and security check at the end, and local commits. You push and open the PR. The spec, the TLA+ model of forge itself, and the build notes are in `forge/.config/forge/SPEC.md`.

```bash
stow forge          # ~/.local/bin/forge and ~/.config/forge
stow herdr-app      # the forge, prs, and forge-start mods
```

- In Herdr App, hover a space and press **+**: start a run in that folder, or open or follow up an existing run. Each run shows as a child row under its space; a click opens the forge graph and the PR view.
- A folder that holds several repos (no git at its root) runs as a workspace: one run can change several repos, each in `<root>/worktrees/<ticket>/<repo>`.
- References (Confluence, Jira, GitHub, URLs, files, images) are fetched once into the run. Confluence and Jira use `CONFLUENCE_*` and `JIRA_*` from your shell.
- Run state lives in `.forge/` of the repo or workspace, which the global git ignore (`git/.config/git/ignore`) keeps out of commits.
- `forge --help` lists the commands. Defaults: `~/.config/forge/SOURCES.md` (allowed tools), `models.md`, `deny-floor.json`; a repo can override them in its `.forge/`.

### OpenCode + RTK Integration

The OpenCode configuration includes the auto-loaded RTK plugin (`~/.config/opencode/plugins/rtk.ts`, installed by `rtk init -g --opencode`) that transparently rewrites shell commands to use `rtk` for token-optimized output. This provides 60-90% token savings on common development commands like `git status`, `cargo test`, `npm run build`, etc.

**How it works:**
- Plugin auto-loads from `~/.config/opencode/plugins/` on OpenCode startup
- Intercepts bash commands via `tool.execute.before` hook
- Asks `rtk hook opencode` for each rewrite, so the rules come from the `rtk` binary (e.g., `git status` → `rtk git status`)
- Needs OpenCode 1.18.29 or newer
- Agent receives compressed output, reducing token consumption per session

No manual configuration needed — the plugin is active once RTK is installed and OpenCode is running.

### Antigravity CLI

Global Antigravity CLI customizations and settings live in `agy/.gemini/`:

```bash
stow agents claude agy zshrc
```

- `AGENTS.md` links to `agents/.agents/AGENTS.md`. Antigravity reads the skills in `~/.agents/skills` itself, so `config/skills.json` has no entry.
- `config/mcp_config.json` symlinks directly to `claude/.claude/mcp-servers.json`.
- `config/config.json` tracks plugin toggles (such as `swarm`).
- `config/hooks.json` wires `rtk hook antigravity` plus the dual-format `bash-guard.sh` and `repo-context.sh` hooks from `claude/.claude/hooks/`, and `homelab-state.sh` from `agents/.agents/hooks/`.
- `config/cli-settings.json` holds the 5 synced CLI UI preferences; the `agy` alias in `zshrc/.zshrc_aliases` passes it with `--settings` so `~/.gemini/antigravity-cli/settings.json` (`trustedWorkspaces`, `model`) stays local and untracked.

### T3 Code

Global T3 Code settings and keybindings live in `t3code/.t3/userdata/`:

```bash
stow t3code
```

- Tracks `settings.json` (`projectSettingsOverrides` is kept empty in git), `client-settings.json`, and `keybindings.json`.
- Leaves `secrets/`, `statev2.sqlite`, caches, logs, `desktop-settings.json`, and `providers/` untouched.
- If T3 Code replaces a symlink on save, run `stow --adopt t3code` and review `git diff`.

## Directory Structure

```
.
├── agents/         # Rules and own skills for every agent harness (~/.agents)
├── agy/            # Antigravity CLI global config (~/.gemini/config)
├── alacritty/      # Alacritty terminal config
├── bashrc/         # Bash configuration
├── claude/         # Claude Code configuration
├── ghostty/        # Ghostty terminal config
├── herdr/          # Herdr terminal workspace config
├── nvim/           # Neovim Lua configuration
├── opencode/       # OpenCode configuration
├── pi/             # Pi global agent configuration
├── starship/       # Starship prompt config
├── t3code/         # T3 Code global config (~/.t3/userdata)
├── tmux/           # Tmux configuration + plugin installer
└── zshrc/          # Zsh configuration + aliases
```

## FAQ & Troubleshooting

### Q1: Lazygit exits with error code inside Neovim

**Solution:** First run `lazygit` directly in the terminal (outside Neovim) to initialize its configuration, then it will work inside Neovim.

### Q2: Paste (Ctrl+P) doesn't work on Linux

**Solution:** Install clipboard support:

```bash
# Debian/Ubuntu
sudo apt install xclip

# Arch
yay -S xclip
```

### Q3: Neovim treesitter parsers fail to compile

**Solution:** Ensure `tree-sitter` CLI and `gcc/clang` are installed:

```bash
# macOS
brew install tree-sitter
xcode-select --install

# Arch
yay -S tree-sitter base-devel
```
