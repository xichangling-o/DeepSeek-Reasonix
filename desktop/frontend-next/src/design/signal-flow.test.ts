import { describe, expect, it } from "vitest";
import css from "./signal-flow.css?raw";
import index from "./design.css?raw";
import pane from "../ui/Pane.tsx?raw";

const block = (selector: string) => {
  const at = css.indexOf(selector);
  return at < 0 ? "" : css.slice(css.indexOf("{", at) + 1, css.indexOf("}", at));
};

describe("the running-task flow around the composer", () => {
  it("reuses the existing glowring slot and is imported last in the design layer", () => {
    expect(index.trimEnd().endsWith('@import "./signal-flow.css" layer(design);')).toBe(true);
    expect(pane).toContain('className="glowring"');
    expect(css).toContain(".compose > .glowring");
    expect(css).toContain(".compose > .glowring > i");
  });

  it("stays hidden when idle and only appears while the pane is running", () => {
    const base = block(".compose > .glowring {");
    expect(base).toMatch(/opacity:\s*0/);
    expect(base).toMatch(/visibility:\s*hidden/);
    expect(base).toMatch(/pointer-events:\s*none/);
    expect(base).toMatch(/inset:\s*-1\.5px/);
    const running = block('.pane[data-run="running"] .compose > .glowring {');
    expect(running).toMatch(/opacity:\s*1/);
    expect(running).toMatch(/visibility:\s*visible/);
    expect(css).toMatch(/\.pane\[data-run="running"\] \.compose > \.glowring > i\s*\{\s*animation:\s*flow-spin/);
    expect(css).not.toMatch(/\.pane\[data-run="(halt|idle|done)"\][^{]*glowring/);
  });

  it("draws one 1.5px masked conic comet that adapts to any composer width", () => {
    expect(css).toMatch(/@property --flow-angle/);
    const ring = block(".compose > .glowring > i {");
    expect(ring).toMatch(/padding:\s*1\.5px/);
    expect(ring).toMatch(/conic-gradient\(from var\(--flow-angle\)/);
    expect(ring).toMatch(/mask-composite:\s*exclude/);
    expect(ring).toMatch(/offset-path:\s*none/);
    expect(ring).toMatch(/animation:\s*none/);
    expect(ring).not.toMatch(/width:\s*\d+px/);
    expect(css).toMatch(/--flow-angle:\s*360deg/);
    expect(css).toMatch(/--flow-duration:\s*3\.6s/);
  });

  it("breathes a soft halo and tints the running border", () => {
    expect(css).toMatch(/\.compose > \.glowring::after\s*\{[\s\S]*?box-shadow:[\s\S]*?--flow-halo-1/);
    expect(css).toMatch(/flow-breathe/);
    expect(css).toMatch(/\.pane\[data-run="running"\] \.compose::after\s*\{[\s\S]*?border-color:\s*color-mix\(in srgb, var\(--flow-teal\) var\(--flow-base\)/);
    expect(css).toMatch(/\.pane\[data-run="running"\] \.compose\s*\{[\s\S]*?box-shadow:\s*var\(--flow-run-shadow\)/);
  });

  it("uses the Signal Desk palette in light and dark without hardcoding only one theme", () => {
    expect(css).toMatch(/:root\[data-theme="light"\]:not\(\[data-pack\]\)/);
    expect(css).toMatch(/:root\[data-theme="dark"\]:not\(\[data-pack\]\)/);
    expect(css).toContain("--flow-teal: #08A3B5");
    expect(css).toContain("--flow-teal: #5EE7FF");
    expect(css).toContain("--flow-blue: #8B7CFF");
  });

  it("falls back to a static arc for reduced motion and reduced effects", () => {
    expect(css).toMatch(/@media \(prefers-reduced-motion: reduce\)[\s\S]*?animation:\s*none[\s\S]*?--flow-angle:\s*150deg/);
    expect(css).toMatch(/:root\[data-effects="reduced"\] \.pane\[data-run="running"\] \.compose > \.glowring > i\s*\{[\s\S]*?animation:\s*none/);
    expect(css).toMatch(/:root\[data-effects="reduced"\] \.pane\[data-run="running"\] \.compose > \.glowring::after\s*\{[\s\S]*?animation:\s*none/);
  });
});
