import test from "node:test";
import assert from "node:assert/strict";
import { normalizeConfig, renderBrief, DEFAULT_REVIEW_BRIEF, pathsOf } from "../config.js";

test("normalizeConfig fills defaults and clamps out-of-range intervals", () => {
  const cfg = normalizeConfig({
    agent: { command: "codex", args: "--full-auto --quiet" },
    intervals: { checkMinutes: 0, fetchMinutes: 999 },
    sources: [
      { id: "bad", type: "unknown", enabled: true },
      { id: "discord", type: "agent-fetch", label: "Discord", enabled: true, channels: "#dev, #pr", lookBackDays: 5, brief: "fetch-discord.md" },
    ],
  });
  assert.equal(cfg.agent.command, "codex");
  assert.deepEqual(cfg.agent.args, ["--full-auto", "--quiet"]);
  assert.equal(cfg.intervals.checkMinutes, 1);
  assert.equal(cfg.intervals.fetchMinutes, 240);
  assert.equal(cfg.sources.length, 1);
  assert.deepEqual(cfg.sources[0].channels, ["#dev", "#pr"]);
  assert.equal(cfg.sources[0].brief, "fetch-discord.md");
});

test("renderBrief strips conditional blocks when threadUrl is absent", () => {
  const withoutThread = renderBrief(DEFAULT_REVIEW_BRIEF, {
    pr: "acme/api#12",
    url: "https://github.com/acme/api/pull/12",
    headSha: "abc1234",
    threadUrl: "",
  });
  assert.equal(withoutThread.includes("discussion thread"), false);
  assert.equal(withoutThread.includes("https://github.com/acme/api/pull/12"), true);

  const withThread = renderBrief(DEFAULT_REVIEW_BRIEF, {
    pr: "acme/api#12",
    url: "https://github.com/acme/api/pull/12",
    headSha: "abc1234",
    threadUrl: "https://chat.example/t/1",
  });
  assert.equal(withThread.includes("https://chat.example/t/1"), true);
});

test("normalizeConfig sanitizes source ids and brief filenames against path traversal", () => {
  const cfg = normalizeConfig({
    reviewBrief: "../../etc/passwd",
    sources: [
      { id: "../../oops", type: "agent-fetch", label: "Evil", enabled: true, brief: "../secret.md" },
    ],
  });
  assert.equal(cfg.reviewBrief, "passwd");
  assert.equal(cfg.sources[0].id.includes("/"), false);
  assert.equal(cfg.sources[0].id.includes(".."), false);
  assert.equal(cfg.sources[0].brief, "secret.md");
});

test("pathsOf keeps data and temporary state inside appHome write root", () => {
  const p = pathsOf("/cfg/herdr-app", "/Users/me");
  assert.equal(p.configFile, "/cfg/herdr-app/data/pr-review/config.json");
  assert.equal(p.reposDir, "/cfg/herdr-app/data/pr-review/state/repos");
  assert.equal(p.fetchDir, "/cfg/herdr-app/data/pr-review/state/fetch");
});
