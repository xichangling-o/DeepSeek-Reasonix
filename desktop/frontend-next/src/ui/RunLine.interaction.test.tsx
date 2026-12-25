// @vitest-environment jsdom
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import "./testkit";
import { RunLine } from "./RunLine";

afterEach(cleanup);

const draw = (over: Partial<Parameters<typeof RunLine>[0]> = {}) =>
  render(<RunLine label="运行中" running blocked={false} since={Date.now() - 12_000} sent={10} received={20} estimated={false} {...over} />);

describe("the run state beside the composer", () => {
  it("prints the running word with the worked clock inside one pill", () => {
    draw();
    const status = screen.getByRole("status");
    expect(status.getAttribute("aria-live")).toBe("polite");
    const word = screen.getByText("运行中", { selector: ".studio-runword" });
    expect(word.classList.contains("sr-only")).toBe(false);
    expect(status.contains(word)).toBe(true);
    expect(status.textContent).toContain("已工作");
    expect(document.querySelector(".studio-runclock")).not.toBeNull();
    expect(document.querySelector(".studio-runicon")).not.toBeNull();
  });

  it("keeps the elapsed clock in the pill and shows the waiting word", () => {
    const idle = draw({ label: "空闲", running: false, since: undefined });
    expect(screen.getByText("空闲").classList.contains("sr-only")).toBe(true);
    expect(document.querySelector(".studio-runstate[data-idle]")).not.toBeNull();
    idle.unmount();
    draw({ label: "等待你的决定", running: true, blocked: true });
    const word = screen.getByText("等待你的决定", { selector: ".studio-runword" });
    expect(word.classList.contains("sr-only")).toBe(false);
    expect(document.querySelector(".studio-runstate[data-waiting]")).not.toBeNull();
    expect(document.querySelector(".studio-runclock")).not.toBeNull();
  });
});
