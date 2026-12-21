// @vitest-environment jsdom
import "./testkit";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { Item } from "../state/session";
import type { Checkpoint } from "../port/port";
import type { LocalRefs } from "./Markdown";
import { UserCard } from "./cards/UserCard";
import { MockPort } from "../port/mock";

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const EXTERNAL = "@__reasonix_external_folder/032467b24adf/2026-12/年终结转改造-开发交底说明(4).md";
const BODY = `${EXTERNAL} 请先定位并阅读当前工作区中最新的设计文档`;

function refs(open = vi.fn()): LocalRefs {
  return { link: () => null, image: () => null, reference: () => open };
}

function draw(text: string, files?: LocalRefs, extra: Partial<Extract<Item, { t: "user" }>> = {}) {
  const item = { t: "user", id: "row", text, ...extra } as Extract<Item, { t: "user" }>;
  return render(<UserCard item={item} files={files} port={new MockPort()} cp={{ turn: 2, prompt: "", files: 0, msgIndex: 5 }} onResend={vi.fn()} />);
}

describe("referenced documents in a user message", () => {
  it("draws the referenced document as a card instead of the opaque token", () => {
    draw(BODY, refs());
    const group = screen.getByRole("group", { name: "引用的文档" });
    expect(group.textContent).toContain("年终结转改造-开发交底说明(4).md");
    expect(group.textContent).toContain("外部引用");
    expect(screen.queryByText(/__reasonix_external_folder/)).toBeNull();
    expect(screen.getByText("请先定位并阅读当前工作区中最新的设计文档")).toBeTruthy();
  });

  it("opens the referenced document through the conversation's file actions", async () => {
    const user = userEvent.setup();
    const open = vi.fn();
    const files = refs(open);
    const spy = vi.spyOn(files, "reference");
    draw(BODY, files);
    await user.click(screen.getByRole("button", { name: "查看 年终结转改造-开发交底说明(4).md" }));
    expect(spy).toHaveBeenCalledWith("__reasonix_external_folder/032467b24adf/2026-12/年终结转改造-开发交底说明(4).md");
    expect(open).toHaveBeenCalledOnce();
  });

  it("copies the raw message verbatim and keeps the raw tokens when rewriting", async () => {
    const user = userEvent.setup();
    const write = vi.spyOn(navigator.clipboard, "writeText");
    draw(BODY, refs());
    await user.click(screen.getByRole("button", { name: "复制" }));
    expect(write).toHaveBeenCalledExactlyOnceWith(BODY);
    await user.click(screen.getByRole("button", { name: "改写" }));
    expect((screen.getByRole("textbox", { name: "改写这条消息" }) as HTMLTextAreaElement).value).toBe(BODY);
  });

  it("keeps an attached image's thumbnail and drops the matching token from the text", () => {
    const path = ".reasonix/attachments/preview.png";
    draw(`@${path} 请看这张图片`, refs(), { attachments: [{ path }] });
    expect(screen.getByRole("img")).toBeTruthy();
    expect(screen.getByText("请看这张图片")).toBeTruthy();
    expect(screen.queryByText(/\.reasonix\/attachments/)).toBeNull();
    expect(screen.queryByRole("button", { name: /查看 preview\.png/ })).toBeNull();
  });

  it("does not offer a card click when the message has no file actions", async () => {
    draw(BODY);
    expect(screen.queryByRole("button", { name: /查看 年终结转/ })).toBeNull();
    expect(screen.getByText("年终结转改造-开发交底说明(4).md")).toBeTruthy();
  });
});

// A long message with several references keeps the copy button reaching the raw text.
it("passes a checkpoint through so a rewritten message still resends exactly", async () => {
  const user = userEvent.setup();
  const onResend = vi.fn(async () => {});
  const item = { t: "user", id: "row2", text: BODY } as Extract<Item, { t: "user" }>;
  const cp: Checkpoint = { turn: 7, prompt: "", files: 1, msgIndex: 9 };
  render(<UserCard item={item} files={refs()} cp={cp} onResend={onResend} />);
  await user.click(screen.getByRole("button", { name: "改写" }));
  await user.click(screen.getByRole("button", { name: "改完重发" }));
  await waitFor(() => expect(onResend).toHaveBeenCalledWith(7, BODY));
});
