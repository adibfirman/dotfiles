import test from "node:test";
import assert from "node:assert/strict";
import { pollReviewCard, pollFetchJob, approveDraftCard, loadSavedState, runSources, hcStatusOf, isTrustPrompt, trustKeys } from "../runner.js";
import { STEPS } from "../model.js";

function makeCard(overrides = {}) {
  return {
    id: "github:acme/api#1",
    owner: "acme",
    repo: "api",
    repoFull: "acme/api",
    number: 1,
    step: STEPS.REVIEWING,
    terminal: "t99",
    runDir: "/tmp/pr-review/acme-api-1",
    promptPending: false,
    trustSent: false,
    ...overrides,
  };
}

test("pollReviewCard moves to waiting, kills terminal, and removes clone on valid verdict", async () => {
  const killed = [];
  const removed = [];
  const deps = {
    now: () => "2026-01-01T12:00:00Z",
    readFile: async (p) => p.endsWith("result.json") ? JSON.stringify({ verdict: "approve", sha: "abc1234", review_url: "https://gh/r1" }) : null,
    hc: async (args) => { if (args[0] === "kill") killed.push(args[1]); return { code: 0, stdout: "" }; },
    rm: async (p) => { removed.push(p); },
  };
  const { card, event } = await pollReviewCard(makeCard(), deps);
  assert.equal(card.step, STEPS.WAITING);
  assert.equal(card.verdict, "approve");
  assert.equal(card.terminal, "");
  assert.deepEqual(killed, ["t99"]);
  assert.deepEqual(removed, ["/tmp/pr-review/acme-api-1"]);
  assert.equal(event.kind, "done");
});

test("pollReviewCard sends down+enter when No, exit precedes Yes, I trust this folder", async () => {
  const keys = [];
  const deps = {
    now: () => "2026-01-01T12:00:00Z",
    readFile: async () => null,
    hc: async (args) => {
      if (args[0] === "get") return { code: 0, stdout: JSON.stringify({ state: "live", status: { state: "blocked" } }) };
      if (args[0] === "read") return { code: 0, stdout: "Trust this folder?\n ❯ No, exit\n   Yes, I trust this folder" };
      if (args[0] === "keys") keys.push(args);
      return { code: 0, stdout: "" };
    },
    rm: async () => {},
  };
  const { card, event } = await pollReviewCard(makeCard({ promptPending: true }), deps);
  assert.equal(card.trustSent, true);
  assert.equal(card.promptPending, true);
  assert.equal(card.step, STEPS.REVIEWING);
  assert.deepEqual(keys, [["keys", "t99", "down", "enter"]]);
  assert.equal(event, null);
  assert.deepEqual(trustKeys("Yes, I trust this folder"), ["enter"]);
});

test("pollReviewCard moves to asks when agent writes a question", async () => {
  const deps = {
    now: () => "2026-01-01T12:00:00Z",
    readFile: async () => JSON.stringify({ question: "Skip flaky test?" }),
    hc: async () => ({ code: 0, stdout: "" }),
    rm: async () => {},
  };
  const { card, event } = await pollReviewCard(makeCard(), deps);
  assert.equal(card.step, STEPS.ASKS);
  assert.equal(card.question, "Skip flaky test?");
  assert.equal(event.kind, "request");
});

test("pollFetchJob parses result.json and cleans up terminal and folder", async () => {
  const killed = [];
  const removed = [];
  const job = { source: { id: "s1", label: "Custom" }, terminal: "t55", runDir: "/tmp/fetch/s1" };
  const deps = {
    readFile: async () => JSON.stringify({ ok: true, items: [{ prUrl: "https://github.com/acme/api/pull/3" }] }),
    hc: async (args) => { if (args[0] === "kill") killed.push(args[1]); return { code: 0, stdout: "" }; },
    rm: async (p) => { removed.push(p); },
  };
  const res = await pollFetchJob(job, deps);
  assert.equal(res.done, true);
  assert.equal(res.items.length, 1);
  assert.deepEqual(killed, ["t55"]);
  assert.deepEqual(removed, ["/tmp/fetch/s1"]);
});

test("pollReviewCard moves to draft and keeps terminal alive on draft result", async () => {
  let killed = false;
  let removed = false;
  const deps = {
    now: () => "2026-01-01T12:00:00Z",
    readFile: async () => JSON.stringify({
      draft: true, stage: "submit", verdict: "approve", sha: "abc1234", summary: "Clean change", comments_count: 1, reply_preview: "LGTM",
    }),
    hc: async (args) => { if (args[0] === "kill") killed = true; return { code: 0, stdout: "" }; },
    rm: async () => { removed = true; },
  };
  const { card, event } = await pollReviewCard(makeCard(), deps);
  assert.equal(card.step, STEPS.DRAFT);
  assert.equal(card.terminal, "t99");
  assert.equal(card.draft.summary, "Clean change");
  assert.equal(killed, false);
  assert.equal(removed, false);
  assert.equal(event.kind, "request");
});

