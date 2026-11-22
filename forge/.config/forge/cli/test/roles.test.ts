import { describe, expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { currentCycleDir } from "../src/append";
import { claudeArgs } from "../src/spawn";
import { setup } from "./helpers";

// The real forge home in dotfiles, not the temp one from setup().
const HOME = join(import.meta.dir, "..", "..");
const roles = readdirSync(join(HOME, "roles")).filter((f) => f.endsWith(".md") && !f.startsWith("_")).map((f) => f.replace(/\.md$/, ""));
const PHASE: Record<string, string> = {
  grill: "grill", "find-proof": "grill",
  "law-generate": "verify", "law-proof": "verify", triage: "verify",
  brief: "exec", implement: "exec", check: "exec", commit: "exec",
  route: "done",
};

describe("real role files", () => {
  test("every role has a phase here and a model in models.md", () => {
    const models = readFileSync(join(HOME, "models.md"), "utf8");
    expect(roles.sort()).toEqual(Object.keys(PHASE).sort());
    for (const r of roles) expect(models).toMatch(new RegExp(`^- ${r}: `, "m"));
  });

  test.each(roles)("%s: builds flags from the real SOURCES, deny floor, and prompt parts", (role) => {
    const { run } = setup();
    process.env.FORGE_HOME = HOME;
    process.env.FORGE_MCP_REGISTRY = join(HOME, "..", "..", "..", "claude", ".claude", "mcp-servers.json");
    const { args } = claudeArgs(run, PHASE[role], role, `${role}-1`, currentCycleDir(run));
    const prompt = readFileSync(args[args.indexOf("--append-system-prompt-file") + 1], "utf8");
    expect(prompt).toContain("# forge agent: shared rules");
    expect(prompt.includes("# forge coordinator: shared protocol")).toBe(false);
    expect(args[args.indexOf("--permission-mode") + 1]).toBe("bypassPermissions");
    const denied = args.slice(args.indexOf("--disallowedTools") + 1, args.indexOf("--add-dir"));
    expect(denied).toEqual(expect.arrayContaining(["Bash(git push:*)", "Bash(git push --force:*)", "Bash(sudo:*)", "Bash(git checkout:*)", "mcp__claude_ai_Slack__slack_send_message", "mcp__claude_ai_Atlassian__createJiraIssue", "Bash(forge remove:*)"]));
    // Read tools of Slack and Atlassian run; no role may edit a PR.
    expect(denied).not.toContain("mcp__claude_ai_Slack");
    expect(denied).not.toContain("mcp__claude_ai_Atlassian");
    expect(denied.includes("Bash(gh pr edit:*)")).toBe(true);
    // Every role but commit denies git commit; implement changes files and never commits.
    expect(denied.includes("Bash(git commit:*)")).toBe(role !== "commit");
  });
});
