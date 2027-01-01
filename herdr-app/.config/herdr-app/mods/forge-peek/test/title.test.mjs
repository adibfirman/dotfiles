import { test } from "node:test";
import assert from "node:assert/strict";
import { peekTitle } from "../title.js";

const runs = [{ ticket: "feat-login-and-ui-and-api", title: "[TEST-84] Login and UI: API Link" }];

test("a chat terminal shows the run title and chat", () => {
  const k = { name: "f-feat-login-and-ui-and-31dd1839", labels: { forge: "feat-login-and-ui-and-api/chat" } };
  assert.equal(peekTitle(k, runs), "[TEST-84] Login and UI: API Link · chat");
});

test("a node terminal shows the run title and the node, not the round", () => {
  const k = { name: "f-feat-login-and-ui-and-0a1b2c3d", labels: { forge: "feat-login-and-ui-and-api/2/code" } };
  assert.equal(peekTitle(k, runs), "[TEST-84] Login and UI: API Link · code");
});

test("a run that is not in the list shows the hc name", () => {
  const k = { name: "f-other-0-chat-t1", labels: { forge: "other/chat" } };
  assert.equal(peekTitle(k, runs), "f-other-0-chat-t1");
});

test("a terminal with no forge label shows the hc name, then the program name", () => {
  assert.equal(peekTitle({ name: "review", labels: {} }, runs), "review");
  assert.equal(peekTitle({ name: null, program: { name: "Claude" } }, runs), "Claude");
});
