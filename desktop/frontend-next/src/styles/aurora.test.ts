import { describe, expect, it } from "vitest";

const SHEETS = import.meta.glob("../design/aurora.css", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const aurora = SHEETS["../design/aurora.css"]!;

const block = (scheme: "dark" | "light"): string => {
  const start = aurora.indexOf(`:root[data-theme="${scheme}"] {`);
  if (start < 0) return "";
  const end = aurora.indexOf("\n}", start);
  return end < 0 ? "" : aurora.slice(start, end);
};

const token = (scheme: "dark" | "light", name: string): string =>
  new RegExp(`${name}:\\s*([^;]+);`).exec(block(scheme))?.[1]?.trim() ?? "";

function rgb(hex: string): [number, number, number] {
  const n = parseInt(hex.slice(1), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}
function luminance(hex: string): number {
  const f = (c: number) => {
    const v = c / 255;
    return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
  };
  const [r, g, b] = rgb(hex);
  return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b);
}
function contrast(a: string, b: string): number {
  const [hi, lo] = luminance(a) > luminance(b) ? [luminance(a), luminance(b)] : [luminance(b), luminance(a)];
  return (hi + 0.05) / (lo + 0.05);
}

describe("the Aurora Flux layer stays cheap to paint", () => {
  it("adds no backdrop blur and no idle animation loop", () => {
    expect(aurora).not.toMatch(/backdrop-filter\s*:/);
    expect(aurora).not.toMatch(/\binfinite\b/);
    expect(aurora).not.toMatch(/@keyframes\b/);
    expect(aurora).toMatch(/:root\[data-effects="reduced"\]\s*\{\s*--app-bg:\s*var\(--page\);/);
    expect(aurora).toMatch(/prefers-reduced-motion:\s*reduce/);
    expect(aurora).toMatch(/animation:\s*none/);
  });

  it("keeps the primary action and control edges above their contrast floors", () => {
    for (const scheme of ["dark", "light"] as const) {
      // Primary labels sit on a gradient and a white hover sheen; keep margin.
      expect(contrast(token(scheme, "--accent-fg"), token(scheme, "--accent")), `${scheme} accent`).toBeGreaterThanOrEqual(5);
      expect(contrast(token(scheme, "--control-edge"), token(scheme, "--page")), `${scheme} control edge`).toBeGreaterThanOrEqual(3);
    }
  });
});
