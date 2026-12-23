// Inline forms (Add PR, Edit thread) and 2-tab (General | Workflow) Settings panel for pr-review.
import { div } from "gpui-kit";
import { v_flex, h_flex, Input, Textarea, Scrollbar } from "gpui-base";
import { pillButton } from "./detail.js";

function fieldBox(t, label, hint, state) {
  return v_flex().gap(4)
    .child(h_flex().gap(8).justify_between().text_size(11.5)
      .child(div().font_semibold().text_color(t.muted).child(label))
      .when(Boolean(hint), (e) => e.child(div().text_color(t.dim).child(hint))))
    .child(div().h(32).px(10).flex().items_center().border_1().border_color(t.input).bg(t.background)
      .child(Input.new(state).h_full().text_size(12)));
}

function promptBox(t, label, varsHint, state) {
  return v_flex().gap(4)
    .child(h_flex().gap(8).justify_between().items_center().text_size(11.5)
      .child(div().font_semibold().text_color(t.muted).child(label))
      .when(Boolean(varsHint), (e) => e.child(div().text_size(11).text_color(t.dim).child(varsHint))))
    .child(div().w_full().px(10).py(8).border_1().border_color(t.input).bg(t.background)
      .child(Textarea.new(state).text_size(12)));
}

function toggleChip(t, id, label, on, onClick) {
  return div().id(id).h(26).px(10).flex().flex_none().items_center().border_1()
    .border_color(on ? t.accent : t.border).bg(on ? t.selected : t.raised)
    .text_size(12).text_color(on ? t.foreground : t.muted)
    .cursor_pointer().hover((s) => s.bg(t.hover)).on_click(onClick)
    .child(label);
}

function tabButton(t, id, label, active, onClick) {
  return div().id(id).h(30).px(12).flex().flex_none().items_center()
    .border_b(2).border_color(active ? t.accent : "#00000000")
    .text_size(12.5).font_semibold().text_color(active ? t.foreground : t.muted)
    .cursor_pointer().hover((s) => s.text_color(t.foreground)).on_click(onClick)
    .child(label);
}

function stageCard(t, id, stepNum, title, subtitle, controls, bodyNodes) {
  return v_flex().id(id).w_full().gap(10).p(12).border_1().border_color(t.border).bg(t.surface)
    .child(h_flex().w_full().gap(8).items_center().justify_between().flex_wrap()
      .child(h_flex().gap(8).items_center()
        .child(div().px(6).py(1).bg(t.selected).text_size(11).font_semibold().text_color(t.accent).child(String(stepNum)))
        .child(div().text_size(12.5).font_semibold().text_color(t.foreground).child(title))
        .when(Boolean(subtitle), (e) => e.child(div().text_size(11).text_color(t.dim).child(subtitle))))
      .child(controls))
    .children(bodyNodes);
}

function stageArrow(t) {
  return div().w_full().flex().justify_center().text_size(13).text_color(t.dim).child("↓");
}

export function renderAddPrForm({ t, prIn, threadIn, error, busy, onSubmit, onCancel }) {
  return v_flex().flex_1().min_w(0).h_full().p(20).gap(14).bg(t.background)
    .child(div().text_size(14).font_semibold().text_color(t.foreground).child("Add pull request"))
    .child(fieldBox(t, "PR URL", "Required (https://github.com/owner/repo/pull/123)", prIn))
    .child(fieldBox(t, "Discussion thread URL", "Optional (Slack, Discord, Linear, etc.)", threadIn))
    .when(Boolean(error), (e) => e.child(div().text_size(12).text_color(t.blocked).child(error)))
    .child(h_flex().gap(8)
      .child(pillButton(t, "add-pr-submit", busy ? "Checking…" : "Add PR", onSubmit, "primary", !busy))
      .child(pillButton(t, "add-pr-cancel", "Cancel", onCancel)));
}

export function renderEditThreadForm({ t, card, threadIn, onSubmit, onCancel }) {
  return v_flex().flex_1().min_w(0).h_full().p(20).gap(14).bg(t.background)
    .child(div().text_size(14).font_semibold().text_color(t.foreground).child(`Edit thread link · ${card.repo} #${card.number}`))
    .child(fieldBox(t, "Discussion thread URL", "Leave empty to clear", threadIn))
    .child(h_flex().gap(8)
      .child(pillButton(t, "edit-thread-save", "Save", onSubmit, "primary"))
      .child(pillButton(t, "edit-thread-cancel", "Cancel", onCancel)));
}

