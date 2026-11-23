import { describe, expect, test } from "bun:test";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir } from "../src/append";
import { deniedBy, denyRule, denyRules, ignoredLines, mergeSources, modelFor, packageManagerCommand, parseSources, safeScript, scriptDenies, withWrappers } from "../src/sources";
import { claudeArgs } from "../src/spawn";
import { setup } from "./helpers";

describe("SOURCES layers", () => {
  test("deny entries per section, removal across layers; the old allow keys are ignored", () => {
    const base = "## all\n- deny: git stash\n- tools: Read\n## grill, verify (read only)\n- deny: git commit, gh pr view\n- bash: git log\n";
    const project = "## grill\n- !deny: gh pr view\n- deny: kubectl delete\n- mcp: context7\n";
    const src = mergeSources([base, project], ["grill", "all"]);
    expect(src.deny).toEqual(["git commit", "git stash", "kubectl delete"]);
    expect(mergeSources([base, project], ["verify"]).deny).toEqual(["git commit", "gh pr view"]);
    expect(Object.keys(src)).toEqual(["deny", "read", "write"]);
  });

  test("an unknown key is refused", () => {
    expect(() => parseSources("## all\n- tool: Read\n")).toThrow(/unknown key "tool"/);
  });

  test("a role section removes a deny that `all` added in the same layer", () => {
    const text = "## all\n- deny: gh pr edit\n## brief\n- !deny: gh pr edit\n";
    expect(mergeSources([text], ["exec", "all", "coordinator", "brief"]).deny).toEqual([]);
    expect(mergeSources([text], ["exec", "all", "implement"]).deny).toEqual(["gh pr edit"]);
  });

  test("old allow-key lines are listed as ignored, with their section", () => {
    expect(ignoredLines("## grill\n- mcp: dbhub\n- deny: x\n## exec\n- bash: gcx logs query\n- !tools: Read\n"))
      .toEqual(["## grill: - mcp: dbhub", "## exec: - bash: gcx logs query", "## exec: - !tools: Read"]);
  });

  test("deny values: command prefixes, tool rules, MCP servers, and connectors by name", () => {
    expect(["kubectl delete", "WebFetch", "Edit(/x/**)", "mcp__sentry", "claude.ai Sentry", "./scripts/x.sh"].map(denyRule))
      .toEqual(["Bash(kubectl delete:*)", "WebFetch", "Edit(/x/**)", "mcp__sentry", "mcp__claude_ai_Sentry", "Bash(./scripts/x.sh:*)"]);
    expect(denyRules(mergeSources(["## all\n- deny: gcloud run deploy\n"], ["all"]))).toEqual(["Bash(gcloud run deploy:*)"]);
  });
});

describe("deny floor", () => {
  test("covers the same rule and longer commands of a denied prefix", () => {
    const deny = ["Bash(git push:*)", "Edit(~/.claude/**)"];
    expect(deniedBy("Bash(git push:*)", deny)).toBe(true);
    expect(deniedBy("Bash(git push --force:*)", deny)).toBe(true);
    expect(deniedBy("Bash(git pushy:*)", deny)).toBe(false);
    expect(deniedBy("Edit(~/.claude/**)", deny)).toBe(true);
    expect(deniedBy("Bash(git log:*)", deny)).toBe(false);
  });

  test("an MCP server rule covers its tools; a tool rule covers only that tool", () => {
    const deny = ["mcp__claude_ai_Gmail", "mcp__sentry__*", "mcp__claude_ai_Slack__slack_send_message"];
    expect(deniedBy("mcp__claude_ai_Gmail__send", deny)).toBe(true);
    expect(deniedBy("mcp__sentry__update_issue", deny)).toBe(true);
    expect(deniedBy("mcp__claude_ai_Slack__slack_send_message", deny)).toBe(true);
    expect(deniedBy("mcp__claude_ai_Slack__slack_read_thread", deny)).toBe(false);
    expect(deniedBy("mcp__claude_ai_Gmail_Other__x", deny)).toBe(false);
  });

  test("agents get the floor, HARD_DENY, and the SOURCES denies; no allow list", () => {
    const { run } = setup({ sources: "## exec\n- deny: kubectl delete\n- bash: git push\n" });
    const { args } = claudeArgs(run, "exec", "implement", "u1", currentCycleDir(run));
    expect(args).not.toContain("--allowedTools");
    const denied = args.slice(args.indexOf("--disallowedTools") + 1, args.indexOf("--add-dir"));
    expect(denied).toEqual(expect.arrayContaining(["Bash(git push:*)", "Bash(git push --force:*)", "Bash(kubectl delete:*)"]));
  });

  test("only find-proof and implement load MCP servers; every other role starts with none", () => {
    const { run } = setup({ registry: { context7: { command: "c7" }, fff: { command: "fff" } } });
    const dir = currentCycleDir(run);
    const settings = (c: { args: string[] }) => JSON.parse(readFileSync(c.args[c.args.indexOf("--settings") + 1], "utf8"));
    const unit = claudeArgs(run, "exec", "implement", "u1", dir);
    expect(unit.args).not.toContain("--strict-mcp-config");
    expect(Object.keys(JSON.parse(readFileSync(unit.mcpConfig, "utf8")).mcpServers)).toEqual(["context7", "fff"]);
    expect(settings(unit).enableAllProjectMcpServers).toBe(true);
    const gate = claudeArgs(run, "exec", "check", "g1", dir);
    expect(gate.args).toContain("--strict-mcp-config");
    expect(JSON.parse(readFileSync(gate.mcpConfig, "utf8"))).toEqual({ mcpServers: {} });
    expect(settings(gate).enableAllProjectMcpServers).toBe(false);
  });
});

