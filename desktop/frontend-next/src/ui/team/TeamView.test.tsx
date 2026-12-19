// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { TeamView } from "./TeamView";
import type { TeamBoard, TeamTask } from "../../port/team";

afterEach(cleanup);

const task = (over: Partial<TeamTask>): TeamTask => ({
  id: "task/explore",
  title: "explore",
  role: "explore",
  profile: "explore",
  state: "queued",
  updatedAt: 0,
  ...over,
});

const board = (tasks: TeamTask[]): TeamBoard => ({
  schema: 1, sessionId: "s", templateId: "default", goal: "ship it", tasks,
});

it("renders one card per board task with its state label", () => {
  render(
    <TeamView
      goal="ship it" goalStatus="running" board={board([task({}), task({ id: "task/coder", title: "coder", role: "coder", profile: "coder", state: "done" })])}
      canAct onRefresh={() => {}} onRetry={() => {}} onBack={() => {}}
    />,
  );
  expect(screen.getByTestId("team-tasks").children.length).toBe(2);
  expect(screen.getByText("排队中")).toBeTruthy();
  expect(screen.getByText("完成")).toBeTruthy();
});

it("shows the goal the kernel carries, and the empty hint when the board is empty", () => {
  const { rerender } = render(
    <TeamView goal="ship the parser" goalStatus="" board={board([])} canAct onRefresh={() => {}} onRetry={() => {}} onBack={() => {}} />,
  );
  expect(screen.getByText("ship the parser")).toBeTruthy();
  expect(screen.getByText("尚无执行记录。发起一次团队任务后，这里会显示每个角色的节点与状态。")).toBeTruthy();

  rerender(<TeamView goal="" goalStatus="" board={null} canAct onRefresh={() => {}} onRetry={() => {}} onBack={() => {}} />);
  expect(screen.getByText("还没有团队目标。")).toBeTruthy();
});

it("a failed card offers retry only while acting is allowed, and calls onRetry with the task id", () => {
  const onRetry = vi.fn();
  const failed = board([task({ state: "failed" })]);
  const { rerender } = render(<TeamView goal="g" goalStatus="" board={failed} canAct onRefresh={() => {}} onRetry={onRetry} onBack={() => {}} />);
  fireEvent.click(screen.getByRole("button", { name: "重试" }));
  expect(onRetry).toHaveBeenCalledExactlyOnceWith("task/explore");

  rerender(<TeamView goal="g" goalStatus="" board={failed} canAct={false} onRefresh={() => {}} onRetry={onRetry} onBack={() => {}} />);
  expect(screen.queryByRole("button", { name: "重试" })).toBeNull();
});

it("the back and refresh controls answer their callbacks", () => {
  const onBack = vi.fn();
  const onRefresh = vi.fn();
  render(<TeamView goal="g" goalStatus="" board={board([])} canAct onRefresh={onRefresh} onRetry={() => {}} onBack={onBack} />);
  fireEvent.click(screen.getByRole("button", { name: "刷新" }));
  expect(onRefresh).toHaveBeenCalledOnce();
  fireEvent.click(screen.getByRole("button", { name: "返回正文" }));
  expect(onBack).toHaveBeenCalledOnce();
});
