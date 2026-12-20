import { image, svg } from "gpui-kit";
import { theme } from "herdr";
import { AGENTS } from "./usage-agents.js";

// The agents' own icons, in full color, from the app's home.
// "other": the models that are neither agent's own vendor's (issue #38), a glyph of this mod's.
export const ICON = { ...Object.fromEntries(AGENTS.map((a) => [a.id, a.icon])), other: "mods/agent-usage/other.svg" };
// A one-color glyph (Copilot's, `fill="currentColor"`) is tinted with the theme's text color: as
// an image it would draw black, unseen on a dark theme.
const TINT = new Set(AGENTS.filter((a) => a.tint).map((a) => a.id));
export function agentIcon(agent, size) {
  const provider = agent?.startsWith("cli:") || agent?.startsWith("q:") ? agent.split(":")[1] : agent;
  const icon = Object.hasOwn(ICON, provider) ? provider : "other";
  return (TINT.has(icon) ? svg(ICON[icon]).text_color(theme().foreground) : image(ICON[icon])).w(size).h(size).flex_none();
}
