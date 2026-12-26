// @vitest-environment jsdom
import { act, cleanup, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { MockPort } from "../port/mock";
import { WorkbenchPanel } from "./WorkbenchPanel";
import "./testkit";

beforeEach(() => vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] }));
afterEach(() => { cleanup(); vi.useRealTimers(); vi.restoreAllMocks(); });

const props = { tabs: [], manual: false, shown: true, scheme: "light" as const, changes: [],
  workspaceRoot: "/fixture", onSurfaces: vi.fn(), onCloseManual: vi.fn(), onExternal: vi.fn() };

function pageVisibility() {
  const state = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
  return (value: DocumentVisibilityState) => act(async () => {
    state.mockReturnValue(value);
    document.dispatchEvent(new Event("visibilitychange"));
  });
}

const minute = () => act(async () => { await vi.advanceTimersByTimeAsync(60_000); });

it("stops listing terminals while hidden and discovers another window's terminal immediately on return", async () => {
  const visibility = pageVisibility();
  const port = new MockPort();
  const list = vi.spyOn(port, "terminals");
  const shells = vi.spyOn(port, "terminalShells");
  render(<WorkbenchPanel {...props} port={port} />);
  await act(async () => {});
  expect(list).toHaveBeenCalledOnce();
  list.mockClear();
  await visibility("hidden");
  await port.openTerminal("bash", 80, 24);
  await minute();
  expect(list).not.toHaveBeenCalled();
  await visibility("visible");
  expect(list).toHaveBeenCalledOnce();
  expect(screen.getByRole("tab", { name: /终端/ })).toBeTruthy();
  expect(shells).toHaveBeenCalledOnce();
});

it("pauses Markdown reads for a hidden window and shows the latest revision on return", async () => {
  const visibility = pageVisibility();
  const port = new MockPort();
  const path = "notes.md";
  const read = vi.spyOn(port, "workspaceFile").mockResolvedValue({ path, content: "# Before", revision: "r1" });
  render(<WorkbenchPanel {...props} port={port} fileRequest={{ path }} />);
  await screen.findByRole("heading", { name: "Before" });
  read.mockClear();
  await visibility("hidden");
  read.mockResolvedValue({ path, content: "# After", revision: "r2" });
  await minute();
  expect(read).toHaveBeenCalledTimes(0);
  await visibility("visible");
  expect(screen.getByRole("heading", { name: "After" })).toBeTruthy();
  expect(read).toHaveBeenCalledOnce();
  await act(async () => { await vi.advanceTimersByTimeAsync(3000); });
  expect(read).toHaveBeenCalledTimes(2);
});

it("does not restart an unfinished first file read on hide or let it replace a newer revision", async () => {
  const visibility = pageVisibility();
  const port = new MockPort();
  const path = "notes.md";
  let finish!: () => void;
  const read = vi.spyOn(port, "workspaceFile")
    .mockReturnValueOnce(new Promise((resolve) => { finish = () => resolve({ path, content: "# Old", revision: "r1" }); }))
    .mockResolvedValue({ path, content: "# New", revision: "r2" });
  render(<WorkbenchPanel {...props} port={port} fileRequest={{ path }} />);
  await act(async () => {});
  expect(read).toHaveBeenCalledOnce();
  await visibility("hidden");
  expect(read).toHaveBeenCalledOnce();
  await visibility("visible");
  await screen.findByRole("heading", { name: "New" });
  await act(async () => finish());
  expect(screen.getByRole("heading", { name: "New" })).toBeTruthy();
  expect(read).toHaveBeenCalledTimes(2);
});

it("stops checking a hidden document and only reloads changed preview bytes on return", async () => {
  const visibility = pageVisibility();
  const port = new MockPort();
  const path = "example.html";
  const file = vi.spyOn(port, "workspaceFile").mockResolvedValue({ path, content: "<b>before</b>", revision: "v1" });
  const info = vi.spyOn(port, "workspacePreviewInfo");
  const content = vi.spyOn(port, "workspacePreviewContent");
  render(<WorkbenchPanel {...props} port={port} fileRequest={{ path }} />);
  const frame = await screen.findByTitle("HTML 静态预览");
  expect(frame.getAttribute("srcdoc")).toContain("before");
  info.mockClear();
  content.mockClear();
  await visibility("hidden");
  await minute();
  expect(info).toHaveBeenCalledTimes(0);
  await visibility("visible");
  expect(info).toHaveBeenCalledOnce();
  expect(content).not.toHaveBeenCalled();
  await visibility("hidden");
  file.mockResolvedValue({ path, content: "<b>after</b>", revision: "v2" });
  await visibility("visible");
  expect(info).toHaveBeenCalledTimes(2);
  expect(content).toHaveBeenCalledOnce();
  expect(frame.getAttribute("srcdoc")).toContain("after");
});
