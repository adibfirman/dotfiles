import { test } from "node:test";
import assert from "node:assert/strict";
import { panelHidden, toggledPanel } from "../panel.js";

test("panelHidden: only a run with true in the map is hidden", () => {
  assert.equal(panelHidden({ "/runs/a": true }, "/runs/a"), true);
  assert.equal(panelHidden({ "/runs/a": true }, "/runs/b"), false);
  assert.equal(panelHidden(null, "/runs/a"), false);
  assert.equal(panelHidden("x", "/runs/a"), false);
});

test("toggledPanel: a click hides the panel of one run, a second click shows it, other runs stay", () => {
  const start = { "/runs/b": true };
  const hidden = toggledPanel(start, "/runs/a");
  assert.deepEqual(hidden, { "/runs/a": true, "/runs/b": true });
  assert.deepEqual(toggledPanel(hidden, "/runs/a"), { "/runs/b": true });
  assert.deepEqual(start, { "/runs/b": true });
  assert.deepEqual(toggledPanel(undefined, "/runs/a"), { "/runs/a": true });
});
