import { describe, it } from "node:test";
import assert from "node:assert/strict";
import { parseClaudeUsage, parseAgyUsage, formatReset, barTone, arcSegments } from "./data.js";

describe("parseClaudeUsage", () => {
  const now = Date.parse("2027-01-02T12:00:00Z");

  it("parses session, weekly_all, and scoped weekly limits as percent left", () => {
    const raw = {
      limits: [
        { kind: "session", percent: 27, percent_precise: 27.2, resets_at: "2027-01-02T14:00:00Z" },
        { kind: "weekly_all", percent: 40, percent_precise: 39.8, resets_at: "2027-01-06T12:00:00Z" },
        {
          kind: "weekly_scoped",
          percent: 10,
          percent_precise: 10.0,
          resets_at: "2027-01-06T12:00:00Z",
          scope: { model: { display_name: "Fable" } },
          scope_key: "fable",
        },
      ],
    };
    const res = parseClaudeUsage(raw, now);
    assert.equal(res.outerPct, 73);
    assert.equal(res.innerPct, 60);
    assert.equal(res.groups.length, 1);
    assert.deepEqual(
      res.groups[0].bars.map((b) => [b.label, b.leftPct]),
      [["Session", 73], ["Weekly", 60], ["Fable weekly", 90]]
    );
  });

  it("falls back to five_hour and seven_day when limits array is absent", () => {
    const raw = {
      five_hour: { utilization: 15, resets_at: "2027-01-02T15:30:00Z" },
      seven_day: { utilization: 24, resets_at: "2027-01-06T11:00:00Z" },
    };
    const res = parseClaudeUsage(raw, now);
    assert.equal(res.outerPct, 85);
    assert.equal(res.innerPct, 76);
  });

  it("resets expired windows to 100 percent left with null reset time", () => {
    const raw = {
      limits: [
        { kind: "session", percent: 80, resets_at: "2027-01-02T11:00:00Z" },
        { kind: "weekly_all", percent: 20, resets_at: "2027-01-06T11:00:00Z" },
      ],
    };
    const res = parseClaudeUsage(raw, now);
    assert.equal(res.outerPct, 100);
    assert.equal(res.groups[0].bars[0].resetsAt, null);
    assert.equal(res.innerPct, 80);
  });

  it("returns null on invalid JSON", () => {
    assert.equal(parseClaudeUsage("{bad", now), null);
  });
});

describe("parseAgyUsage", () => {
  const now = Date.parse("2027-01-02T12:00:00Z");

  it("picks the lowest 5h and weekly remaining across groups and orders 5h first", () => {
    const raw = {
      command: {
        data: {
          groups: [
            {
              name: "Gemini Models",
              buckets: [
                { id: "g-w", window: "weekly", remaining_fraction: 0.77, reset_time: "2027-01-03T07:58:45Z" },
                { id: "g-5", window: "5h", remaining_fraction: 0.48, reset_time: "2027-01-02T16:55:10Z" },
              ],
            },
            {
              name: "Claude and GPT models",
              buckets: [
                { id: "c-w", window: "weekly", remaining_fraction: 0.62, reset_time: "2027-01-05T00:00:00Z" },
                { id: "c-5", window: "5h", remaining_fraction: 1.0 },
              ],
            },
          ],
        },
      },
    };
    const res = parseAgyUsage(raw, now);
    assert.equal(res.outerPct, 48);
    assert.equal(res.innerPct, 62);
    assert.equal(res.groups.length, 2);
    assert.equal(res.groups[0].bars[0].label, "Session");
    assert.equal(res.groups[0].bars[1].label, "Weekly");
  });
});

describe("formatReset", () => {
  const now = Date.parse("2027-01-02T12:00:00Z");

  it("formats days, hours, and minutes", () => {
    assert.equal(formatReset(now + (5 * 24 * 60 + 120) * 60_000, now), "Resets in 5d 2h");
    assert.equal(formatReset(now + 125 * 60_000, now), "Resets in 2h 5m");
    assert.equal(formatReset(now + 14 * 60_000, now), "Resets in 14m");
    assert.equal(formatReset(now - 1000, now), null);
    assert.equal(formatReset(null, now), null);
  });
});

describe("barTone and arcSegments", () => {
  it("classifies remaining quota tones", () => {
    assert.equal(barTone(null), "dim");
    assert.equal(barTone(10), "crit");
    assert.equal(barTone(15), "warn");
    assert.equal(barTone(40), "warn");
    assert.equal(barTone(41), "ok");
  });

  it("splits arcs over 180 degrees into two segments", () => {
    assert.equal(arcSegments(19, 19, 16, 0).length, 0);
    assert.equal(arcSegments(19, 19, 16, 25).length, 1);
    assert.equal(arcSegments(19, 19, 16, 75).length, 2);
    assert.equal(arcSegments(19, 19, 16, 100).length, 2);
  });
});
