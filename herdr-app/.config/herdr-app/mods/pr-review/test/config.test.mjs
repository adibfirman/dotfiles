import test from "node:test";
import assert from "node:assert/strict";
import {
  normalizeConfig,
  renderBrief,
  composeReviewBrief,
  approvalMessageFor,
  pathsOf,
} from "../config.js";

test("normalizeConfig fills defaults and clamps intervals and workflow bounds", () => {
  const cfg = normalizeConfig({
    agent: { command: "codex", args: "--full-auto --quiet" },
    workflow: { reviewMode: "auto", maxParallel: 99, submitMode: "approval", publishMode: "off" },
    intervals: { checkMinutes: 0, fetchMinutes: 999 },
    sources: [
      { id: "bad", type: "unknown", enabled: true },
      { id: "discord", type: "agent-fetch", label: "Discord", enabled: true, channels: "#dev, #pr", lookBackDays: 5, brief: "fetch-discord.md" },
    ],
  });
  assert.equal(cfg.agent.command, "codex");
  assert.deepEqual(cfg.agent.args, ["--full-auto", "--quiet"]);
  assert.equal(cfg.workflow.reviewMode, "auto");
  assert.equal(cfg.workflow.maxParallel, 5);
  assert.equal(cfg.workflow.submitMode, "approval");
  assert.equal(cfg.workflow.publishMode, "off");
  assert.equal(cfg.intervals.checkMinutes, 1);
  assert.equal(cfg.intervals.fetchMinutes, 240);
  assert.equal(cfg.sources.length, 1);
  assert.deepEqual(cfg.sources[0].channels, ["#dev", "#pr"]);
  assert.equal(cfg.sources[0].brief, "fetch-discord.md");
});

test("composeReviewBrief injects approval gates and respects publishMode off", () => {
  const vars = {
    pr: "acme/api#12",
    url: "https://github.com/acme/api/pull/12",
    headSha: "abc1234",
    threadUrl: "https://chat.example/t/1",
  };
  const draftBoth = composeReviewBrief({
    reviewPrompt: "Custom review {{url}}",
    submitPrompt: "Custom submit {{url}}",
    publishPrompt: "Custom publish {{threadUrl}}",
    workflow: { submitMode: "approval", publishMode: "auto" },
    vars,
  });
  assert.equal(draftBoth.includes("Custom review https://github.com/acme/api/pull/12"), true);
  assert.equal(draftBoth.includes('"stage": "submit"'), true);
  assert.equal(draftBoth.includes('"stage": "publish"'), false);
  assert.equal(draftBoth.includes("Custom publish https://chat.example/t/1"), true);

  const pubOff = composeReviewBrief({
    workflow: { submitMode: "auto", publishMode: "off" },
    vars,
  });
  assert.equal(pubOff.includes("Publish to Channel"), false);
  assert.equal(pubOff.includes('"draft": true'), false);

  const pubGate = composeReviewBrief({
    workflow: { submitMode: "auto", publishMode: "approval" },
    vars,
  });
  assert.equal(pubGate.includes('"stage": "submit"'), false);
  assert.equal(pubGate.includes('"stage": "publish"'), true);
});

test("approvalMessageFor tailors resume instructions per stage and publishMode", () => {
  const msgBoth = approvalMessageFor("submit", { publishMode: "auto" }, true);
  assert.match(msgBoth, /post the thread reply now/i);

  const msgSplit = approvalMessageFor("submit", { publishMode: "approval" }, true);
  assert.match(msgSplit, /stage: "publish"/);

  const msgPub = approvalMessageFor("publish", { publishMode: "approval" }, true);
  assert.match(msgPub, /Approved Publish to Channel/);
});

test("normalizeConfig sanitizes source ids and workflow brief filenames against path traversal", () => {
  const cfg = normalizeConfig({
    workflow: {
      reviewBrief: "../../etc/passwd",
      submitBrief: "../sub.md",
      publishBrief: "../../pub.md",
    },
    sources: [
      { id: "../../oops", type: "agent-fetch", label: "Evil", enabled: true, brief: "../secret.md" },
    ],
  });
  assert.equal(cfg.workflow.reviewBrief, "passwd");
  assert.equal(cfg.workflow.submitBrief, "sub.md");
  assert.equal(cfg.workflow.publishBrief, "pub.md");
  assert.equal(cfg.sources[0].id.includes("/"), false);
  assert.equal(cfg.sources[0].id.includes(".."), false);
  assert.equal(cfg.sources[0].brief, "secret.md");
});

test("renderBrief strips conditional blocks when variable is absent", () => {
  assert.equal(renderBrief("A{{#if x}}B{{x}}{{/if}}C", { x: "" }), "AC");
  assert.equal(renderBrief("A{{#if x}}B{{x}}{{/if}}C", { x: "1" }), "AB1C");
});

test("pathsOf stores briefs in mods/pr-review/briefs and temp state inside appHome", () => {
  const p = pathsOf("/cfg/herdr-app");
  assert.equal(p.configFile, "/cfg/herdr-app/data/pr-review/config.json");
  assert.equal(p.briefsDir, "/cfg/herdr-app/mods/pr-review/briefs");
  assert.equal(p.reposDir, "/cfg/herdr-app/data/pr-review/state/repos");
  assert.equal(p.fetchDir, "/cfg/herdr-app/data/pr-review/state/fetch");
});
