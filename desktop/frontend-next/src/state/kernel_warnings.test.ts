// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from "vitest";
import { isRawKernelWarning, kernelWarningSeen, seeKernelWarning, unseenKernelWarning } from "./kernel_warnings";
import type { RuntimeNotice } from "./session";

const notice = (over: Partial<RuntimeNotice> = {}): RuntimeNotice => ({
  id: "r1",
  level: "warn",
  text: 'warning: skill "x" at /s/x.md has no description',
  ...over,
});

beforeEach(() => localStorage.clear());

describe("raw kernel warnings", () => {
  it("is the code-less warn voice only", () => {
    expect(isRawKernelWarning(notice())).toBe(true);
    expect(isRawKernelWarning(notice({ code: "retry" }))).toBe(false);
    expect(isRawKernelWarning(notice({ level: "info" }))).toBe(false);
  });

  it("an acknowledged warning stays unseen-checked across a fresh session state", () => {
    expect(unseenKernelWarning(notice())).toBe(true);
    seeKernelWarning(notice().text);
    expect(kernelWarningSeen(notice().text)).toBe(true);
    expect(unseenKernelWarning(notice())).toBe(false);
  });

  it("a changed diagnostic is a different warning and is shown again", () => {
    seeKernelWarning(notice().text);
    const changed = notice({ text: 'warning: skill "y" at /t/y.md has no description' });
    expect(unseenKernelWarning(changed)).toBe(true);
  });

  it("coded notices are never held by the store", () => {
    seeKernelWarning(notice().text);
    expect(unseenKernelWarning(notice({ code: "permission_rules_dormant" }))).toBe(true);
  });
});
