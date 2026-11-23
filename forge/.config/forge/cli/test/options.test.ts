import { expect, test } from "bun:test";
import { appendFileSync, chmodSync, existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { assertClean, followup, followups, grillMode, removeRun, startCoordinator } from "../src/agents";
import { entries, rename, runs } from "../src/registry";
import { CHAT_DENY, chatArgs, openChat } from "../src/chat";
import { projectGrill, projectGrillRounds, setGrillRounds, setModels, setRunDefault, settings } from "../src/config";
import { init, setRunOptions } from "../src/init";
import { main } from "../src/main";
import { runMeta, runOptions } from "../src/repos";
import { status } from "../src/status";
import { add, hcCalls, setup, toExec } from "./helpers";

const quiet = async <T>(fn: () => T | Promise<T>): Promise<T> => {
  const log = console.log, err = console.error;
  console.log = console.error = () => {};
  try { return await fn(); } finally { console.log = log; console.error = err; }
};

test("fable is a model", () => {
  const env = setup();
  setModels(env.repo, ["implement=fable"]);
  expect(settings(env.repo).models.implement).toEqual({ value: "fable", from: "project" });
  expect(() => setModels(env.repo, ["implement=gpt"])).toThrow("fable, opus, sonnet, haiku, or default");
});

test("grill: the repo default is auto; the dialog's pick is kept", () => {
  const env = setup();
  expect(projectGrill(env.repo)).toBe("auto");
  expect(settings(env.repo).grill).toEqual({ value: "auto", from: "default" });
  setRunDefault(env.repo, "grill", "me");
  expect(settings(env.repo).grill).toEqual({ value: "me", from: "project" });
  expect(() => setRunDefault(env.repo, "grill", "some")).toThrow("auto, me");
});

test("grill rounds: the default is 3; a set value is read back; only whole numbers from 1 to 10 are kept", () => {
  const env = setup();
  expect(projectGrillRounds(env.repo)).toBe(3);
  setGrillRounds(env.repo, 5);
  expect(projectGrillRounds(env.repo)).toBe(5);
  for (const bad of [0, 11, 2.5]) expect(() => setGrillRounds(env.repo, bad)).toThrow("grill-rounds must be 1 to 10");
  expect(projectGrillRounds(env.repo)).toBe(5);
});


test("a run made before the option grills with agents and 3 rounds; setRunOptions sets the grill mode", () => {
  const env = setup();
  expect(runOptions(env.run)).toEqual({ grill: "auto", grillRounds: 3 });
  setRunOptions(env.run, "me");
  expect(runOptions(env.run)).toEqual({ grill: "me", grillRounds: 3 });
  expect(status(env.run)).toMatchObject({ grill: "me", chat: null });
  expect(() => setRunOptions(env.run, "you")).toThrow("--grill must be");
});

test("forge init takes --grill, else the repo's default", async () => {
  const env = setup();
  const ctx = join(env.root, "two.md");
  writeFileSync(ctx, "---\nbranch: none\n---\nAnother thing.\n");
  setRunDefault(env.repo, "grill", "me");
  const cwd = process.cwd();
  process.chdir(env.repo);
  try {
    expect(await quiet(() => main(["init", ctx]))).toBe(0);
  } finally {
    process.chdir(cwd);
  }
  const meta = JSON.parse(readFileSync(join(env.repo, ".forge", "tickets", "local-two", "run.json"), "utf8"));
  expect(meta.grill).toBe("me");
});

/** A fake herdr: makes the worktree at FAKE_HERDR_WT on the branch, from the base, as herdr does. */
function fakeHerdr(root: string): string {
  const fake = join(root, "fake-herdr");
  writeFileSync(fake, [
    "#!/bin/sh",
    'cwd=""; branch=""; base=""',
    "while [ $# -gt 0 ]; do",
    '  case "$1" in --cwd) cwd="$2"; shift;; --branch) branch="$2"; shift;; --base) base="$2"; shift;; esac',
    "  shift",
    "done",
    'exec git -C "$cwd" worktree add -q -b "$branch" "$FAKE_HERDR_WT" "$base"',
  ].join("\n") + "\n");
  chmodSync(fake, 0o755);
  return fake;
}

test("init: a branch name with a slash names the run by its slug and makes the worktree on that branch", () => {
  const env = setup();
  const wt = join(env.root, "wt-slash");
  const before = { herdr: process.env.FORGE_HERDR, wt: process.env.FAKE_HERDR_WT };
  process.env.FORGE_HERDR = fakeHerdr(env.root);
  process.env.FAKE_HERDR_WT = wt;
  try {
    const ctx = join(env.root, "slash.md");
    writeFileSync(ctx, "---\nbranch: feat/ABC-9\n---\nSlash.\n");
    const run = init(ctx, env.repo, 4);
    expect(run.ticket).toBe("feat-abc-9");
    expect(run.worktree).toBe(wt);
    expect(runMeta(run).branch).toBe("feat/ABC-9");
    expect(runMeta(run).madeWorktree).toBe(true);
  } finally {
    if (before.herdr === undefined) delete process.env.FORGE_HERDR;
    else process.env.FORGE_HERDR = before.herdr;
    if (before.wt === undefined) delete process.env.FAKE_HERDR_WT;
    else process.env.FAKE_HERDR_WT = before.wt;
  }
});

test("init: a branch name git does not accept is refused, and a ticket: line is refused", () => {
  const env = setup();
  const ctx = join(env.root, "bad.md");
  writeFileSync(ctx, "---\nbranch: feat/bad..name\n---\nBad.\n");
  expect(() => init(ctx, env.repo, 4)).toThrow("is not a valid git branch name");
  writeFileSync(ctx, "---\nticket: ABC-1\n---\nOld.\n");
  expect(() => init(ctx, env.repo, 4)).toThrow("use branch: <name> in the front matter");
});

test("init: branch none runs on the current checkout under a local id", () => {
  const env = setup();
  const ctx = join(env.root, "plain.md");
  writeFileSync(ctx, "---\nbranch: none\n---\nPlain.\n");
  const run = init(ctx, env.repo, 4);
  expect(run.ticket).toBe("local-plain");
  expect(run.worktree).toBe(env.repo);
  expect(runMeta(run).branch).toBeNull();
});

/** Point FORGE_HERDR at the fake herdr, which makes the worktree at wt. Returns the function that puts the env back. */
function herdrFor(root: string, wt: string): () => void {
  const saved = { herdr: process.env.FORGE_HERDR, wt: process.env.FAKE_HERDR_WT };
  process.env.FORGE_HERDR = fakeHerdr(root);
  process.env.FAKE_HERDR_WT = wt;
  return () => {
    if (saved.herdr === undefined) delete process.env.FORGE_HERDR;
    else process.env.FORGE_HERDR = saved.herdr;
    if (saved.wt === undefined) delete process.env.FAKE_HERDR_WT;
    else process.env.FAKE_HERDR_WT = saved.wt;
  };
}

/** Run main with the console captured: the exit code, and what it printed to stderr. */
async function runMain(argv: string[]): Promise<{ code: number; err: string }> {
  const log = console.log, err = console.error;
  let text = "";
  console.log = () => {};
  console.error = (...a: unknown[]) => {
    text += `${a.join(" ")}\n`;
  };
  try {
    return { code: await main(argv), err: text };
  } finally {
    console.log = log;
    console.error = err;
  }
}

test("init: every refusal from the name or the base comes before the worktree, and makes none", () => {
  const env = setup();
  const wt = join(env.root, "wt-refused");
  const restore = herdrFor(env.root, wt);
  try {
    const ctx = join(env.root, "refused.md");
    const cases: [string, RegExp][] = [
      ["---\nbranch: feat/x-1\nbase: -evil\n---\nX.\n", /starts with -/],
      [`---\nbranch: feat/${"a".repeat(90)}\n---\nLong.\n`, /the branch name is too long for a run name/],
      ["---\nbranch: _\n---\nEmpty.\n", /gives an empty run id/],
    ];
    for (const [text, msg] of cases) {
      writeFileSync(ctx, text);
      expect(() => init(ctx, env.repo, 4)).toThrow(msg);
      expect(existsSync(wt)).toBe(false);
    }
  } finally {
    restore();
  }
});

test("init: a run folder that exists refuses before the worktree, and the message names the branch that made it", () => {
  const env = setup();
  const wt = join(env.root, "wt-dup");
  const restore = herdrFor(env.root, wt);
  try {
    const first = join(env.root, "dup-1.md");
    writeFileSync(first, "---\nbranch: feat/dup\n---\nFirst.\n");
    expect(init(first, env.repo, 4).ticket).toBe("feat-dup");
    const made = join(env.root, "wt-dup-second");
    process.env.FAKE_HERDR_WT = made;
    const second = join(env.root, "dup-2.md");
    writeFileSync(second, "---\nbranch: FEAT-DUP\n---\nSecond.\n");
    expect(() => init(second, env.repo, 4)).toThrow('forge run feat-dup exists already, made from branch "feat/dup"');
    expect(existsSync(made)).toBe(false);
  } finally {
    restore();
  }
});

test("init: a failure after the worktree removes the worktree this start made, then refuses with the cause", () => {
  const env = setup();
  const wt = join(env.root, "wt-rollback");
  const restore = herdrFor(env.root, wt);
  const savedRegistry = process.env.FORGE_REGISTRY;
  try {
    // A registry that is a folder: the register step fails after the worktree is made.
    const regDir = join(env.root, "registry-is-a-folder");
    mkdirSync(regDir);
    process.env.FORGE_REGISTRY = regDir;
    const ctx = join(env.root, "rollback.md");
    writeFileSync(ctx, "---\nbranch: feat/rollback\n---\nRollback.\n");
    expect(() => init(ctx, env.repo, 4)).toThrow("EISDIR");
    expect(existsSync(wt)).toBe(false);
    expect(existsSync(join(env.repo, ".forge", "tickets", "feat-rollback"))).toBe(false);
  } finally {
    restore();
    if (savedRegistry === undefined) delete process.env.FORGE_REGISTRY;
    else process.env.FORGE_REGISTRY = savedRegistry;
  }
});

test("forge init: a bad --grill is refused before the worktree is made", async () => {
  const env = setup();
  const wt = join(env.root, "wt-grill");
  const restore = herdrFor(env.root, wt);
  const ctx = join(env.root, "grill-bad.md");
  writeFileSync(ctx, "---\nbranch: feat/grill-bad\n---\nGrill.\n");
  const cwd = process.cwd();
  process.chdir(env.repo);
  try {
    const r = await runMain(["init", ctx, "--grill", "you"]);
    expect(r.code).toBe(1);
    expect(r.err).toContain("--grill must be auto or me");
    expect(existsSync(wt)).toBe(false);
  } finally {
    process.chdir(cwd);
    restore();
  }
});

test("an agent's shell cannot run init, close, register, rename, or chat; a chat message cannot start with -", async () => {
  const env = setup();
  const ctx = join(env.root, "agent-shell.md");
  writeFileSync(ctx, "---\nbranch: none\n---\nAgent.\n");
  process.env.FORGE_NODE = "impl-01-a";
  try {
    for (const argv of [["init", ctx], ["close", "drive-1"], ["register"], ["rename", "x"], ["chat"], ["chat", "--open"]]) {
      const r = await runMain([...argv, "--run", env.run.dir]);
      expect(r.code).toBe(1);
      expect(r.err).toContain("an agent cannot");
    }
  } finally {
    delete process.env.FORGE_NODE;
  }
});

test("forge chat --open --message: a message that starts with - is refused", async () => {
  const env = setup();
  const r = await runMain(["chat", "--open", "--message", "-x", "--run", env.run.dir]);
  expect(r.code).toBe(1);
  expect(r.err).toContain("cannot start with -");
});

test("with me: the run's grill mode is me; the driver is the program forge drive", () => {
  const env = setup();
  expect(grillMode(env.run)).toBe("auto");
  setRunOptions(env.run, "me");
  expect(grillMode(env.run)).toBe("me");
  const c = startCoordinator(env.run);
  expect(c.role).toBe("drive");
  expect(c.id).toBe("drive-1");
});

test("chat: the user's own claude with the run brief, only forge internals blocked, one session resumed", () => {
  const env = setup();
  const claudeDir = join(env.root, "claude-home");
  process.env.CLAUDE_CONFIG_DIR = claudeDir;
  writeFileSync(join(env.home, "roles", "_chat.md"), "You are the chat.\n");
  try {
    const a = chatArgs(env.run);
    expect(a.args[0]).toBe("--session-id");
    expect(a.args).not.toContain("--setting-sources");
    expect(a.args).not.toContain("--strict-mcp-config");
    expect(CHAT_DENY).toEqual(["Bash(forge append:*)", "Bash(forge spawn:*)", "Bash(forge coord:*)", "Bash(forge reconcile:*)"]);
    const brief = readFileSync(a.args[a.args.indexOf("--append-system-prompt-file") + 1], "utf8");
    expect(brief).toContain("You are the chat.");
    expect(brief).toContain(`Run folder: ${env.run.dir}`);
    const settingsFile = a.args[a.args.indexOf("--settings") + 1];
    expect(JSON.parse(readFileSync(settingsFile, "utf8")).env.FORGE_RUN).toBe(env.run.dir);
    expect(a.cwd).toBe(env.run.worktree);
    expect(chatArgs(env.run).session).toBe(a.session);
    mkdirSync(join(claudeDir, "projects", "some-folder"), { recursive: true });
    writeFileSync(join(claudeDir, "projects", "some-folder", `${a.session}.jsonl`), "{}\n");
    expect(chatArgs(env.run).args.slice(0, 2)).toEqual(["--resume", a.session]);
  } finally {
    delete process.env.CLAUDE_CONFIG_DIR;
  }
});

test("chat --open: its own labeled terminal, kept in run.json, reused while live; --message is its next prompt", () => {
  const env = setup();
  const first = openChat(env.run, "PR #3: read inbox/pr-3.md");
  expect(first.reused).toBe(false);
  const run = hcCalls(env).filter((c) => c[0] === "run").pop()!;
  const flags = run.slice(0, run.indexOf("claude"));
  expect(flags).toEqual(expect.arrayContaining(["--label", "forge=local-task/chat", "--outlive-parent", "--no-notify"]));
  expect(flags).not.toContain("--parent");
  expect(run[run.length - 1]).toBe("PR #3: read inbox/pr-3.md");
  expect(runMeta(env.run).chat).toEqual({ session: first.session, terminal: first.terminal });
  expect(openChat(env.run, "again")).toEqual({ ...first, reused: true });
  expect(hcCalls(env).some((c) => c[0] === "send" && c[1] === first.terminal && c[2] === "again")).toBe(true);
  // Ended: a new terminal, the same conversation.
  appendFileSync(env.log + ".dead", `${first.terminal}\n`);
  const again = openChat(env.run);
  expect([again.reused, again.session]).toEqual([false, first.session]);
});

test("followup: refused while the worktree has changes not committed (not for a coordinator's own)", async () => {
  const env = setup();
  writeFileSync(join(env.repo, "edit.txt"), "by hand\n");
  expect(() => assertClean(env.run)).toThrow(/commit or stash first.*edit\.txt/);
  expect(await quiet(() => main(["followup", "fix it", "--run", env.run.dir]))).toBe(1);
  expect(followups(env.run)).toEqual([]);
  process.env.FORGE_NODE = "impl-01-a";
  try {
    expect(() => assertClean(env.run)).not.toThrow();
  } finally {
    delete process.env.FORGE_NODE;
  }
});

test("followup --grill: the cycle it opens grills that way; without it the run's mode applies", () => {
  const env = setup();
  expect(() => followup(env.run, "x", "user", "you")).toThrow("--grill must be auto or me");
  toExec(env.run);
  add(env.run, "phase_done");
  const r = followup(env.run, "redo the design with me", "user", "me");
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "redo", reason: "follow-up", followup: r.id });
  expect(grillMode(env.run)).toBe("me");
  toExec(env.run);
  add(env.run, "phase_done");
  const r2 = followup(env.run, "small thing", "user");
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "small", reason: "follow-up", followup: r2.id });
  expect(grillMode(env.run)).toBe("auto");
});

