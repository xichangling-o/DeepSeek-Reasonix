import { describe, expect, it } from "vitest";
import css from "./kinetic.css?raw";

const rule = (selector: string) => {
  const at = css.indexOf(`${selector} {`);
  return at < 0 ? "" : css.slice(css.indexOf("{", at) + 1, css.indexOf("}", at));
};

describe("the primary button's text and states", () => {
  const base = ":is(.kbtn, .act, .btn)[data-primary], .kbtn[data-variant=\"primary\"]";

  it("names its own label colour instead of inheriting the legacy sheet's", () => {
    expect(rule(base)).toMatch(/color:\s*var\(--accent-fg\)/);
  });

  it("drops the gradient fill and dims the label while disabled", () => {
    const disabled = rule(':is(.kbtn, .act, .btn)[data-primary]:disabled, .kbtn[data-variant="primary"]:disabled');
    expect(disabled).toMatch(/background:\s*transparent/);
    expect(disabled).toMatch(/color:\s*var\(--ghost\)/);
    expect(disabled).toMatch(/border-color:\s*var\(--border\)/);
  });

  it("keeps the hover highlight light enough for the label to stay readable", () => {
    const glow = rule(':is(.kbtn, .act, .btn)[data-primary]::after, .kbtn[data-variant="primary"]::after');
    expect(glow).toMatch(/rgb\(255 255 255 \/ \.12\)/);
    const sheen = rule(':is(.kbtn, .act, .btn)[data-primary]:not(.send)::before, .kbtn[data-variant="primary"]:not(.send)::before');
    expect(sheen).toMatch(/rgb\(255 255 255 \/ \.12\)/);
  });
});

describe("the shared quiet and dangerous variants", () => {
  it("gives weak actions a transparent hairline outline and a soft accent hover", () => {
    const weak = rule(":is(.kbtn, .act, .btn)[data-weak]");
    expect(weak).toMatch(/border-color:\s*var\(--hair\)/);
    expect(weak).toMatch(/background:\s*transparent/);
    expect(weak).toMatch(/box-shadow:\s*none/);
    expect(weak).toMatch(/color:\s*var\(--muted\)/);
    const hover = rule(":is(.kbtn, .act, .btn)[data-weak]:hover:not(:disabled)");
    expect(hover).toMatch(/var\(--control-edge\)/);
    expect(hover).toMatch(/color:\s*var\(--text\)/);
  });

  it("gives danger actions a transparent error outline and a wash on hover", () => {
    const danger = rule(":is(.kbtn, .act, .btn)[data-danger]");
    expect(danger).toMatch(/border-color:\s*color-mix\(in srgb, var\(--err\) 55%, transparent\)/);
    // Mixing the error hue with the blue control edge turned every danger
    // outline purple; the outline must stay on the error hue in both themes.
    expect(danger).not.toMatch(/--control-edge|--border\)/);
    expect(danger).toMatch(/background:\s*transparent/);
    expect(danger).toMatch(/box-shadow:\s*none/);
    expect(danger).toMatch(/color:\s*var\(--err-ink\)/);
    const hover = rule(":is(.kbtn, .act, .btn)[data-danger]:hover:not(:disabled)");
    expect(hover).toMatch(/border-color:\s*var\(--err\)/);
    expect(hover).toMatch(/color-mix\(in srgb, var\(--err\) 9%, transparent\)/);
  });

  it("keeps ghost transparent, and keeps all three modifiers off the material base", () => {
    const ghost = rule(":is(.kbtn, .act, .btn).ghost");
    expect(ghost).toMatch(/border-color:\s*transparent/);
    expect(ghost).toMatch(/background:\s*transparent/);
    const material = css.slice(css.indexOf("实体按钮"), css.indexOf("统一动作变体"));
    expect(material).toMatch(/:not\(\[data-weak\]\):not\(\[data-danger\]\)/);
  });
});
