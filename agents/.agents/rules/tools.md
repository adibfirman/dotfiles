# Skills and tools

## General

- MANDATORY: when we dig into code (explore, read, trace, debug, review, or change code), call the `/technical` skill (`Skill(technical)`) first, before starting the work.
- Browser automation: do not run `playwright-cli` or the Claude in Chrome tools on your own. Ask me first, then run it through `coder`.
- Before the first `playwright-cli` command, read the vault skill `playwright-cli`.
- Save screenshots and videos from `playwright-cli` in `~/Downloads/playwright-cli`. Create the folder if it does not exist. Snapshots stay in `.playwright-cli/` in the project folder.
- Browser: always `playwright-cli attach --extension=chrome` (my Chrome, through the Playwright MCP Bridge extension) or `playwright-cli open --browser=chrome`. Never run `playwright-cli install-browser`, and never `open` without `--browser`. The bundled Chromium lags behind Chrome stable and runs without a sandbox. The env var `PLAYWRIGHT_MCP_PROFILE_DIR_NAME` picks the Chrome profile. Its value is in `~/.zshrc_secrets`. Until the shell restarts, pass it inline before `attach`. After `attach`, run every command with `-s=chrome`.
- Reuse the open browser session. Before a browser step, run `playwright-cli list`. When the `chrome` session is attached, run every command with `-s=chrome` and pick the existing tab with `tab-select`. Do not run `attach` again. Run `attach` only when no session is attached, and ask me first.
- Claude in Chrome: use its tools only when I started the session with `claude --chrome`. Ask me first, then run it through `coder`.
- For code search or go to definition, delegate to the `coder` subagent. It uses the fff tools.
- Use `pm` for the install, add, remove, and run commands of a JavaScript repo. It picks the package manager from the lockfile. Do not use it in place of `npx`, `pnpm dlx`, `yarn dlx`, or `bunx`.
- Never read or print a file that likely holds secrets, a private key, or a token, without my yes for that file. Read the tracked example file instead.
- React: do not use `useEffect` when another way works.

### herdr-app terminals (`hc`)

- My agents run in herdr-app. Its CLI is `hc` (herdr-core), not `herdr`.
- A pane id like `t7` or `t1g` is an `hc` terminal address. Never look it up with `herdr pane`.
- Before the first `hc` call in a session, run `hc --skill` and follow that manual.
- `$HC_TERMINAL_ID` is your own address.
- Permissions: `hc ls`, `hc get`, and `hc read` are read-only and run without asking. Run `hc send` and `hc keys` only when I ask to message a pane. Ask first before `hc kill`, `hc rm`, or `hc run`.

### Android emulator (`android-emu`)

- The Android emulator and the Android builds run on another `hc` machine. The CLI is `android-emu`.
- Before the first `android-emu` call in a session, run `android-emu --skill` and follow that manual.

### Docker (`homelab`)

- Shared dev containers (MySQL, Redis, RabbitMQ) run on the `hc` machine `homelab` under `~/dev-infra/compose.yml`, bound to `homelab`'s Tailscale IP.
- Manage them on `homelab` via `hc exec --on homelab`. Do not start Colima on the Mac unless a task is offline or needs local Mac folders mapped into a container.
- RabbitMQ uses `--profile rabbitmq`. Any new exposed port on `homelab` also needs a `ufw route allow in on tailscale0` rule.

## MCP Tool Usage

### GitHub

- When you detect a `github.com` URL (issues, PRs, repos, etc.), use the `gh` CLI to fetch information instead of web fetching.
- By default, use only **read-only** `gh` commands: `gh issue view`, `gh pr view`, `gh pr diff`, `gh pr checks`, `gh api`, `gh repo view`, etc.
- Before any `gh` command that creates, merges, closes, or changes something, ask me and wait for my yes.
- Exception: `gh pr edit` for a PR body runs through `coder` without asking "apply?" once you showed its full text in an earlier turn and my reply did not ask for changes.

### Grafana

- When I name Grafana or paste a Grafana URL, use the `gcx` CLI. Do not use the browser, `playwright-cli`, or WebFetch.
- A `gcx` read command is read-only. Run it without asking.
- Never pass `--insecure-log-http-payload`. It prints tokens into the chat.
- Save files from `snapshot`, `pull`, and `export` in the scratchpad folder.
- When `gcx` says it has no context, or returns 401, stop and ask me to run `! gcx login` and pick only the read capabilities.

### Context7 — Live Documentation

- When generating code that uses third-party libraries, ALWAYS use Context7 (`resolve-library-id` → `query-docs`) to fetch current documentation BEFORE writing the code. Do not rely on training data for API signatures, configuration options, or usage patterns.
- If Context7 has no docs for the library, use WebFetch to get the current docs from the internet.

#### When to Use

- Writing code that imports any third-party package
- Configuring frameworks (Next.js, Tailwind, Prisma, etc.)
- Debugging errors from external libraries
- Answering questions about library APIs or features

#### When NOT to Use

- Pure language syntax questions (TypeScript, JavaScript, Python, etc.)
- Project-specific business logic (use codebase search instead)
- Standard library / built-in APIs
