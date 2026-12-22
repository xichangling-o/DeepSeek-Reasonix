// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { TeamRoleSettingsDialog } from "./TeamRoleSettingsDialog";
import type { TeamProfile, TeamTemplate } from "../../port/team";

afterEach(cleanup);

const profiles: TeamProfile[] = [
  { id: "explore" }, { id: "review" }, { id: "test" }, { id: "locate" },
  { id: "research" }, { id: "plan" }, { id: "write-up" }, { id: "verify" },
  { id: "coder", defaultGrant: "write" }, { id: "refactor", defaultGrant: "write" },
  { id: "diagnose" }, { id: "security-review" }, { id: "worker" },
];

const template: TeamTemplate = {
  id: "default",
  roles: [
    { id: "explore", profile: "explore", grant: "read" },
    { id: "review", profile: "review", grant: "read" },
    { id: "coder", profile: "coder", grant: "write" },
    { id: "security-auditor", name: "安全审计", description: "security checks", profile: "security-review", grant: "read" },
  ],
};

it("shows preset and custom roles and saves the enabled switches as disabled flags", async () => {
  const onSave = vi.fn().mockResolvedValue(undefined);
  render(<TeamRoleSettingsDialog template={template} profiles={profiles} onSave={onSave} onClose={() => {}} />);
  expect(screen.getByText("探索")).toBeTruthy();
  expect(screen.getByText("安全审计")).toBeTruthy();
  expect(screen.getByText("已启用 4 / 4 个角色")).toBeTruthy();
  fireEvent.click(screen.getByLabelText("已启用 探索"));
  expect(screen.getByText("已启用 3 / 4 个角色")).toBeTruthy();
  fireEvent.click(screen.getByRole("button", { name: "保存设置" }));
  await waitFor(() => expect(onSave).toHaveBeenCalledOnce());
  const saved = onSave.mock.calls[0][0] as TeamTemplate;
  expect(saved.roles.find((role) => role.id === "explore")?.disabled).toBe(true);
  expect(saved.roles.find((role) => role.id === "review")?.disabled).toBe(false);
  expect(saved.roles.find((role) => role.id === "security-auditor")?.name).toBe("安全审计");
});

it("adds, edits and deletes custom roles in the draft before saving", async () => {
  const onSave = vi.fn().mockResolvedValue(undefined);
  render(<TeamRoleSettingsDialog template={template} profiles={profiles} onSave={onSave} onClose={() => {}} />);
  fireEvent.click(screen.getByRole("button", { name: "新建角色" }));
  fireEvent.change(screen.getByLabelText("角色 ID"), { target: { value: "release-notes" } });
  fireEvent.change(screen.getByLabelText("显示名称"), { target: { value: "发布说明" } });
  fireEvent.change(screen.getByLabelText("能力模板"), { target: { value: "write-up" } });
  fireEvent.change(screen.getByLabelText("说明（可选）"), { target: { value: "release notes draft" } });
  fireEvent.click(screen.getByRole("button", { name: "保存角色" }));
  expect(screen.getByText("发布说明")).toBeTruthy();
  expect(screen.getByText("已启用 5 / 5 个角色")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "编辑 安全审计" }));
  fireEvent.change(screen.getByLabelText("显示名称"), { target: { value: "安全评审" } });
  fireEvent.click(screen.getByRole("button", { name: "保存角色" }));
  expect(screen.getByText("安全评审")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "删除 安全评审" }));
  expect(screen.queryByText("安全评审")).toBeNull();
  expect(screen.getByText("已启用 4 / 4 个角色")).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: "保存设置" }));
  await waitFor(() => expect(onSave).toHaveBeenCalledOnce());
  const saved = onSave.mock.calls[0][0] as TeamTemplate;
  expect(saved.roles.find((role) => role.id === "release-notes")).toMatchObject({
    name: "发布说明", profile: "write-up", description: "release notes draft", disabled: false,
  });
  expect(saved.roles.find((role) => role.id === "security-auditor")).toBeUndefined();
});

it("refuses a duplicate role id in the custom role form", () => {
  const onSave = vi.fn();
  render(<TeamRoleSettingsDialog template={template} profiles={profiles} onSave={onSave} onClose={() => {}} />);
  fireEvent.click(screen.getByRole("button", { name: "新建角色" }));
  fireEvent.change(screen.getByLabelText("角色 ID"), { target: { value: "explore" } });
  fireEvent.change(screen.getByLabelText("显示名称"), { target: { value: "重复" } });
  fireEvent.click(screen.getByRole("button", { name: "保存角色" }));
  expect(screen.getByRole("alert").textContent).toBe("角色 ID 已存在，请换一个。");
  expect(onSave).not.toHaveBeenCalled();
});

it("cancels without saving and closes on Escape", () => {
  const onSave = vi.fn();
  const onClose = vi.fn();
  render(<TeamRoleSettingsDialog template={template} profiles={profiles} onSave={onSave} onClose={onClose} />);
  fireEvent.click(screen.getByLabelText("已启用 探索"));
  fireEvent.click(screen.getByRole("button", { name: "取消" }));
  expect(onSave).not.toHaveBeenCalled();
  expect(onClose).toHaveBeenCalledOnce();
  fireEvent.keyDown(window, { key: "Escape" });
  expect(onClose).toHaveBeenCalledTimes(2);
});

it("shows the save refusal when the kernel refuses the template", async () => {
  const onSave = vi.fn().mockRejectedValue(new Error("disk full"));
  render(<TeamRoleSettingsDialog template={template} profiles={profiles} onSave={onSave} onClose={() => {}} />);
  fireEvent.click(screen.getByRole("button", { name: "保存设置" }));
  await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("disk full"));
});
