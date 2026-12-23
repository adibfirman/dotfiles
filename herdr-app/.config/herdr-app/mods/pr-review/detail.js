// PR Review action header & alert callouts rendered above the shared `prs` detail view.
import { div } from "gpui-kit";
import { v_flex, h_flex } from "gpui-base";
import { STEPS, needsYou, ago } from "./model.js";

const alpha = (hex, a) => (/^#[0-9a-f]{6}$/i.test(hex) ? hex + Math.round(a * 255).toString(16).padStart(2, "0") : hex);

export function pillButton(t, id, label, onClick, kind = "secondary", enabled = true) {
  const primary = kind === "primary" || kind === "danger";
  const bg = kind === "danger" ? t.blocked : primary ? t.accent : t.raised;
  const fg = kind === "danger" ? t.background : primary ? t.accent_foreground : t.foreground;
  return div().id(id).h(26).px(10).flex().flex_none().items_center().gap(6).rounded(0).border_1().border_color(primary ? bg : t.border)
    .bg(bg).text_size(12).text_color(fg)
    .when(enabled, (e) => e.cursor_pointer().hover((s) => primary ? s.opacity(0.88) : s.bg(t.hover).border_color(t.accent)).on_click(onClick))
    .when(!enabled, (e) => e.opacity(0.5))
    .child(label);
}

function badge(text, color) {
  return div().flex_none().px(7).py(1).rounded(0).text_size(11).bg(alpha(color, 0.16)).text_color(color).child(text);
}

function verdictBadge(t, verdict, dismissed) {
  if (!verdict && !dismissed) return null;
  const label = dismissed ? `${verdict || "review"} · dismissed` : verdict.replace("_", " ");
  const color = dismissed ? t.blocked : verdict === "approve" ? t.done : verdict === "request_changes" ? t.blocked : t.muted;
  return badge(label, color);
}

function renderActions(t, card, onAction) {
  const row = h_flex().gap(6).items_center().flex_wrap();
  if (card.step === STEPS.INBOX) {
    row.child(pillButton(t, "act-review", "Start review", () => onAction("start-review", card), "primary"));
  } else if (card.step === STEPS.CLONING) {
    row.child(pillButton(t, "act-cloning", "Cloning…", () => {}, "secondary", false));
    row.child(pillButton(t, "act-cancel", "Cancel", () => onAction("cancel-review", card)));
  } else if (card.step === STEPS.REVIEWING) {
    if (card.terminal) row.child(pillButton(t, "act-watch", "Watch agent", () => onAction("peek", card), "primary"));
    row.child(pillButton(t, "act-cancel", "Cancel", () => onAction("cancel-review", card)));
  } else if (card.step === STEPS.DRAFT) {
    row.child(pillButton(t, "act-approve-draft", "Approve & Post", () => onAction("approve-draft", card), "primary"));
    if (card.terminal) row.child(pillButton(t, "act-tweak", "Watch / Tweak agent", () => onAction("peek", card)));
    row.child(pillButton(t, "act-reject-draft", "Reject", () => onAction("cancel-review", card)));
  } else if (card.step === STEPS.ASKS) {
    if (card.terminal) row.child(pillButton(t, "act-answer", "Answer agent", () => onAction("peek", card), "primary"));
    row.child(pillButton(t, "act-retry", "Retry review", () => onAction("start-review", card)));
  } else if (card.step === STEPS.FAILED) {
    row.child(pillButton(t, "act-retry", "Retry review", () => onAction("start-review", card), "primary"));
  } else if (card.step === STEPS.WAITING) {
    row.child(pillButton(t, "act-rereview", "Re-review", () => onAction("start-review", card), needsYou(card) ? "primary" : "secondary"));
    if (needsYou(card) && !card.dismissed) {
      row.child(pillButton(t, "act-seen", "Mark seen", () => onAction("mark-seen", card)));
    }
  }
  row.child(pillButton(t, "act-open-pr", "Open PR", () => onAction("open-url", card.url)));
  if (card.threadUrl) row.child(pillButton(t, "act-open-thread", "Open thread", () => onAction("open-url", card.threadUrl)));
  if (card.step !== STEPS.REVIEWING && card.step !== STEPS.CLONING) {
    row.child(pillButton(t, "act-edit-thread", card.threadUrl ? "Edit thread" : "Add thread", () => onAction("edit-thread", card)));
  }
  row.child(pillButton(t, "act-drop", "Drop", () => onAction("drop", card), "danger"));
  return row;
}

export function renderCardHeader({ t, card, onAction, onOpenUrl }) {
  const vb = verdictBadge(t, card.verdict, card.dismissed);
  return v_flex().w_full().flex_none().px(14).py(10).gap(8).border_b(1).border_color(t.border).bg(t.surface)
    .child(h_flex().w_full().gap(8).items_center().justify_between().flex_wrap()
      .child(renderActions(t, card, onAction))
      .when(Boolean(vb), (e) => e.child(vb)))
    .when(card.step === STEPS.DRAFT && Boolean(card.draft), (e) => {
      const d = card.draft;
      const stageText = d.stage === "publish" ? "Publish to Channel" : `Submit PR · ${String(d.verdict || "").replace("_", " ")}`;
      const meta = [];
      if (d.commentsCount > 0) meta.push(`Inline comments: ${d.commentsCount}`);
      if (d.replyPreview) meta.push(`Channel reply: ${d.replyPreview}`);
      return e.child(v_flex().p(8).gap(4).border_1().border_color(t.accent).bg(alpha(t.accent, 0.1))
        .child(div().text_size(11).font_semibold().text_color(t.accent).child(`Draft ready · ${stageText}`))
        .when(Boolean(d.summary), (x) => x.child(div().text_size(12).text_color(t.foreground).child(d.summary)))
        .when(meta.length > 0, (x) => x.child(div().text_size(11.5).text_color(t.muted).child(meta.join("   ·   ")))));
    })
    .when(card.step === STEPS.ASKS && Boolean(card.question), (e) => e.child(v_flex().p(8).gap(2).border_1().border_color(t.working).bg(alpha(t.working, 0.1))
      .child(div().text_size(11).font_semibold().text_color(t.working).child("Agent asks"))
      .child(div().text_size(12).text_color(t.foreground).child(card.question))))
    .when(card.step === STEPS.FAILED && Boolean(card.error), (e) => e.child(v_flex().p(8).gap(2).border_1().border_color(t.blocked).bg(alpha(t.blocked, 0.1))
      .child(div().text_size(11).font_semibold().text_color(t.blocked).child("Review failed"))
      .child(div().text_size(12).text_color(t.foreground).child(card.error))))
    .when(Boolean(card.mentionText || card.threadUrl), (e) => e.child(h_flex().w_full().gap(8).items_center().text_size(11.5).text_color(t.muted)
      .child(div().flex_none().font_semibold().child(card.sourceLabel || "Source"))
      .when(Boolean(card.mentionedAt), (x) => x.child(div().flex_none().text_color(t.dim).child(ago(card.mentionedAt))))
      .when(Boolean(card.mentionText), (x) => x.child(div().flex_1().min_w(0).truncate().text_color(t.foreground).child(card.mentionText.replace(/\s+/g, " "))))
      .when(Boolean(card.threadUrl), (x) => x.child(div().id("hdr-thread-link").flex_none().text_color(t.accent).cursor_pointer().on_click(() => onOpenUrl(card.threadUrl)).child("Thread ↗")))));
}
