import { memo } from "react";
import { t } from "../../i18n";
import type { ReviewReportView } from "../../state/session";
import type { ReviewFindingView } from "../../state/session_types";
import { NoteCard } from "./NoteCard";

// The severity ladder the review skills write. Everything else falls back to
// the plain finding row, so a reviewer's own tag still reads instead of vanishing.
const SEVERITY_ORDER = ["blocking", "should-fix", "nits", "info"] as const;

const SEVERITY_KEY: Record<string, string> = {
  blocking: "chat.review_severity_blocking",
  "should-fix": "chat.review_severity_should_fix",
  nits: "chat.review_severity_nits",
  info: "chat.review_severity_info",
  critical: "chat.review_severity_blocking",
  high: "chat.review_severity_should_fix",
  medium: "chat.review_severity_should_fix",
  low: "chat.review_severity_nits",
};

const VERDICT_KEY: Record<string, string> = {
  pass: "chat.review_verdict_pass",
  warn: "chat.review_verdict_warn",
  block: "chat.review_verdict_block",
};

const KIND_KEY: Record<string, string> = {
  review: "chat.review_results",
  security: "chat.review_security",
};

function severityRank(severity: string): number {
  const key = severity.toLowerCase();
  const idx = SEVERITY_ORDER.indexOf(key as (typeof SEVERITY_ORDER)[number]);
  if (idx >= 0) return idx;
  if (SEVERITY_KEY[key]) return SEVERITY_ORDER.indexOf(SEVERITY_KEY[key].replace("chat.review_severity_", "").replace("_", "-") as (typeof SEVERITY_ORDER)[number]);
  return SEVERITY_ORDER.length;
}

// A finding whose path is a workspace file opens it, reusing the same local-ref
// resolver a delivered file uses — one way in, wherever the path came from.
export const ReviewCard = memo(function ReviewCard({
  r, onOpenFile,
}: {
  r: ReviewReportView;
  onOpenFile?: (path: string) => void;
}) {
  const verdict = t(VERDICT_KEY[r.verdict] ?? r.verdict);
  const kind = t(KIND_KEY[r.kind] ?? KIND_KEY.review);
  const sorted = [...r.findings].sort((a, b) => severityRank(a.severity) - severityRank(b.severity));
  const grouped = new Map<string, ReviewFindingView[]>();
  for (const f of sorted) {
    const key = SEVERITY_KEY[f.severity.toLowerCase()] ? f.severity.toLowerCase() : "info";
    const list = grouped.get(key) ?? [];
    list.push(f);
    grouped.set(key, list);
  }
  return (
    <NoteCard
      icon={r.kind === "security" ? "shield" : "fileSearch"}
      level={r.verdict === "block" ? "err" : r.verdict === "warn" ? "warn" : undefined}
      lead={kind}
      strong={verdict}
      meta={r.reviewedPaths.length ? ` · ${r.reviewedPaths.length}` : undefined}
    >
      {grouped.size > 0 && (
        <div className="review-findings">
          {[...grouped.entries()].map(([severity, findings]) => (
            <div className="review-group" key={severity} data-sev={severity}>
              <div className="review-group-h">{t(SEVERITY_KEY[severity] ?? "chat.review_severity_info")}</div>
              {findings.map((f, i) => (
                <div className="review-finding" key={i}>
                  <span className="review-text">{f.summary}</span>
                  {f.path && (
                    <button
                      type="button"
                      className="review-loc"
                      data-action="review.open-file"
                      data-target={f.path}
                      disabled={!onOpenFile}
                      onClick={() => onOpenFile?.(f.path!)}
                      title={f.path}
                    >
                      {f.path}{f.line ? `:${f.line}` : ""}
                    </button>
                  )}
                </div>
              ))}
            </div>
          ))}
        </div>
      )}
      {grouped.size === 0 && <div className="note-text">{t("chat.review_clean")}</div>}
    </NoteCard>
  );
});
