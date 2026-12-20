// Registry for the Agent Usage dashboard, widget and settings.
//
//   id       the collector's agent, its rows' `agent`, and its --no-<id> flag
//   name     its name in the dialog and the widget; long: in Settings
//   icon     its icon, from the app's home; tint: a one-color glyph (currentColor), drawn in the
//            text color, so it shows in light and dark themes
//   files    where the collector finds its sessions (on every machine, and in dev containers for
//            Claude and Codex), as `~/...`
//   limit    how its limit is read; window: "week" or "month". Usage-only agents omit both.
//   otherRules  whether Other models rules and prices apply to this agent
//   cost     what its side figure is: "usd" (its own cost), "estimate" (≈ dollars from a price
//            table) or "requests" (≈ what its plan counts: AI Credits, or premium requests) or "none"
//
// Each has a switch in Collection, shared `agent-usage.<id>`, on unless false: off,
// the collector doesn't read its files and the widget stops reading its limit.

export const COLLECT_DEVCONTAINERS = "agent-usage.collectDevcontainers";
export const AGY_QUOTA_NETWORK = "agent-usage.agyQuotaNetwork";
export const CODEX_QUOTA_NETWORK = "agent-usage.codexQuotaNetwork";
export const COPILOT_QUOTA_NETWORK = "agent-usage.copilotQuotaNetwork";

export const AGENTS = [
  { id: "claude", name: "Claude", long: "Claude Code", icon: "icons/claude.svg", files: "~/.claude/projects",
    limit: "Weekly and five-hour limits from the Claude Code statusline", window: "week", cost: "usd", otherRules: true },
  { id: "codex", name: "Codex", long: "Codex", icon: "icons/codex.svg", files: "~/.codex/sessions",
    limit: "Rate limits from Codex sessions", window: "week", cost: "estimate", otherRules: true },
  { id: "copilot", name: "Copilot", long: "GitHub Copilot CLI", icon: "icons/copilot.svg", tint: true, files: "~/.copilot/session-state",
    limit: "Newest monthly quota across machines", window: "month", cost: "requests" },
  { id: "opencode", name: "OpenCode", long: "OpenCode", icon: "icons/opencode.svg", tint: true,
    files: "~/.local/share/opencode", cost: "usd" },
  { id: "agy", name: "Agy", long: "Antigravity CLI", icon: "icons/antigravity.svg", files: "~/.gemini/antigravity-cli/brain",
    limit: "Weekly and five-hour limits", window: "week", cost: "none" },
];

export const AGENT_IDS = AGENTS.map((a) => a.id);
export const agentOf = (id) => AGENTS.find((a) => a.id === id) ?? null;
const entry = (agent) => typeof agent === "string" ? agentOf(agent) : agent;
export const hasQuota = (agent) => {
  const a = entry(agent);
  return Boolean(a?.limit && a.window);
};
export const usesOtherRules = (agent) => entry(agent)?.otherRules === true;
export const QUOTA_AGENTS = AGENTS.filter(hasQuota);
export const QUOTA_AGENT_IDS = QUOTA_AGENTS.map((a) => a.id);
export const agentName = (id) => agentOf(id)?.name ?? id;
// The shared key of an agent's switch.
export const agentKey = (id) => `agent-usage.${id}`;
// shared: herdr's shared(). → whether the agent is on, and the agents that are on.
export const agentOn = (shared, id) => shared(agentKey(id)) !== false;
export const agentsOn = (shared) => AGENT_IDS.filter((id) => agentOn(shared, id));
export const quotaAgentsOn = (shared) => QUOTA_AGENT_IDS.filter((id) => agentOn(shared, id));

// Online checks appear beside their corresponding subscription.
export const ONLINE_QUOTAS = [
  { id: "codex", key: CODEX_QUOTA_NETWORK, name: "Codex", method: "Codex CLI" },
  { id: "agy", key: AGY_QUOTA_NETWORK, name: "Antigravity CLI", method: "agy usage --json" },
  { id: "copilot", key: COPILOT_QUOTA_NETWORK, name: "Copilot", method: "Copilot CLI" },
];