test("a follow-up runs in auto even when the run and the workspace say me; --grill me gives me; the first cycle keeps the run's mode", () => {
  const env = setup();
  setRunDefault(env.repo, "grill", "me");
  setRunOptions(env.run, "me");
  expect(grillMode(env.run)).toBe("me");
  toExec(env.run);
  add(env.run, "phase_done");
  const r = followup(env.run, "small thing", "user");
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "small", reason: "follow-up", followup: r.id });
  expect(grillMode(env.run)).toBe("auto");
  toExec(env.run);
  add(env.run, "phase_done");
  const r2 = followup(env.run, "ask me the questions", "user", "me");
  add(env.run, "cycle_open", undefined, { start: "grill", slug: "ask", reason: "follow-up", followup: r2.id });
  expect(grillMode(env.run)).toBe("me");
});

test("rename and progress: the list shows the new title, blocked nodes, and finished waves", () => {
  const env = setup();
  expect(rename(env.run.dir, "  New   name ")).toEqual({ dir: env.run.dir, title: "New name" });
  expect(entries().find((e) => e.dir === env.run.dir)!.title).toBe("New name");
  expect(() => rename(env.run.dir, " ")).toThrow("empty");
  toExec(env.run);
  add(env.run, "node_add", "impl-01-a", { role: "implement", wave: 1 });
  add(env.run, "node_start", "impl-01-a");
  add(env.run, "node_done", "impl-01-a");
  add(env.run, "node_add", "impl-02-b", { role: "implement", wave: 2 });
  const f = runs().find((x) => x.dir === env.run.dir)!;
  expect(f.progress.committed).toEqual([1]);
  expect(f.blocked).toEqual([]);
});

