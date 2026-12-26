import { test } from "node:test";
import assert from "node:assert/strict";
import {
  CHAT_TTL_MS,
  chatLabel,
  chatWords,
  chatArgs,
  keptParams,
  keptAgent,
  keptSession,
  HANDOFF_TTL_MS,
  handoffLabel,
  handoffArgs,
  chatAgentOptions,
} from "../chat.js";

const EMPTY = { opening: false, error: null };
const NOW = 10_000_000;

test("chatLabel: a fresh opening entry gives opening true (R28)", () => {
  const entry = { run: "r1", state: "opening", at: NOW - 1000 };
  assert.deepEqual(chatLabel(entry, "r1", NOW), { opening: true, error: null });
});

test("chatLabel: an opening entry older than CHAT_TTL_MS gives opening false", () => {
  const entry = { run: "r1", state: "opening", at: NOW - CHAT_TTL_MS - 1 };
  assert.deepEqual(chatLabel(entry, "r1", NOW), EMPTY);
});

test("chatLabel: an entry of another run gives both empty", () => {
  const entry = { run: "r2", state: "opening", at: NOW };
  assert.deepEqual(chatLabel(entry, "r1", NOW), EMPTY);
});

test("chatLabel: an error entry keeps error after 1 hour (R29, D21)", () => {
  const entry = { run: "r1", state: "error: no terminal", at: NOW - 3_600_000 };
  assert.deepEqual(chatLabel(entry, "r1", NOW), {
    opening: false,
    error: "error: no terminal",
  });
});

test("chatLabel: state null gives both empty", () => {
  const entry = { run: "r1", state: null, at: NOW };
  assert.deepEqual(chatLabel(entry, "r1", NOW), EMPTY);
});

test("chatLabel: an undefined entry gives both empty", () => {
  assert.deepEqual(chatLabel(undefined, "r1", NOW), EMPTY);
});

test("chatWords cuts the text of the parameter box at spaces", () => {
  assert.deepEqual(chatWords("  --model fable\n --effort   high "), ["--model", "fable", "--effort", "high"]);
  assert.deepEqual(chatWords(""), []);
  assert.deepEqual(chatWords(null), []);
});

test("chatArgs: a new run passes the words of the box after --, also when the box is empty", () => {
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "--model fable", false), ["chat", "--run", "/ws/.forge/runs/r1", "--", "--model", "fable"]);
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "", false), ["chat", "--run", "/ws/.forge/runs/r1", "--"]);
});

test("chatArgs: an old run passes no parameter, so its chat keeps the ones that it has", () => {
  assert.deepEqual(chatArgs("/old/run", "--model fable", true), ["chat", "--run", "/old/run"]);
});

test("keptParams reads the kept parameters of chat.json, and gives no text for a file with none", () => {
  assert.equal(keptParams('{"terminal":"t1","session":"s","params":["--model","fable","--effort","high"]}'), "--model fable --effort high");
  assert.equal(keptParams('{"terminal":"t1","session":"s"}'), "");
  assert.equal(keptParams('{"params":"--model fable"}'), "");
  assert.equal(keptParams('{"params":["--model",7,"fable"]}'), "--model fable");
  assert.equal(keptParams("not JSON"), "");
  assert.equal(keptParams(null), "");
});

test("chatArgs: passes --agent when a non-empty agent is given, and omits it when blank", () => {
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "--model fable", false, "codex"), [
    "chat",
    "--run",
    "/ws/.forge/runs/r1",
    "--agent",
    "codex",
    "--",
    "--model",
    "fable",
  ]);
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "", false, "  claude  "), [
    "chat",
    "--run",
    "/ws/.forge/runs/r1",
    "--agent",
    "claude",
    "--",
  ]);
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "", false, "   "), [
    "chat",
    "--run",
    "/ws/.forge/runs/r1",
    "--",
  ]);
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "", false, null), [
    "chat",
    "--run",
    "/ws/.forge/runs/r1",
    "--",
  ]);
  assert.deepEqual(chatArgs("/old/run", "--model fable", true, "codex"), [
    "chat",
    "--run",
    "/old/run",
    "--agent",
    "codex",
  ]);
});

