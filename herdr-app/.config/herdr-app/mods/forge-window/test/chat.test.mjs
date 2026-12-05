import { test } from "node:test";
import assert from "node:assert/strict";
import { CHAT_TTL_MS, chatLabel, chatWords, chatArgs, keptParams } from "../chat.js";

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
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "--model fable", false), ["chat", "--open", "--run", "/ws/.forge/runs/r1", "--", "--model", "fable"]);
  assert.deepEqual(chatArgs("/ws/.forge/runs/r1", "", false), ["chat", "--open", "--run", "/ws/.forge/runs/r1", "--"]);
});

test("chatArgs: an old run passes no parameter, so its chat keeps the ones that it has", () => {
  assert.deepEqual(chatArgs("/old/run", "--model fable", true), ["chat", "--open", "--run", "/old/run"]);
});

test("keptParams reads the kept parameters of chat.json, and gives no text for a file with none", () => {
  assert.equal(keptParams('{"terminal":"t1","session":"s","params":["--model","fable","--effort","high"]}'), "--model fable --effort high");
  assert.equal(keptParams('{"terminal":"t1","session":"s"}'), "");
  assert.equal(keptParams('{"params":"--model fable"}'), "");
  assert.equal(keptParams('{"params":["--model",7,"fable"]}'), "--model fable");
  assert.equal(keptParams("not JSON"), "");
  assert.equal(keptParams(null), "");
});