function renderGeneralTab({
  t, draft, agents, paths, inputs,
  onToggleSource, onAddAgentSource, onRemoveSource, onPickAgent, onToggleInterval, onToggleNotify,
}) {
  const heading = (text) => div().pt(6).pb(4).border_b(1).border_color(t.border).text_size(11).font_semibold().text_color(t.accent).child(text.toUpperCase());

  return v_flex().w_full().min_w(0).gap(14)
    .child(heading("Review agent"))
    .when(agents.length > 0, (e) => e.child(h_flex().gap(6).flex_wrap()
      .children(agents.filter((a) => a.installed).map((a) => {
        const cmd = a.run?.[0] ?? a.key;
        const active = draft.agent.command === cmd;
        return toggleChip(t, `ag-${a.key}`, a.name, active, () => onPickAgent(cmd));
      }))))
    .child(h_flex().gap(10)
      .child(div().flex_1().child(fieldBox(t, "Command", "CLI binary (claude, codex, gemini…)", inputs.agentCmd)))
      .child(div().flex_1().child(fieldBox(t, "Args", "Space-separated flags", inputs.agentArgs))))

    .child(heading("PR sources"))
    .children(draft.sources.map((src, i) => v_flex().id(`src-row-${i}`).gap(8).p(10).border_1().border_color(t.border).bg(t.surface)
      .child(h_flex().gap(8).items_center()
        .child(toggleChip(t, `src-on-${i}`, src.enabled ? "On" : "Off", src.enabled, () => onToggleSource(i)))
        .child(div().flex_1().text_size(12.5).font_semibold().text_color(t.foreground).child(`${src.label} (${src.type})`))
        .when(draft.sources.length > 1, (e) => e.child(pillButton(t, `src-rm-${i}`, "Remove", () => onRemoveSource(i), "danger"))))
      .when(src.type === "github-search" && Boolean(inputs.sources[i]?.query), (e) =>
        e.child(fieldBox(t, "GitHub search query", "gh search prs syntax", inputs.sources[i].query)))
      .when(src.type === "agent-fetch" && Boolean(inputs.sources[i]?.channels), (e) => v_flex().gap(8)
        .child(fieldBox(t, "Channels / scope", "Comma-separated (e.g. #review-pr)", inputs.sources[i].channels))
        .child(h_flex().gap(10)
          .child(div().flex_1().child(fieldBox(t, "Brief file", "Editable in Workflow tab", inputs.sources[i].brief)))
          .child(div().w(120).child(fieldBox(t, "Look-back days", "1–30", inputs.sources[i].lookBackDays)))))))
    .child(h_flex().gap(8)
      .child(pillButton(t, "src-add-agent", "+ Add chat/agent source", onAddAgentSource)))

    .child(heading("Timers & notifications"))
    .child(h_flex().gap(8).flex_wrap()
      .child(toggleChip(t, "int-autofetch", `Auto fetch: ${draft.intervals.autoFetch ? "On" : "Off"}`, draft.intervals.autoFetch, () => onToggleInterval("autoFetch")))
      .child(toggleChip(t, "int-autocheck", `Auto check: ${draft.intervals.autoCheck ? "On" : "Off"}`, draft.intervals.autoCheck, () => onToggleInterval("autoCheck")))
      .child(toggleChip(t, "not-enabled", `Toasts: ${draft.notifications.enabled ? "On" : "Off"}`, draft.notifications.enabled, () => onToggleNotify("enabled")))
      .child(toggleChip(t, "not-sound", `Sounds: ${draft.notifications.sound ? "On" : "Off"}`, draft.notifications.sound, () => onToggleNotify("sound"))))
    .child(h_flex().gap(10)
      .child(div().flex_1().child(fieldBox(t, "Fetch interval (min)", "5–240", inputs.fetchMin)))
      .child(div().flex_1().child(fieldBox(t, "Check interval (min)", "1–60", inputs.checkMin))))
    .child(div().text_size(11).text_color(t.dim).child(`Config file: ${paths?.configFile ?? ""}`));
}

