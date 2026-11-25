import { test } from "node:test";
import assert from "node:assert/strict";
import { CHAT_TTL_MS, chatLabel } from "../chat.js";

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
