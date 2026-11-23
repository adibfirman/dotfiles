import { describe, expect, test } from "bun:test";
import { existsSync, mkdirSync, mkdtempSync, realpathSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";
import { findRun } from "../src/append";
import { init } from "../src/init";
import { addRepos, branchRepos, childRepos, removeWorktrees } from "../src/repos";
import { allowedFor, spawnNode } from "../src/spawn";
import { status } from "../src/status";
import { runs } from "../src/registry";
import { add, hcCalls, setup, toExec } from "./helpers";

const g = (cwd: string, ...args: string[]) => {
  const r = spawnSync("git", ["-c", "user.email=t@t", "-c", "user.name=t", ...args], { cwd, encoding: "utf8" });
  if (r.status !== 0) throw new Error(`git ${args.join(" ")}: ${r.stderr}`);
  return r.stdout.trim();
};

/** A workspace root (not git) with repos, each pushed to its own bare origin with a default branch. */
function workspace(repos: Record<string, string>) {
  const env = setup(); // forge home, fake hc, registry
  const root = realpathSync(mkdtempSync(join(tmpdir(), "forge-ws-")));
  for (const [name, base] of Object.entries(repos)) {
    const bare = join(root, `.origins/${name}.git`);
    mkdirSync(bare, { recursive: true });
    g(bare, "init", "-q", "--bare", "-b", base);
    const path = join(root, name);
    mkdirSync(path);
    g(path, "init", "-q", "-b", base);
    writeFileSync(join(path, "README.md"), `# ${name}\n`);
    g(path, "add", "-A");
    g(path, "commit", "-q", "-m", "init");
    g(path, "remote", "add", "origin", bare);
    g(path, "push", "-q", "origin", base);
    g(path, "remote", "set-head", "origin", base);
    g(path, "checkout", "-q", "-b", "my-own-work"); // the user's checkout is elsewhere; forge must not touch it
  }
  mkdirSync(join(root, "loose-folder"));
  const ctx = join(root, "ctx.md");
  writeFileSync(ctx, "---\nbranch: fix/ABC-42\n---\n# Cross-repo change\n");
  return { env, root, ctx };
}

describe("workspace mode", () => {
  test("a root with repos starts a workspace run at its own .forge/", () => {
    const { root, ctx } = workspace({ api: "develop", web: "main" });
    expect(childRepos(root)).toEqual(["api", "web"]);
    const run = init(ctx, root);
    expect(run.dir).toBe(join(root, ".forge", "tickets", "fix-abc-42"));
    expect(status(run)).toMatchObject({ mode: "workspace", repos: [] });
    expect(findRun(undefined, root).dir).toBe(run.dir); // found from the root with no git
  });

  test("a root without repos is refused with a hint", () => {
    const env = setup();
    const root = realpathSync(mkdtempSync(join(tmpdir(), "forge-empty-")));
    writeFileSync(join(root, "c.md"), "---\nbranch: none\n---\nx\n");
    expect(() => init(join(root, "c.md"), root)).toThrow(/holds no git repos. Run git init/);
  });

  test("repo add: base from origin/HEAD, detached worktree at origin/<base>, checkout untouched", () => {
    const { root, ctx } = workspace({ api: "develop", web: "main" });
    const run = init(ctx, root);
    const added = addRepos(run, ["api", "web"]);
    expect(added.map((r) => [r.name, r.base])).toEqual([["api", "develop"], ["web", "main"]]);
    const wt = join(root, "worktrees", "fix-abc-42", "api");
    expect(existsSync(join(wt, "README.md"))).toBe(true);
    expect(g(wt, "rev-parse", "--abbrev-ref", "HEAD")).toBe("HEAD"); // detached
    expect(g(join(root, "api"), "rev-parse", "--abbrev-ref", "HEAD")).toBe("my-own-work");
    expect(addRepos(run, ["api"])).toEqual([]); // already in the run
    expect(() => addRepos(run, ["loose-folder"])).toThrow(/not a git repo/);
    expect(runs().find((r) => r.dir === run.dir)?.repos?.map((r: any) => r.name)).toEqual(["api", "web"]);
  });

  test("repo add with a base override", () => {
    const { root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    g(join(root, "api"), "push", "-q", "origin", "my-own-work:main");
    expect(addRepos(run, ["api@main"])[0].base).toBe("main");
  });

  test("repo branch: <type>/<ticket> from the newest origin/<base>", () => {
    const { root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    addRepos(run, ["api"]);
    // someone pushes to develop after grill read it
    const other = join(root, "other");
    g(root, "clone", "-q", "-b", "develop", join(root, ".origins/api.git"), other);
    writeFileSync(join(other, "NEW.md"), "new\n");
    g(other, "add", "-A");
    g(other, "commit", "-q", "-m", "newer");
    g(other, "push", "-q", "origin", "develop");
    const [r] = branchRepos(run);
    expect(r.branch).toBe("fix/ABC-42");
    expect(g(r.worktree, "rev-parse", "--abbrev-ref", "HEAD")).toBe("fix/ABC-42");
    expect(existsSync(join(r.worktree, "NEW.md"))).toBe(true);
    // No upstream: tracking origin/develop would make a plain push aim at the base branch.
    expect(spawnSync("git", ["rev-parse", "--abbrev-ref", "@{upstream}"], { cwd: r.worktree }).status).not.toBe(0);
  });

  test("an implement node runs in its repo's worktree", () => {
    const { env, root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    addRepos(run, ["api"]);
    toExec(run);
    add(run, "node_add", "u-api", { wave: 100, files: ["api/src/a.ts"], repo: "api", role: "implement" });
    spawnNode(run, "implement","u-api", "change api");
    const call = hcCalls(env).find((c) => c[0] === "run")!;
    expect(call[call.indexOf("--cwd") + 1]).toBe(join(root, "worktrees", "fix-abc-42", "api"));
  });

  test("a workspace run with one repo: a node with no repo works in that repo", () => {
    const { env, root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    addRepos(run, ["api"]);
    toExec(run);
    add(run, "node_add", "u-solo", { wave: 100, files: ["api/src/a.ts"], role: "implement" });
    spawnNode(run, "implement", "u-solo", "change api");
    const call = hcCalls(env).find((c) => c[0] === "run")!;
    expect(call[call.indexOf("--cwd") + 1]).toBe(join(root, "worktrees", "fix-abc-42", "api"));
  });

  test("a workspace run with one repo: the deny rules of a node with no repo come from that repo", () => {
    const { root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    addRepos(run, ["api"]);
    toExec(run);
    // The repo's own script: scriptDenies reads it from the folder the node works in.
    writeFileSync(join(root, "worktrees", "fix-abc-42", "api", "package.json"), JSON.stringify({ scripts: { deploy: "echo x" } }));
    add(run, "node_add", "u-solo", { wave: 100, files: ["api/src/a.ts"], role: "implement" });
    expect(allowedFor(run, "u-solo", "npm run deploy")).toMatchObject({ allowed: false, deniedBy: "Bash(npm run deploy:*)" });
  });

  test("a workspace run with one repo: a grill node with no repo works at the workspace root", () => {
    const { env, root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    addRepos(run, ["api"]);
    toExec(run);
    add(run, "node_add", "g-solo", { wave: 100, role: "grill" });
    spawnNode(run, "grill", "g-solo", "ask");
    const call = hcCalls(env).find((c) => c[0] === "run")!;
    expect(call[call.indexOf("--cwd") + 1]).toBe(root);
  });

  test("a workspace run with one repo: the root's scripts and the repo's scripts are denied for a node with no repo", () => {
    const { root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    addRepos(run, ["api"]);
    toExec(run);
    writeFileSync(join(root, "package.json"), JSON.stringify({ scripts: { deploy: "echo x" } }));
    writeFileSync(join(root, "worktrees", "fix-abc-42", "api", "package.json"), JSON.stringify({ scripts: { release: "echo x" } }));
    add(run, "node_add", "u-both", { wave: 100, files: ["api/src/a.ts"], role: "implement" });
    expect(allowedFor(run, "u-both", "npm run deploy")).toMatchObject({ allowed: false, deniedBy: "Bash(npm run deploy:*)" });
    expect(allowedFor(run, "u-both", "npm run release")).toMatchObject({ allowed: false, deniedBy: "Bash(npm run release:*)" });
  });

  test("a workspace run with two repos: a node with no repo is still refused", () => {
    const { root, ctx } = workspace({ api: "develop", web: "main" });
    const run = init(ctx, root);
    addRepos(run, ["api", "web"]);
    toExec(run);
    add(run, "node_add", "u-none", { wave: 100, files: ["x"], role: "implement" });
    expect(() => spawnNode(run, "implement", "u-none", "x")).toThrow("in a workspace run, a implement node needs data.repo (one repo per node)");
    add(run, "node_add", "c-none", { wave: 100, role: "check" });
    expect(() => spawnNode(run, "check", "c-none", "x")).toThrow("in a workspace run, a check node needs data.repo (one repo per node)");
  });

  test("a workspace run with no repo worktree: an implement node with no repo is refused with a hint", () => {
    const { root, ctx } = workspace({ api: "develop" });
    const run = init(ctx, root);
    toExec(run);
    add(run, "node_add", "u-empty", { wave: 100, files: ["x"], role: "implement" });
    expect(() => spawnNode(run, "implement", "u-empty", "x")).toThrow("in a workspace run, a implement node needs a repo worktree: this run has none (forge repo add <name>)");
  });

  test("units of two repos may use the same relative path (files carry the repo)", () => {
    const { root, ctx } = workspace({ api: "develop", web: "main" });
    const run = init(ctx, root);
    toExec(run);
    add(run, "node_add", "u-api", { wave: 100, files: ["api/src/index.ts"], repo: "api" });
    add(run, "node_add", "u-web", { wave: 100, files: ["web/src/index.ts"], repo: "web" });
    expect(() => add(run, "node_add", "u-api2", { wave: 100, files: ["api/src/index.ts"], repo: "api" })).toThrow(/both change/);
  });

  test("remove: a repo worktree forge made is removed; one that was there before the add is kept", () => {
    const { root, ctx } = workspace({ api: "develop", web: "main" });
    const run = init(ctx, root);
    mkdirSync(join(root, "worktrees", "fix-abc-42", "web"), { recursive: true }); // already there: forge does not add it
    const added = addRepos(run, ["api", "web"]);
    expect(added.map((r) => r.madeWorktree)).toEqual([true, false]);
    const r = removeWorktrees(run);
    expect(r.removed).toEqual([join(root, "worktrees", "fix-abc-42", "api")]);
    expect(r.skipped).toEqual([{ path: join(root, "worktrees", "fix-abc-42", "web"), reason: "not made by forge" }]);
    expect(existsSync(join(root, "worktrees", "fix-abc-42", "web"))).toBe(true);
  });
});