describe("repo scripts that reach outside", () => {
  test("package scripts, script files, and make targets with an outside word are denied; checks are not", () => {
    const { root } = setup();
    const dir = join(root, "scripted");
    mkdirSync(join(dir, "scripts"), { recursive: true });
    for (const name of ["gen", "check-coverage.sh", "trigger_setup_dev.py", "deploy.sh"]) writeFileSync(join(dir, "scripts", name), "#!/bin/sh\n");
    writeFileSync(join(dir, "package.json"), JSON.stringify({ scripts: { test: "x", "db:migrate": "y", "build:prod": "z" } }));
    writeFileSync(join(dir, "Makefile"), "test:\n\tgo test\ndeploy-prod:\n\tx\nVAR:=1\n");
    const d = scriptDenies(dir);
    expect(d).toEqual(expect.arrayContaining([
      "Bash(pnpm db:migrate:*)", "Bash(npm run db:migrate:*)", "Bash(pnpm run build:prod:*)",
      "Bash(./scripts/deploy.sh:*)", "Bash(scripts/deploy.sh:*)", "Bash(bash scripts/deploy.sh:*)", "Bash(python3 scripts/trigger_setup_dev.py:*)",
      "Bash(make deploy-prod:*)",
    ]));
    expect(d.some((r) => /gen|coverage|make test|pnpm test|npm run test/.test(r))).toBe(false);
    expect(safeScript("gen-proto.sh")).toBe(true);
    expect(safeScript("trigger_setup_dev.py")).toBe(false);
  });

  test("nothing to deny", () => {
    const { repo } = setup();
    expect(scriptDenies(repo)).toEqual([]);
  });

  test("a denied script is denied through pm as `pm run` and `pm`; pm test and an allowed pm run stay allowed", () => {
    const { root } = setup();
    const dir = join(root, "pm-denies");
    mkdirSync(dir, { recursive: true });
    writeFileSync(join(dir, "package.json"), JSON.stringify({ scripts: { test: "x", build: "y", deploy: "z" } }));
    const d = scriptDenies(dir);
    expect(d).toEqual(expect.arrayContaining(["Bash(pm run deploy:*)", "Bash(pm deploy:*)"]));
    expect(deniedBy("Bash(pm run deploy:*)", d)).toBe(true);
    expect(deniedBy("Bash(pm test:*)", d)).toBe(false);
    expect(deniedBy("Bash(pm run test:*)", d)).toBe(false);
    expect(deniedBy("Bash(pm run build:*)", d)).toBe(false);
  });
});

describe("package manager command for the brief task", () => {
  const withPath = (value: string, run: () => void) => {
    const old = process.env.PATH;
    process.env.PATH = value;
    try { run(); } finally { process.env.PATH = old; }
  };

  test("pm on the agent PATH wins over the lockfile", () => {
    const { root } = setup();
    const dir = join(root, "pm-on-path");
    mkdirSync(join(dir, "bin"), { recursive: true });
    writeFileSync(join(dir, "bin", "pm"), "#!/bin/sh\n");
    writeFileSync(join(dir, "pnpm-lock.yaml"), "");
    withPath(join(dir, "bin"), () => expect(packageManagerCommand(dir)).toBe("pm"));
  });

  test("with no pm on the PATH, the lockfile at the worktree root names the manager", () => {
    const { root } = setup();
    const empty = join(root, "no-pm-bin");
    mkdirSync(empty, { recursive: true });
    const cases: [string, string][] = [["bun.lock", "bun"], ["bun.lockb", "bun"], ["pnpm-lock.yaml", "pnpm"], ["yarn.lock", "yarn"], ["package-lock.json", "npm"]];
    withPath(empty, () => {
      for (const [file, manager] of cases) {
        const dir = join(root, `lock-${file}`);
        mkdirSync(dir, { recursive: true });
        writeFileSync(join(dir, file), "");
        expect(packageManagerCommand(dir)).toBe(manager);
      }
    });
  });

  test("with no pm and no lockfile, the result is null", () => {
    const { root } = setup();
    const empty = join(root, "no-lock-bin");
    const dir = join(root, "no-lockfile");
    mkdirSync(empty, { recursive: true });
    mkdirSync(dir, { recursive: true });
    withPath(empty, () => expect(packageManagerCommand(dir)).toBeNull());
  });
});

