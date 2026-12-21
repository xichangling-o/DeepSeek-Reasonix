// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import "./testkit";
import { Confirm } from "./WorkspaceConfirm";

afterEach(cleanup);

describe("Confirm", () => {
  it("marks a dangerous question on the row and its buttons use the shared vocabulary", async () => {
    const onGo = vi.fn();
    const onCancel = vi.fn();
    const { container } = render(
      <Confirm what="删除会话" hint="它的面板会先关掉" go="删除" danger onGo={onGo} onCancel={onCancel} />,
    );
    const row = container.querySelector(".wsconfirm");
    expect(row?.hasAttribute("data-danger")).toBe(true);
    const buttons = [...container.querySelectorAll("button")];
    expect(buttons.map((b) => b.className)).toEqual(["btn sm", "btn sm"]);
    expect(buttons[0].hasAttribute("data-danger")).toBe(false);
    expect(buttons[1].hasAttribute("data-danger")).toBe(true);
    await userEvent.click(buttons[1]);
    await userEvent.click(buttons[0]);
    expect(onGo).toHaveBeenCalledTimes(1);
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("keeps a non-danger removal question unmarked", () => {
    const { container } = render(
      <Confirm what="移除项目" go="移除" onGo={vi.fn()} onCancel={vi.fn()} />,
    );
    expect(container.querySelector(".wsconfirm")?.hasAttribute("data-danger")).toBe(false);
    const buttons = [...container.querySelectorAll("button")];
    expect(buttons.every((b) => b.className === "btn sm")).toBe(true);
    expect(buttons.every((b) => !b.hasAttribute("data-danger"))).toBe(true);
  });
});