test("remove: deletes the run folder and the ticket worktree forge made, keeps its branch; skips a worktree with changes not committed", () => {
  const { spawnSync } = require("node:child_process");
  const { existsSync } = require("node:fs");
  const { updateMeta } = require("../src/repos");
  const { removeRun } = require("../src/agents");
  const withWorktree = () => {
    const env = setup();
    const wt = join(env.root, "wt-abc");
    spawnSync("git", ["worktree", "add", "-q", "-b", "feat/ABC-1", wt], { cwd: env.repo });
    updateMeta(env.run, { branch: "feat/ABC-1", worktree: wt, madeWorktree: true });
    return { env, wt };
  };
  const dirty = withWorktree();
  writeFileSync(join(dirty.wt, "half.txt"), "not committed\n");
  const r1 = removeRun(dirty.env.run);
  expect(r1.worktrees.removed).toEqual([]);
  expect(r1.worktrees.skipped.map((s: any) => s.path)).toEqual([dirty.wt]);
  expect(existsSync(dirty.wt)).toBe(true);
  expect(existsSync(dirty.env.run.dir)).toBe(false);
  const clean = withWorktree();
  const r2 = removeRun(clean.env.run);
  expect(r2.worktrees.removed).toEqual([clean.wt]);
  expect(spawnSync("git", ["branch", "--list", "feat/ABC-1"], { cwd: clean.env.repo, encoding: "utf8" }).stdout).toContain("feat/ABC-1");
  expect(existsSync(clean.env.run.dir)).toBe(false);
});