describe("models", () => {
  test("project overrides one role, default covers the rest", () => {
    const base = "- default: sonnet\n- asker: opus\n";
    expect(modelFor("asker", [base, "- asker: haiku\n"])).toBe("haiku");
    expect(modelFor("implement", [base])).toBe("sonnet");
    expect(() => modelFor("implement", ["- asker: opus\n"])).toThrow(/no model for role implement/);
  });
});

describe("claude argv", () => {
  test("bypass mode, no MCP server for a coordinator, state protection, and the order before the task", () => {
    const { run } = setup({ sources: "## grill\n- read: ~/.claude/plans\n" });
    const cycleDir = currentCycleDir(run);
    const { args, model } = claudeArgs(run, "grill", "route", "coord", cycleDir);
    expect(model).toBe("sonnet");
    expect(args.slice(0, 2)).toEqual(["--setting-sources", "user"]);
    expect(args).toContain("--strict-mcp-config"); // a route agent reads files only: no MCP server, no connector
    expect(args[args.indexOf("--permission-mode") + 1]).toBe("bypassPermissions");
    expect(args.slice(-2)).toEqual(["--model", "sonnet"]);
    expect(args).toContain(cycleDir); // a coordinator writes the whole cycle folder
    expect(args).toContain(run.dir);
    expect(args).toContain(`Edit(/${join(run.dir, "**/events.jsonl")})`);
    const cfg = JSON.parse(readFileSync(args[args.indexOf("--mcp-config") + 1], "utf8"));
    expect(cfg).toEqual({ mcpServers: {} });
    const settings = JSON.parse(readFileSync(args[args.indexOf("--settings") + 1], "utf8"));
    expect(settings).toMatchObject({ skipDangerousModePermissionPrompt: true, enableAllProjectMcpServers: false, permissions: { defaultMode: "bypassPermissions" } });
    expect(settings.permissions.deny).toContain("Bash(git push:*)");
  });

  test("agents start with the user's config: no plugin folder, no CLAUDE.md excludes, no subagents, no questions", () => {
    const { run } = setup();
    const { args } = claudeArgs(run, "exec", "implement", "u1", currentCycleDir(run));
    expect(args).not.toContain("--plugin-dir");
    const settings = JSON.parse(readFileSync(args[args.indexOf("--settings") + 1], "utf8"));
    expect(settings.claudeMdExcludes).toBeUndefined();
    expect(settings.permissions.deny).toEqual(expect.arrayContaining(["Agent", "Task", "AskUserQuestion"]));
  });

  test("an agent's Edit and Write tools cannot change the project's config.json", () => {
    const { run } = setup();
    const { args } = claudeArgs(run, "exec", "implement", "u1", currentCycleDir(run));
    const settings = JSON.parse(readFileSync(args[args.indexOf("--settings") + 1], "utf8"));
    const abs = (p: string) => `//${p.replace(/^\//, "")}`;
    expect(settings.permissions.deny).toContain(`Edit(${abs(join(run.main, ".forge", "config.json"))})`);
    expect(settings.permissions.deny).not.toContain(`Edit(${abs(join(run.dir, "setup.json"))})`);
  });

  test("a Bash deny rule also covers the command behind rtk", () => {
    expect(withWrappers(["Bash(git push:*)", "Edit(~/.claude/**)", "Bash(rtk gain:*)"])).toEqual(["Bash(git push:*)", "Edit(~/.claude/**)", "Bash(rtk gain:*)", "Bash(rtk git push:*)", "Bash(rtk proxy git push:*)"]);
    const { run } = setup();
    const { args } = claudeArgs(run, "exec", "implement", "u1", currentCycleDir(run));
    const denied = args.slice(args.indexOf("--disallowedTools") + 1, args.indexOf("--add-dir"));
    expect(denied).toEqual(expect.arrayContaining(["Bash(git push:*)", "Bash(rtk git push:*)", "Bash(rtk proxy git push:*)", "Bash(rtk git push --force:*)"]));
  });

  test("the brief role keeps Agent and Task (read-only search subagents); every other role denies them", () => {
    const { run } = setup();
    const dir = currentCycleDir(run);
    const denied = (role: string) => {
      const { args } = claudeArgs(run, "exec", role, "x1", dir);
      return args.slice(args.indexOf("--disallowedTools") + 1, args.indexOf("--add-dir"));
    };
    expect(denied("brief")).not.toEqual(expect.arrayContaining(["Agent", "Task"]));
    expect(denied("brief")).toContain("AskUserQuestion");
    expect(denied("implement")).toEqual(expect.arrayContaining(["Agent", "Task", "AskUserQuestion"]));
  });

  test("a role without a prompt file is refused", () => {
    const { run } = setup();
    expect(() => claudeArgs(run, "grill", "nobody", "c", currentCycleDir(run))).toThrow(/no role prompt/);
  });
});