test("keptAgent reads the kept agent of chat.json, and returns empty string otherwise", () => {
  assert.equal(keptAgent('{"terminal":"t1","agent":"codex"}'), "codex");
  assert.equal(keptAgent('{"agent":"  claude  "}'), "claude");
  assert.equal(keptAgent('{"terminal":"t1"}'), "");
  assert.equal(keptAgent('{"agent":123}'), "");
  assert.equal(keptAgent("not JSON"), "");
  assert.equal(keptAgent(null), "");
});

test("chatAgentOptions deduplicates the default agent and preserves custom selection", () => {
  assert.deepEqual(chatAgentOptions(["agy", "claude"], "agy"), [
    { value: "", label: "agy (default)" },
    { value: "claude", label: "claude" },
  ]);
  assert.deepEqual(chatAgentOptions(["agy", "claude"], ""), [
    { value: "", label: "default" },
    { value: "agy", label: "agy" },
    { value: "claude", label: "claude" },
  ]);
  assert.deepEqual(chatAgentOptions(["agy", "claude"], "  agy  ", "agy"), [
    { value: "", label: "agy (default)" },
    { value: "claude", label: "claude" },
  ]);
  assert.deepEqual(chatAgentOptions(["agy", "claude"], "agy", "codex"), [
    { value: "", label: "agy (default)" },
    { value: "claude", label: "claude" },
    { value: "codex", label: "codex" },
  ]);
  assert.deepEqual(chatAgentOptions(["agy", "claude"], "agy", "claude"), [
    { value: "", label: "agy (default)" },
    { value: "claude", label: "claude" },
  ]);
  assert.deepEqual(chatAgentOptions(["agy", "", 42, "claude"], null, "  "), [
    { value: "", label: "default" },
    { value: "agy", label: "agy" },
    { value: "claude", label: "claude" },
  ]);
  assert.deepEqual(chatAgentOptions(null, "agy", "agy"), [
    { value: "", label: "agy (default)" },
  ]);
});


test("keptSession reads the saved session of chat.json, and returns empty string otherwise", () => {
  assert.equal(keptSession('{"terminal":"t1","session":"abc-123"}'), "abc-123");
  assert.equal(keptSession('{"session":"  s1  "}'), "s1");
  assert.equal(keptSession('{"terminal":"t1"}'), "");
  assert.equal(keptSession('{"session":42}'), "");
  assert.equal(keptSession('{"session":"   "}'), "");
  assert.equal(keptSession("not JSON"), "");
  assert.equal(keptSession(null), "");
});

test("handoffLabel: a fresh running entry gives running true", () => {
  const entry = { run: "r1", state: "running", at: NOW - 1000 };
  assert.deepEqual(handoffLabel(entry, "r1", NOW), { running: true, error: null });
});

test("handoffLabel: a running entry older than HANDOFF_TTL_MS gives running false", () => {
  const entry = { run: "r1", state: "running", at: NOW - HANDOFF_TTL_MS - 1 };
  assert.deepEqual(handoffLabel(entry, "r1", NOW), { running: false, error: null });
});

test("handoffLabel: an error entry keeps its error", () => {
  const entry = { run: "r1", state: "error: no session", at: NOW - 3_600_000 };
  assert.deepEqual(handoffLabel(entry, "r1", NOW), { running: false, error: "error: no session" });
});

test("handoffLabel: another run, a null state, and no entry give both empty", () => {
  assert.deepEqual(handoffLabel({ run: "r2", state: "running", at: NOW }, "r1", NOW), { running: false, error: null });
  assert.deepEqual(handoffLabel({ run: "r1", state: null, at: NOW }, "r1", NOW), { running: false, error: null });
  assert.deepEqual(handoffLabel(undefined, "r1", NOW), { running: false, error: null });
});

test("handoffArgs: forge handoff --run <dir>", () => {
  assert.deepEqual(handoffArgs("/ws/.forge/runs/r1"), ["handoff", "--run", "/ws/.forge/runs/r1"]);
});
