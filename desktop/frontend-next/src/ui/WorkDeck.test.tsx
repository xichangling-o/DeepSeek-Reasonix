// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import "./testkit";
import { WorkDeck } from "./WorkDeck";
import type { JobEntry, JobOutput } from "../port/port";
import type { Task } from "./panels/Agents";

afterEach(cleanup);

const subagent = (over: Partial<Task> = {}): Task => ({
  t: "tool",
  id: "i-explore",
  running: true,
  tool: {
    id: "call-explore",
    name: "use_capability",
    resolvedName: "task",
    readOnly: true,
    profile: { name: "explore" },
    args: JSON.stringify({ description: "查编码路径" }),
    startedAt: Date.now() - 42_000,
  },
  children: [
    { id: "c1", name: "read_file", args: JSON.stringify({ path: "internal/provider/retry.go" }), readOnly: true, durationMs: 300 },
    { id: "c2", name: "edit_file", args: JSON.stringify({ path: "scripts/export.py" }), readOnly: false, durationMs: 600 },
  ],
  ...over,
} as unknown as Task);

const job = (over: Partial<JobEntry> = {}): JobEntry => ({
  id: "job-1",
  kind: "bash",
  label: "pytest",
  description: "后台单元测试",
  detail: "pytest tests/ -q -m unit",
  status: "running",
  startedAt: Date.now() - 18_000,
  tail: "collected 12 items",
  ...over,
});

const output = (text: string, status = "running"): JobOutput => ({ text, status, bytes: text.length, truncated: false });

it("shows subthreads and background jobs, switches the selected log and filters types", async () => {
  const readJob = vi.fn(async () => output("compile ok\n12 passed"));
  const onCancelJob = vi.fn(async () => {});
  render(<WorkDeck tasks={[subagent()]} jobs={[job()]} readJob={readJob} onCancelJob={onCancelJob} onOpenRun={async () => true} />);

  expect(screen.getByText("⑂ explore").closest(".wd-chip")?.getAttribute("data-state")).toBe("running");
  expect(screen.getByText("后台单元测试").closest(".wd-chip")?.getAttribute("data-state")).toBe("running");
  expect(screen.getByText("1 子线程，1 后台任务运行中")).toBeTruthy();
  expect(screen.getByTestId("work-deck").querySelector(".wd-log")?.textContent).toContain("✓ read_file internal/provider/retry.go");
  expect(screen.getByTestId("work-deck").querySelector(".wd-log")?.textContent).toContain("✓ edit_file scripts/export.py");

  fireEvent.click(screen.getByRole("button", { name: "后台单元测试" }));
  await waitFor(() => expect(screen.getByTestId("work-deck").querySelector(".wd-log")?.textContent).toContain("compile ok"));
  expect(screen.getByText("pytest tests/ -q -m unit", { selector: ".wd-cmd" })).toBeTruthy();
  expect(screen.getByRole("button", { name: "停止" })).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "停止" }));
  expect(onCancelJob).toHaveBeenCalledWith("job-1");

  fireEvent.click(screen.getByRole("button", { name: "子线程" }));
  expect(document.querySelectorAll(".wd-chip").length).toBe(1);
  expect(screen.getByText("⑂ explore")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "后台任务" }));
  expect(screen.getByRole("button", { name: "后台单元测试" }).getAttribute("data-kind")).toBe("job");
});

it("collapses and expands the log, and returns nothing when there is no work", () => {
  const { rerender, container } = render(<WorkDeck tasks={[]} jobs={[]} />);
  expect(container.firstChild).toBeNull();

  rerender(<WorkDeck tasks={[subagent()]} jobs={[]} />);
  expect(screen.getByTestId("work-deck").querySelector(".wd-log")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: /收起/ }));
  expect(screen.getByTestId("work-deck").querySelector(".wd-log")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: /展开/ }));
  expect(screen.getByTestId("work-deck").querySelector(".wd-log")).toBeTruthy();
});

it("opens the full subagent transcript and the full job view through their callbacks", async () => {
  const onOpenRun = vi.fn(async () => true);
  const onOpenJob = vi.fn();
  render(<WorkDeck tasks={[subagent()]} jobs={[job()]} readJob={async () => output("ok")} onOpenRun={onOpenRun} onOpenJob={onOpenJob} />);

  fireEvent.click(screen.getByRole("button", { name: "完整视图" }));
  await waitFor(() => expect(onOpenRun).toHaveBeenCalledWith("call-explore"));

  fireEvent.click(screen.getByRole("button", { name: "后台单元测试" }));
  fireEvent.click(screen.getByRole("button", { name: "完整视图" }));
  expect(onOpenJob).toHaveBeenCalledTimes(1);
  expect(onOpenJob.mock.calls[0]?.[0]?.id).toBe("job-1");
});
