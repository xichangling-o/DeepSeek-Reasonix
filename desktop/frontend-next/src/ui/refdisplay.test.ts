import { describe, expect, it } from "vitest";
import { parseMessageRefs } from "./refdisplay";

describe("message references", () => {
  it("reads external folder tokens as the documents they name", () => {
    const text = "@__reasonix_external_folder/032467b24adf/2026-12/年终结转改造-开发交底说明(4).md @__reasonix_external_folder/032467b24adf/2026-12/逻辑库管理与物理库管理设计方案.md 请先定位并阅读当前工作区";
    const parsed = parseMessageRefs(text);
    expect(parsed.text).toBe("请先定位并阅读当前工作区");
    expect(parsed.refs).toEqual([
      { token: "__reasonix_external_folder/032467b24adf/2026-12/年终结转改造-开发交底说明(4).md", name: "年终结转改造-开发交底说明(4).md", path: "2026-12/年终结转改造-开发交底说明(4).md", kind: "file", source: "external" },
      { token: "__reasonix_external_folder/032467b24adf/2026-12/逻辑库管理与物理库管理设计方案.md", name: "逻辑库管理与物理库管理设计方案.md", path: "2026-12/逻辑库管理与物理库管理设计方案.md", kind: "file", source: "external" },
    ]);
  });

  it("reads a dropped external folder token as a folder", () => {
    const parsed = parseMessageRefs("@__reasonix_external_folder/abc123/2026-12 看看这个目录");
    expect(parsed.text).toBe("看看这个目录");
    expect(parsed.refs).toEqual([
      { token: "__reasonix_external_folder/abc123/2026-12", name: "2026-12", path: "2026-12", kind: "folder", source: "external" },
    ]);
  });

  it("unescapes workspace paths and keeps trailing punctuation in the sentence", () => {
    const parsed = parseMessageRefs("see @docs/my\\ report\\ 2026.pdf.");
    expect(parsed.text).toBe("see.");
    expect(parsed.refs).toEqual([
      { token: "docs/my report 2026.pdf", name: "my report 2026.pdf", path: "docs/my report 2026.pdf", kind: "file", source: "workspace" },
    ]);
  });

  it("reads attachment images and session references as their own kinds", () => {
    const parsed = parseMessageRefs("@.reasonix/attachments/clipboard-1.png @session:20261018-020806-test what did we decide");
    expect(parsed.text).toBe("what did we decide");
    expect(parsed.refs).toEqual([
      { token: ".reasonix/attachments/clipboard-1.png", name: "clipboard-1.png", path: ".reasonix/attachments/clipboard-1.png", kind: "image", source: "attachment" },
      { token: "session:20261018-020806-test", name: "20261018-020806-test", path: "session:20261018-020806-test", kind: "session", source: "session" },
    ]);
  });

  it("reads legacy named references with their display label", () => {
    const parsed = parseMessageRefs("review @[DS30000.sl2](.reasonix/attachments/clipboard-1.sl2) now");
    expect(parsed.text).toBe("review now");
    expect(parsed.refs).toEqual([
      { token: ".reasonix/attachments/clipboard-1.sl2", name: "DS30000.sl2", path: ".reasonix/attachments/clipboard-1.sl2", kind: "file", source: "attachment" },
    ]);
  });

  it("leaves emails, mentions and ordinary prose alone", () => {
    const text = "mail me at a@b.com or @someone about something";
    expect(parseMessageRefs(text)).toEqual({ text, refs: [] });
  });

  it("shows a repeated reference once while removing every spelling from the text", () => {
    const parsed = parseMessageRefs("@docs/a.md read @docs/a.md again");
    expect(parsed.text).toBe("read again");
    expect(parsed.refs).toHaveLength(1);
  });
});