test("approveDraftCard deletes result.json and sends approval, or fails when terminal is dead", async () => {
  const sent = [];
  const removed = [];
  const liveDeps = {
    hc: async (args) => {
      if (args[0] === "get") return { code: 0, stdout: JSON.stringify({ state: "live" }) };
      if (args[0] === "send") sent.push(args);
      return { code: 0, stdout: "" };
    },
    rm: async (p) => { removed.push(p); },
  };
  const card = makeCard({ step: STEPS.DRAFT, threadUrl: "https://slack/t/1", draft: { stage: "submit", verdict: "approve" } });
  const ok = await approveDraftCard(card, { workflow: { publishMode: "auto" } }, liveDeps);
  assert.equal(ok.ok, true);
  assert.deepEqual(removed, ["/tmp/pr-review/acme-api-1/result.json"]);
  assert.equal(sent.length, 1);
  assert.match(sent[0][2], /post the thread reply now/i);

  const deadDeps = {
    hc: async () => ({ code: 0, stdout: JSON.stringify({ state: "exited" }) }),
    rm: async () => {},
  };
  const fail = await approveDraftCard(card, { workflow: { publishMode: "auto" } }, deadDeps);
  assert.equal(fail.ok, false);
  assert.match(fail.error, /closed before approval/i);
});

test("pollReviewCard in DRAFT skips unchanged draft, updates revised draft silently, and fails if terminal dies", async () => {
  const baseDraft = {
    stage: "submit", verdict: "approve", sha: "abc1234", reviewUrl: "", summary: "Clean", commentsCount: 1, replyPreview: "LGTM",
  };
  const draftCard = makeCard({ step: STEPS.DRAFT, draft: baseDraft, verdict: "approve" });
  const liveHc = async (args) => args[0] === "get" ? { code: 0, stdout: JSON.stringify({ state: "live" }) } : { code: 0, stdout: "" };

  const same = await pollReviewCard(draftCard, {
    now: () => "2026-01-01T12:01:00Z",
    readFile: async () => JSON.stringify({ draft: true, stage: "submit", verdict: "approve", sha: "abc1234", summary: "Clean", comments_count: 1, reply_preview: "LGTM" }),
    hc: liveHc,
    rm: async () => {},
  });
  assert.equal(same.card, draftCard);
  assert.equal(same.event, null);

  const revised = await pollReviewCard(draftCard, {
    now: () => "2026-01-01T12:02:00Z",
    readFile: async () => JSON.stringify({ draft: true, stage: "submit", verdict: "request_changes", sha: "abc1234", summary: "Found bug", comments_count: 2, reply_preview: "Please fix" }),
    hc: liveHc,
    rm: async () => {},
  });
  assert.equal(revised.card.step, STEPS.DRAFT);
  assert.equal(revised.card.verdict, "request_changes");
  assert.equal(revised.card.draft.summary, "Found bug");
  assert.equal(revised.event, null);

  const dead = await pollReviewCard(draftCard, {
    now: () => "2026-01-01T12:03:00Z",
    readFile: async () => JSON.stringify({ draft: true, stage: "submit", verdict: "approve", sha: "abc1234", summary: "Clean", comments_count: 1, reply_preview: "LGTM" }),
    hc: async () => ({ code: 0, stdout: JSON.stringify({ state: "exited" }) }),
    rm: async () => {},
  });
  assert.equal(dead.card.step, STEPS.FAILED);
  assert.equal(dead.card.terminal, "");
  assert.equal(dead.card.draft, null);
});

const SAVED_PATHS = { configFile: "/data/config.json", boardFile: "/data/board.json" };

function savedStateDeps(files, overrides = {}) {
  const commands = [];
  return {
    commands,
    now: () => "2026-12-30T10:00:00.000Z",
    readFileStrict: async (p) => files[p] ?? null,
    exec: async (cmd, args) => { commands.push([cmd, ...args]); return { code: 0, stdout: "", stderr: "" }; },
    ...overrides,
  };
}

