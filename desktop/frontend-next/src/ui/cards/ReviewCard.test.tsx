// @vitest-environment jsdom
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { ReviewCard } from "./ReviewCard";

afterEach(cleanup);

const REPORT = {
  kind: "review",
  verdict: "block",
  reviewedPaths: ["a.go", "b.ts"],
  findings: [
    { severity: "blocking", summary: "nil dereference on empty map", path: "a.go", line: 42 },
    { severity: "nits", summary: "name the magic 8", path: "b.ts", line: 7 },
    { severity: "info", summary: "consider a comment" },
  ],
};

describe("the review card renders a review_report's structured payload", () => {
  it("groups findings by severity with the blocking group first", () => {
    render(<ReviewCard r={REPORT} />);
    const groups = [...document.querySelectorAll(".review-group")].map((g) => g.getAttribute("data-sev"));
    expect(groups).toEqual(["blocking", "nits", "info"]);
    expect(screen.getByText("nil dereference on empty map")).toBeTruthy();
    expect(screen.getByText("必须修复")).toBeTruthy();
  });

  it("renders each finding's location as a button that opens the file", () => {
    const opened: string[] = [];
    render(<ReviewCard r={REPORT} onOpenFile={(path) => opened.push(path)} />);
    const loc = screen.getByText("a.go:42");
    loc.closest("button")!.click();
    expect(opened).toEqual(["a.go"]);
  });

  it("disables the location button when no file opener exists", () => {
    render(<ReviewCard r={REPORT} />);
    const loc = document.querySelector<HTMLButtonElement>(".review-loc")!;
    expect(loc.disabled).toBe(true);
  });

  it("says clean when the report carries no findings", () => {
    render(<ReviewCard r={{ ...REPORT, verdict: "pass", findings: [] }} />);
    expect(screen.getByText("未发现问题")).toBeTruthy();
    expect(document.querySelector(".review-findings")).toBeNull();
  });

  it("marks a blocking verdict with the error level", () => {
    render(<ReviewCard r={REPORT} />);
    expect(document.querySelector('.note[data-lvl="err"]')).toBeTruthy();
  });

  it("uses the shield icon for a security review", () => {
    render(<ReviewCard r={{ ...REPORT, kind: "security" }} />);
    expect(screen.getByText("安全审查")).toBeTruthy();
  });
});
