import type { Tool } from "../port/wire";
import type { ReviewFindingView, ReviewReportView } from "./session_types";

// The review card reads the call's own arguments: a review_report's payload is the
// structured report, and its textual receipt is only an echo of it.
export function parseReviewReport(tool: Tool): ReviewReportView | null {
  try {
    const a = JSON.parse(tool.args ?? "{}") as {
      kind?: string; verdict?: string; reviewed_paths?: unknown; findings?: unknown;
    };
    const verdict = (a.verdict || "").trim().toLowerCase();
    if (!verdict) return null;
    const paths = Array.isArray(a.reviewed_paths)
      ? a.reviewed_paths.filter((p): p is string => typeof p === "string" && p.trim() !== "").map((p) => p.trim())
      : [];
    const findings = Array.isArray(a.findings)
      ? a.findings.flatMap((f): ReviewFindingView[] => {
          if (!f || typeof f !== "object") return [];
          const rec = f as { severity?: unknown; summary?: unknown; path?: unknown; line?: unknown };
          const summary = typeof rec.summary === "string" ? rec.summary.trim() : "";
          if (!summary) return [];
          return [{
            severity: typeof rec.severity === "string" && rec.severity.trim() ? rec.severity.trim() : "info",
            summary,
            path: typeof rec.path === "string" && rec.path.trim() ? rec.path.trim() : undefined,
            line: typeof rec.line === "number" && Number.isFinite(rec.line) && rec.line > 0 ? rec.line : undefined,
          }];
        })
      : [];
    return {
      kind: (a.kind || "review").trim().toLowerCase(),
      verdict,
      reviewedPaths: paths,
      findings,
    };
  } catch {
    return null;
  }
}
