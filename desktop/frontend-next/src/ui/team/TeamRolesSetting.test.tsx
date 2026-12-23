// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import "../testkit";
import { MockPort } from "../../port/mock";
import type { AgentPort } from "../../port/port";
import { TeamRolesSetting } from "./TeamRolesSetting";

afterEach(cleanup);

it("opens the team role dialog from the Settings page and saves through the port", async () => {
  const port = new MockPort();
  const save = vi.spyOn(port, "saveTeamTemplate");
  render(<TeamRolesSetting port={port as unknown as AgentPort} />);
  expect(await screen.findByText("团队角色")).toBeTruthy();
  expect(screen.getByText("启用预设角色或新建自定义角色，团队任务会按启用角色分配并执行")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "管理角色" }));
  expect(await screen.findByText("团队角色设置")).toBeTruthy();
  fireEvent.click(screen.getByLabelText("已启用 探索"));
  fireEvent.click(screen.getByRole("button", { name: "保存设置" }));
  await waitFor(() => expect(save).toHaveBeenCalledOnce());
  expect((save.mock.calls[0][0] as { roles: { id: string; disabled?: boolean }[] }).roles.find((role) => role.id === "explore")?.disabled).toBe(true);
  await waitFor(() => expect(screen.queryByText("团队角色设置")).toBeNull());
});
