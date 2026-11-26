import test from "node:test";
import assert from "node:assert/strict";
import { headerCount } from "../count.js";

const group = (tops) => ({ tops });
const agent = (id) => ({ id });

test("R61 1 agent and 3 run groups with one chat each gives 4", () => {
  const groups = [group([{ kind: "chat" }]), group([{ kind: "chat" }]), group([{ kind: "chat" }])];
  assert.equal(headerCount([agent("a")], groups), 4);
});

test("R62 a run group with 2 tops adds 1", () => {
  const groups = [group([{ kind: "chat" }, { kind: "plan" }])];
  assert.equal(headerCount([agent("a")], groups), 2);
});

test("R60 subs arrays do not change the count", () => {
  const plain = headerCount([agent("a"), agent("b")], [group([{ kind: "chat" }])]);
  const withSubs = headerCount(
    [{ ...agent("a"), subs: [agent("x"), agent("y")] }, { ...agent("b"), subs: [agent("z")] }],
    [{ ...group([{ kind: "chat" }]), subs: [agent("s1"), agent("s2"), agent("s3")] }],
  );
  assert.equal(withSubs, plain);
  assert.equal(withSubs, 3);
});

test("R59 empty input gives 0 and agents alone count", () => {
  assert.equal(headerCount([], []), 0);
  assert.equal(headerCount([agent("a"), agent("b")], []), 2);
});

test("R63 fold state is not an input: same inputs give the same count", () => {
  assert.equal(headerCount.length, 2);
  const list = [{ ...agent("a"), folded: true }];
  const groups = [{ ...group([{ kind: "chat" }]), folded: true }];
  assert.equal(headerCount(list, groups), 2);
  assert.equal(headerCount(list, groups), headerCount(list, groups));
  assert.equal(headerCount(list.map((r) => ({ ...r, folded: false })), groups.map((g) => ({ ...g, folded: false }))), 2);
});
