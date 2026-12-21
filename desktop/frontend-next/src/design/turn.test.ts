import { describe, expect, it } from "vitest";
import css from "./turn.css?raw";

const rule = (selector: string) => {
  const at = css.indexOf(`${selector} {`);
  return at < 0 ? "" : css.slice(css.indexOf("{", at) + 1, css.indexOf("}", at));
};

const rules = (selector: string) => {
  const out: string[] = [];
  let from = 0;
  for (;;) {
    const at = css.indexOf(`${selector} {`, from);
    if (at < 0) return out;
    const end = css.indexOf("}", at);
    out.push(css.slice(css.indexOf("{", at) + 1, end));
    from = end + 1;
  }
};

describe("the turn follows the boards", () => {
  it("puts the refusal at the left of a pending request and the grants at the right", () => {
    const deny = rule(".flow .call[data-approval] .apv-ft .btn[data-deny]");
    expect(deny).toMatch(/order:\s*-1/);
    expect(deny).toMatch(/margin-right:\s*auto/);
  });

  it("keeps the remember and deny choices quiet outlines beside the one filled CTA", () => {
    const weak = rules(".flow .call[data-approval] .apv-ft .btn[data-weak]")[0] ?? "";
    expect(weak).toMatch(/font-size:\s*var\(--fs-meta\)/);
    const deny = rules(".flow .call[data-approval] .apv-ft .btn[data-deny]")[1] ?? "";
    expect(deny).toMatch(/background:\s*transparent/);
    expect(deny).toMatch(/box-shadow:\s*none/);
    expect(deny).toMatch(/color:\s*var\(--err-ink\)/);
  });

  it("keeps full access warm and the quiet choices dimming while a decision is in flight", () => {
    expect(css).toMatch(/\.apv-ft \.btn\[data-weak\]:disabled,[\s\S]*?\{[^}]*opacity:\s*\.55/);
    const yolo = rule(".flow .call[data-approval] .apv-ft .btn[data-weak][data-yolo]");
    expect(yolo).toMatch(/color:\s*#bd936f/);
    expect(css).toMatch(/:root\[data-theme="light"\] \.flow \.call\[data-approval\] \.apv-ft \.btn\[data-weak\]\[data-yolo\]/);
  });

  it("sets the turn's close at the right edge with a tick", () => {
    expect(rule(".rc[data-worked]")).toMatch(/justify-content:\s*flex-end/);
    expect(rule(".rc[data-worked] .rc-tick")).toMatch(/width:\s*14px/);
  });

  it("paints a stuck, open activity heading in the conversation's own colour so rows scroll under it unseen", () => {
    expect(rule(".activity-group[open] > summary")).toMatch(/background:\s*var\(--surface\)/);
  });
});
