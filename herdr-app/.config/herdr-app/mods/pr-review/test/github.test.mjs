import test from "node:test";
import assert from "node:assert/strict";
import { parseGraphQLStatus, parseSearchOutput, createGitHubHost } from "../hosts/github.js";
import { parsePrUrl } from "../model.js";

test("parseGraphQLStatus ignores own/bot/resolved comments and captures dismissed reviews", () => {
  const pr = parsePrUrl("https://github.com/acme/api/pull/5");
  const raw = JSON.stringify({
    data: {
      p0: {
        pullRequest: {
          state: "OPEN",
          title: "Add billing",
          headRefOid: "ccc3333",
          author: { login: "alice" },
          reviews: { nodes: [{ id: "R1", state: "DISMISSED", submittedAt: "2026-01-01T10:00:00Z", url: "https://gh/r1", commit: { oid: "aaa1111" } }] },
          timelineItems: { nodes: [{ previousReviewState: "APPROVED", review: { id: "R1" } }] },
          commits: {
            nodes: [
              { commit: { oid: "aaa1111", committedDate: "2026-01-01T09:00:00Z", messageHeadline: "init" } },
              { commit: { oid: "ccc3333", committedDate: "2026-01-01T11:00:00Z", messageHeadline: "fix edge" } },
            ],
          },
          comments: {
            nodes: [
              { author: { __typename: "User", login: "me" }, createdAt: "2026-01-01T12:00:00Z", bodyText: "mine" },
              { author: { __typename: "Bot", login: "codecov" }, createdAt: "2026-01-01T12:05:00Z", bodyText: "coverage" },
              { author: { __typename: "User", login: "alice" }, createdAt: "2026-01-01T12:10:00Z", bodyText: "updated!\nline 2" },
            ],
          },
          reviewThreads: {
            nodes: [
              { isResolved: true, comments: { nodes: [{ author: { __typename: "User", login: "alice" }, createdAt: "2026-01-01T12:20:00Z", bodyText: "resolved" }] } },
              { isResolved: false, comments: { nodes: [{ author: { __typename: "User", login: "alice" }, createdAt: "2026-01-01T12:15:00Z", bodyText: "question?" }] } },
            ],
          },
        },
      },
    },
  });

  const map = parseGraphQLStatus(raw, "me", [pr]);
  const r = map.get(pr.id);
  assert.equal(r.dismissed, true);
  assert.equal(r.myVerdict, "approve");
  assert.deepEqual(r.news.map((n) => [n.commit, n.text]), [
    [true, "fix edge"],
    [false, "updated!"],
    [false, "question?"],
  ]);
});

test("parseGraphQLStatus keeps APPROVED verdict when a COMMENTED reply comes later", () => {
  const pr = parsePrUrl("https://github.com/acme/api/pull/199");
  const raw = JSON.stringify({
    data: {
      p0: {
        pullRequest: {
          state: "OPEN",
          title: "Central FE",
          headRefOid: "aaa1111",
          author: { login: "alice" },
          reviews: {
            nodes: [
              { id: "R1", state: "APPROVED", submittedAt: "2026-01-01T10:00:00Z", url: "https://gh/r1", commit: { oid: "aaa1111" } },
              { id: "R2", state: "COMMENTED", submittedAt: "2026-01-01T10:05:00Z", url: "https://gh/r2", commit: { oid: "aaa1111" } },
            ],
          },
          timelineItems: { nodes: [] },
          commits: { nodes: [{ commit: { oid: "aaa1111", committedDate: "2026-01-01T09:00:00Z" } }] },
          comments: { nodes: [] },
          reviewThreads: { nodes: [] },
        },
      },
    },
  });
  const r = parseGraphQLStatus(raw, "me", [pr]).get(pr.id);
  assert.equal(r.myVerdict, "approve");
  assert.equal(r.dismissed, false);
});

test("parseSearchOutput normalizes gh search prs JSON into SourceItems", () => {
  const items = parseSearchOutput(JSON.stringify([
    { url: "https://github.com/acme/api/pull/9", title: "Refactor", author: { login: "bob" }, updatedAt: "2026-01-02T00:00:00Z" },
  ]), { id: "gh-assigned", label: "GitHub" });
  assert.equal(items.length, 1);
  assert.equal(items[0].pr.id, "github:acme/api#9");
  assert.equal(items[0].prAuthor, "bob");
});

test("createGitHubHost caches me() login and builds blobless clone plan", async () => {
  let calls = 0;
  const host = createGitHubHost(async () => {
    calls++;
    return { code: 0, stdout: "cataengineer\n", stderr: "" };
  });
  assert.equal(await host.me(), "cataengineer");
  assert.equal(await host.me(), "cataengineer");
  assert.equal(calls, 1);

  const pr = parsePrUrl("https://github.com/acme/api/pull/10");
  const plan = host.clonePlan(pr, "/tmp/repo");
  assert.equal(plan.length, 3);
  assert.equal(plan[0][1].includes("--filter=blob:none"), true);
  assert.equal(plan[1][1].includes("pull/10/head"), true);
});