test("loadSavedState restores the config, the cards, and a running fetch", async () => {
  const job = { source: { id: "slack", label: "Slack" }, terminal: "t7", runDir: "/data/state/fetch/slack", promptPending: false };
  const deps = savedStateDeps({
    "/data/config.json": JSON.stringify({ intervals: { checkMinutes: 9 } }),
    "/data/board.json": JSON.stringify({ cards: [{ id: "a" }], pendingFetches: [job], lastFetchAt: "F", lastCheckAt: "C" }),
  });
  const saved = await loadSavedState(SAVED_PATHS, deps);
  assert.equal(saved.config.intervals.checkMinutes, 9);
  assert.deepEqual(saved.cards, [{ id: "a" }]);
  assert.deepEqual(saved.pendingFetches, [job]);
  assert.equal(saved.lastFetchAt, "F");
  assert.equal(saved.lastCheckAt, "C");
  assert.equal(saved.warning, null);
  assert.deepEqual(deps.commands, []);

  const older = await loadSavedState(SAVED_PATHS, savedStateDeps({
    "/data/board.json": JSON.stringify({ cards: [{ id: "a" }] }),
  }));
  assert.deepEqual(older.cards, [{ id: "a" }]);
  assert.deepEqual(older.pendingFetches, []);
});

test("loadSavedState rejects when a saved file cannot be read, so the daemon never saves over it", async () => {
  for (const unreadable of [SAVED_PATHS.configFile, SAVED_PATHS.boardFile]) {
    const deps = savedStateDeps({}, {
      readFileStrict: async (p) => {
        if (p === unreadable) throw new Error("permission denied");
        return null;
      },
    });
    await assert.rejects(loadSavedState(SAVED_PATHS, deps), /permission denied/);
    assert.deepEqual(deps.commands, []);
  }
});

test("loadSavedState renames a broken board file and starts empty with a warning", async () => {
  for (const broken of ["", '{"cards": [{"id"', '{"cards": null}']) {
    const deps = savedStateDeps({ "/data/board.json": broken });
    const saved = await loadSavedState(SAVED_PATHS, deps);
    assert.deepEqual(saved.cards, []);
    assert.equal(saved.boardMissing, false);
    assert.match(saved.warning, /board\.json\.corrupt-2026-12-30T10-00-00-000Z/);
    assert.deepEqual(deps.commands, [["mv", "/data/board.json", "/data/board.json.corrupt-2026-12-30T10-00-00-000Z"]]);
  }

  const failing = savedStateDeps({ "/data/board.json": "broken" }, {
    exec: async () => ({ code: 1, stdout: "", stderr: "mv: no space left" }),
  });
  await assert.rejects(loadSavedState(SAVED_PATHS, failing), /no space left/);
});

test("loadSavedState reports missing files as a first start, not as an error", async () => {
  const saved = await loadSavedState(SAVED_PATHS, savedStateDeps({}));
  assert.equal(saved.configMissing, true);
  assert.equal(saved.boardMissing, true);
  assert.equal(saved.warning, null);
  assert.deepEqual(saved.cards, []);
});

test("runSources stops a running fetch before it starts a new one in the same folder", async () => {
  const steps = [];
  const deps = {
    now: () => "2026-12-30T10:00:00.000Z",
    readFile: async () => null,
    writeFile: async () => {},
    mkdir: async () => {},
    rm: async (p) => { steps.push(`rm ${p}`); },
    hc: async (args) => {
      steps.push(args[0] === "kill" ? `kill ${args[1]}` : args[0]);
      return { code: 0, stdout: JSON.stringify({ address: "t2" }) };
    },
  };
  const source = { id: "slack", type: "agent-fetch", label: "Slack", enabled: true, channels: ["#review"], lookBackDays: 3, brief: "fetch-slack.md" };
  const config = { agent: { command: "claude", args: [] }, sources: [source] };
  const paths = { fetchDir: "/state/fetch", briefsDir: "/briefs" };
  const running = [{ source, terminal: "t1", runDir: "/state/fetch/slack" }];

  const { pendingFetches, errors } = await runSources(config, {}, paths, deps, running);
  assert.deepEqual(errors, []);
  assert.deepEqual(steps, ["kill t1", "rm /state/fetch/slack", "run"]);
  assert.deepEqual(pendingFetches.map((j) => j.terminal), ["t2"]);
});

test("hcStatusOf reads both object and string shapes and isTrustPrompt detects trust dialog", () => {
  assert.equal(hcStatusOf({ status: { state: "working" } }), "working");
  assert.equal(hcStatusOf({ status: "idle" }), "idle");
  assert.equal(isTrustPrompt("Yes, I trust this folder"), true);
  assert.equal(isTrustPrompt("Running tests..."), false);
});
