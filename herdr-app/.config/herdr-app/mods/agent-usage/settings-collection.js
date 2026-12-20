import { v_flex } from "gpui-base";
import { shared, setShared } from "herdr";
import { AGENTS, agentKey, agentOn, hasQuota, COLLECT_DEVCONTAINERS } from "./usage-agents.js";
import { simpleMode, toggleMode } from "./usage-mode.js";
import { row, section, toggle } from "./settings-ui.js";

export function collectionSettings(t, setup, supportsSimple = true) {
  const simple = supportsSimple && simpleMode(shared);
  const mode = supportsSimple && section(t, "Dashboard", "Choose what opens when you click the widget or use the shortcut.")
    .child(row(t, "Simple mode", "Show limits and forecasts only. Pause usage scans here and on connected machines.",
      toggle(t, "simple-mode", "Simple mode", simple, () => toggleMode(shared, setShared))));
  const agents = section(t, "Agents", simple
    ? "Only local quota checks run. OpenCode and devcontainer preferences apply when you return to the dashboard. Imported limits still work."
    : "Choose which agents to read here and on connected machines. Turning an agent off pauses its online checks and keeps saved history. Imported limits still work.");
  for (const a of AGENTS) {
    const on = agentOn(shared, a.id);
    const detail = hasQuota(a) ? `${a.files} · ${a.limit}` : `${a.files}. Usage only, no limit.`;
    agents.child(row(t, a.long, detail, toggle(t, `agent-${a.id}`, on ? `Stop reading ${a.long}` : `Read ${a.long}`, on,
      () => setShared(agentKey(a.id), !agentOn(shared, a.id))), a.id));
  }
  const enabled = shared(COLLECT_DEVCONTAINERS) !== false;
  const containers = section(t, "Devcontainers", "Changes apply to all machines on the next dashboard refresh. Turning this off keeps past data and skips Docker.")
      .child(row(t, "Collect devcontainer usage", "Use Docker to find Claude Code and Codex sessions inside containers.",
        toggle(t, "collect-devcontainers", "Collect devcontainer usage", enabled,
          () => setShared(COLLECT_DEVCONTAINERS, shared(COLLECT_DEVCONTAINERS) === false))));
  const sections = setup === "devcontainers" ? [containers, mode, agents] : [mode, agents, containers];
  return v_flex().w_full().gap(22).children(sections.filter(Boolean));
}