test("remove: a run started with --here in a worktree forge did not make keeps that worktree", () => {
  const env = setup();
  const wt = join(env.root, "user-wt");
  spawnSync("git", ["worktree", "add", "-q", "-b", "feat/ABC-5", wt], { cwd: env.repo });
  const ctx = join(env.root, "here.md");
  writeFileSync(ctx, "---\nbranch: feat/ABC-5\n---\nHere.\n");
  const run = init(ctx, wt, 4, true);
  expect(run.worktree).toBe(wt);
  expect(runMeta(run).madeWorktree).toBe(false);
  const r = removeRun(run);
  expect(r.worktrees.removed).toEqual([]);
  expect(r.worktrees.skipped).toEqual([{ path: wt, reason: "not made by forge" }]);
  expect(existsSync(wt)).toBe(true);
});

test("remove: a ticket worktree forge made is removed", () => {
  const env = setup();
  const wt = join(env.root, "herdr-wt");
  // A fake herdr: makes the worktree at FAKE_HERDR_WT, on the branch, from the base, as herdr does.
  const fake = join(env.root, "fake-herdr");
  writeFileSync(fake, [
    "#!/bin/sh",
    'cwd=""; branch=""; base=""',
    "while [ $# -gt 0 ]; do",
    '  case "$1" in --cwd) cwd="$2"; shift;; --branch) branch="$2"; shift;; --base) base="$2"; shift;; esac',
    "  shift",
    "done",
    'exec git -C "$cwd" worktree add -q -b "$branch" "$FAKE_HERDR_WT" "$base"',
  ].join("\n") + "\n");
  chmodSync(fake, 0o755);
  const before = { herdr: process.env.FORGE_HERDR, wt: process.env.FAKE_HERDR_WT };
  process.env.FORGE_HERDR = fake;
  process.env.FAKE_HERDR_WT = wt;
  try {
    const ctx = join(env.root, "made.md");
    writeFileSync(ctx, "---\nbranch: feat/ABC-7\n---\nMade.\n");
    const run = init(ctx, env.repo, 4);
    expect(run.worktree).toBe(wt);
    expect(runMeta(run).madeWorktree).toBe(true);
    const r = removeRun(run);
    expect(r.worktrees.removed).toEqual([wt]);
    expect(existsSync(wt)).toBe(false);
  } finally {
    if (before.herdr === undefined) delete process.env.FORGE_HERDR;
    else process.env.FORGE_HERDR = before.herdr;
    if (before.wt === undefined) delete process.env.FAKE_HERDR_WT;
    else process.env.FAKE_HERDR_WT = before.wt;
  }
});

test("an old setup triage still marked running does not make the run busy: the step is STOPPED after a blocked comment", () => {
  const env = setup();
  add(env.run, "node_add", "triage-setup-1", { role: "triage", target: "setup" });
  add(env.run, "node_start", "triage-setup-1");
  add(env.run, "comment", undefined, { text: "blocked: the run stopped" });
  expect(status(env.run)).toMatchObject({ running: 0, step: "STOPPED" });
});