function renderWorkflowTab({
  t, draft, paths, inputs, briefInputs, onToggleInterval, onSetWorkflow,
}) {
  const wf = draft.workflow;
  const fetchBodies = [];
  draft.sources.forEach((src, i) => {
    if (src.type !== "agent-fetch" || !briefInputs?.sources?.[i]) return;
    fetchBodies.push(promptBox(
      t,
      `${src.label} · ${src.brief}${src.enabled ? "" : " (disabled)"}`,
      "Vars: {{sourceLabel}} {{channels}} {{sinceIso}}",
      briefInputs.sources[i],
    ));
  });
  if (!fetchBodies.length) {
    fetchBodies.push(div().text_size(11.5).text_color(t.dim).child("No agent-fetch sources configured. Add one in General."));
  }

  return v_flex().w_full().min_w(0).gap(8)
    .child(stageCard(
      t, "wf-stage-fetch", 1, "Fetch", "Get PRs from agent sources",
      h_flex().gap(6).items_center()
        .child(toggleChip(t, "wf-fetch-man", "Manual", !draft.intervals.autoFetch, () => { if (draft.intervals.autoFetch) onToggleInterval("autoFetch"); }))
        .child(toggleChip(t, "wf-fetch-auto", `Auto (${draft.intervals.fetchMinutes}m)`, draft.intervals.autoFetch, () => { if (!draft.intervals.autoFetch) onToggleInterval("autoFetch"); })),
      fetchBodies,
    ))
    .child(stageArrow(t))
    .child(stageCard(
      t, "wf-stage-review", 2, "Review", wf.reviewBrief,
      h_flex().gap(6).items_center()
        .child(toggleChip(t, "wf-rev-man", "Manual", wf.reviewMode !== "auto", () => onSetWorkflow("reviewMode", "manual")))
        .child(toggleChip(t, "wf-rev-auto", "Auto", wf.reviewMode === "auto", () => onSetWorkflow("reviewMode", "auto"))),
      [
        h_flex().gap(10).items_end()
          .child(div().w(140).child(fieldBox(t, "Max parallel", "1–5 reviews", inputs.maxParallel)))
          .child(div().flex_1().pb(6).text_size(11).text_color(t.dim).child("Auto runs on INBOX and PRs with new commits or dismissed reviews (skips failed, asks, draft).")),
        promptBox(t, `Prompt (${wf.reviewBrief})`, "Vars: {{pr}} {{url}} {{headSha}} {{threadUrl}}", briefInputs.review),
      ],
    ))
    .child(stageArrow(t))
    .child(stageCard(
      t, "wf-stage-submit", 3, "Submit PR", wf.submitBrief,
      h_flex().gap(6).items_center()
        .child(toggleChip(t, "wf-sub-auto", "Auto", wf.submitMode !== "approval", () => onSetWorkflow("submitMode", "auto")))
        .child(toggleChip(t, "wf-sub-wait", "Wait approval", wf.submitMode === "approval", () => onSetWorkflow("submitMode", "approval"))),
      [
        promptBox(t, `Prompt (${wf.submitBrief})`, "Vars: {{pr}} {{url}} {{headSha}}", briefInputs.submit),
      ],
    ))
    .child(stageArrow(t))
    .child(stageCard(
      t, "wf-stage-publish", 4, "Publish to Channel", wf.publishBrief,
      h_flex().gap(6).items_center()
        .child(toggleChip(t, "wf-pub-auto", "Auto", wf.publishMode === "auto", () => onSetWorkflow("publishMode", "auto")))
        .child(toggleChip(t, "wf-pub-wait", "Wait approval", wf.publishMode === "approval", () => onSetWorkflow("publishMode", "approval")))
        .child(toggleChip(t, "wf-pub-off", "Off", wf.publishMode === "off", () => onSetWorkflow("publishMode", "off"))),
      wf.publishMode === "off"
        ? [div().text_size(11.5).text_color(t.dim).child("Channel replies are turned off.")]
        : [promptBox(t, `Prompt (${wf.publishBrief})`, "Vars: {{pr}} {{url}} {{threadUrl}}", briefInputs.publish)],
    ))
    .child(v_flex().pt(6).gap(2).text_size(11).text_color(t.dim)
      .child(`Prompts saved directly in: ${paths?.briefsDir ?? ""}`)
      .child("Note: ./result.json protocol rules are appended automatically by the runner. Revert any prompt edit with git checkout."));
}

export function renderSettingsPanel({
  t, tab, draft, agents, paths, inputs, briefInputs, error,
  onSwitchTab, onToggleSource, onAddAgentSource, onRemoveSource, onPickAgent,
  onToggleInterval, onToggleNotify, onSetWorkflow, onSave, onCancel,
}) {
  const content = v_flex().w_full().min_w(0).p(20).gap(14)
    .child(h_flex().justify_between().items_center()
      .child(div().text_size(14).font_semibold().text_color(t.foreground).child("PR Review Settings"))
      .child(h_flex().gap(8)
        .child(pillButton(t, "set-save", "Save settings", onSave, "primary"))
        .child(pillButton(t, "set-cancel", "Close", onCancel))))
    .child(h_flex().w_full().gap(4).border_b(1).border_color(t.border)
      .child(tabButton(t, "set-tab-general", "General", tab !== "workflow", () => onSwitchTab("general")))
      .child(tabButton(t, "set-tab-workflow", "Workflow", tab === "workflow", () => onSwitchTab("workflow"))))
    .when(Boolean(error), (e) => e.child(div().text_size(12).text_color(t.blocked).child(error)))
    .child(tab === "workflow"
      ? renderWorkflowTab({ t, draft, paths, inputs, briefInputs, onToggleInterval, onSetWorkflow })
      : renderGeneralTab({ t, draft, agents, paths, inputs, onToggleSource, onAddAgentSource, onRemoveSource, onPickAgent, onToggleInterval, onToggleNotify }));

  return div().relative().flex_1().min_w(0).h_full().min_h(0).overflow_hidden().bg(t.background)
    .child(div().id("pr-settings-scroll").size_full().overflow_y_scroll().child(content))
    .child(Scrollbar.vertical("pr-settings-scroll").mode("always").absolute().inset_0());
}
