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
    expect(css).toContain(".compose > .glowring > i::before");
  });

  it("stays hidden when idle and only appears while the pane is running", () => {
    const base = block(".compose > .glowring {");
    expect(base).toMatch(/opacity:\s*0/);
    expect(base).toMatch(/visibility:\s*hidden/);
    expect(base).toMatch(/pointer-events:\s*none/);
    expect(base).toMatch(/inset:\s*-4px/);
    const running = block('.pane[data-run="running"] .compose > .glowring {');
    expect(running).toMatch(/opacity:\s*1/);
    expect(running).toMatch(/visibility:\s*visible/);
    expect(css).toMatch(/\.pane\[data-run="running"\] \.compose > \.glowring > i::before\s*\{\s*animation:\s*flow-spin/);
    expect(css).not.toMatch(/\.pane\[data-run="(halt|idle|done)"\][^{]*glowring/);
    expect(css).toMatch(/\.pane\[data-off\] \.compose > \.glowring > i::before\s*\{\s*animation-play-state:\s*paused/);
  });

  it("draws one 4px masked conic comet with a compositor-friendly transform rotation", () => {
    const ring = block(".compose > .glowring > i {");
    expect(ring).toMatch(/padding:\s*4px/);
    expect(ring).toMatch(/mask-composite:\s*exclude/);
    expect(ring).toMatch(/offset-path:\s*none/);
    expect(ring).toMatch(/animation:\s*none/);
    expect(ring).not.toMatch(/width:\s*\d+px/);
    const comet = block(".compose > .glowring > i::before {");
    expect(comet).toMatch(/width:\s*150%/);
    expect(comet).toMatch(/aspect-ratio:\s*1/);
    expect(comet).toMatch(/conic-gradient\(from 0deg/);
    expect(comet).toMatch(/transform:\s*translate\(-50%, -50%\) rotate\(0deg\)/);
    expect(css).toMatch(/@keyframes flow-spin\s*\{\s*to\s*\{\s*transform:\s*translate\(-50%, -50%\) rotate\(360deg\)/);
    expect(css).toMatch(/--flow-duration:\s*2\.8s/);
    expect(css).not.toContain("@property --flow-angle");
  });

  it("keeps the per-frame cost to one transform: no blur filter, no halo animation", () => {
    const rules = css.replace(/\/\*[\s\S]*?\*\//g, "");
    expect(rules).not.toMatch(/drop-shadow|filter:/);
    expect(rules).not.toContain("flow-breathe");
    const halo = block(".compose > .glowring::after {");
    expect(halo).toMatch(/box-shadow:\s*0 0 24px 4px var\(--flow-halo-1\), 0 0 56px 12px var\(--flow-halo-2\)/);
    expect(halo).not.toMatch(/animation/);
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

  it("falls back to a static arc for OS reduced motion, reduced effects and software-rendered launches", () => {
    expect(css).toMatch(/@media \(prefers-reduced-motion: reduce\)[\s\S]*?animation:\s*none[\s\S]*?rotate\(150deg\)/);
    const reduced = block(':root[data-effects="reduced"] .pane[data-run="running"] .compose > .glowring > i::before');
    expect(reduced).toMatch(/animation:\s*none/);
    expect(reduced).toMatch(/transform:\s*translate\(-50%, -50%\) rotate\(150deg\)/);
    const soft = block(':root[data-software] .pane[data-run="running"] .compose > .glowring > i::before');
    expect(soft).toMatch(/animation:\s*none/);
    expect(css).toMatch(/data-software\] \.pane\[data-run="running"\] \.compose > \.glowring::after\s*\{\s*opacity:\s*\.7/);
  });
});
