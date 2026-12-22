// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import "./testkit";
import { Composer } from "./Composer";
import { MockPort } from "../port/mock";
import type { AgentPort, ApprovalMode, Preset, SessionStatus } from "../port/port";

afterEach(() => { cleanup(); localStorage.clear(); vi.restoreAllMocks(); });

const status = (over: Partial<SessionStatus> = {}) =>
  ({
    preset: "balanced" as Preset,
    effort: "auto",
    toolApprovalMode: "ask" as ApprovalMode,
    plan: false,
    modelRef: "deepseek/deepseek-v4-pro",
    ...over,
  }) as SessionStatus;

function draw(team: { enabled: number; total: number }, onOpenSettings = vi.fn()) {
  const port = new MockPort();
  const onSubmit = vi.fn(async () => true);
  const onTeamSubmit = vi.fn(async () => true);
  const view = render(
    <Composer
      port={port as unknown as AgentPort}
      status={status()}
      running={false}
      focus={0}
      onSubmit={onSubmit}
      onTeamSubmit={onTeamSubmit}
      team={{ templateId: "default", enabled: team.enabled, total: team.total, onOpenSettings }}
      onChanged={vi.fn()}
      onError={vi.fn()}
    />,
  );
  const box = view.container.querySelector('textarea[aria-label="任务输入"]') as HTMLTextAreaElement;
  return { ...view, box, onSubmit, onTeamSubmit, onOpenSettings };
}

it("keeps the composer compact: the team strip shows the enabled count and opens role settings", () => {
  const { box, onOpenSettings } = draw({ enabled: 6, total: 11 });
  fireEvent.click(screen.getByRole("button", { name: "团队任务" }));
  expect(screen.getByTestId("team-strip")).toBeTruthy();
  expect(screen.getByText("default · 已启用 6/11 角色")).toBeTruthy();
  expect(screen.getByText("按启用角色创建任务")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "角色设置" }));
  fireEvent.click(screen.getByText("default · 已启用 6/11 角色"));
  expect(onOpenSettings).toHaveBeenCalledTimes(2);
  // The textarea stays mounted in the same compact composer; the role panel
  // is not rendered inline.
  expect(screen.queryByText("预设角色")).toBeNull();
  expect(box).toBeTruthy();
});

it("submits team send through onTeamSubmit and never falls through to an ordinary turn", async () => {
  const { box, onSubmit, onTeamSubmit } = draw({ enabled: 2, total: 3 });
  fireEvent.click(screen.getByRole("button", { name: "团队任务" }));
  fireEvent.change(box, { target: { value: "ship the parser", selectionStart: 15 } });
  fireEvent.click(screen.getByRole("button", { name: "开始团队任务" }));
  await waitFor(() => expect(onTeamSubmit).toHaveBeenCalledWith("ship the parser"));
  expect(onSubmit).not.toHaveBeenCalled();
  await waitFor(() => expect(screen.queryByTestId("team-strip")).toBeNull());
});

it("disables starting a team run when no role is enabled", () => {
  const { box } = draw({ enabled: 0, total: 3 });
  fireEvent.click(screen.getByRole("button", { name: "团队任务" }));
  expect(screen.getByText("至少启用 1 个角色")).toBeTruthy();
  fireEvent.change(box, { target: { value: "ship it", selectionStart: 7 } });
  expect((screen.getByRole("button", { name: "开始团队任务" }) as HTMLButtonElement).disabled).toBe(true);
});
