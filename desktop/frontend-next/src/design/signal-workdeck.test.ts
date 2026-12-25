import { describe, expect, it } from "vitest";
import css from "./signal-workdeck.css?raw";

// The wrapper exists so the deck and composer share one grid cell while the
// workbench is docked. It must only disappear when the whole conversation is
// replaced (full-browser or scene fold), never for a normal docked split.
describe("the workdeck + composer wrapper alongside the docked workbench", () => {
  it("keeps the wrapper in the compose grid row when the pane is docked", () => {
    expect(css).toMatch(/\.pane:has\(> \.pbody\[data-dock\]\) > \.compose-wrap\s*\{\s*grid-area:\s*compose;/);
    expect(css).toMatch(/\.compose-wrap\s*\{\s*display:\s*flex;/);
  });

  it("hides the wrapper only for full-browser or scene folds, not a normal docked panel", () => {
    const rules = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)]
      .filter((m) => m[1].includes(".compose-wrap") && /display:\s*none/.test(m[2]))
      .map((m) => m[1].replace(/\s+/g, " ").trim());
    expect(rules.length).toBeGreaterThan(0);
    for (const selector of rules) {
      for (const part of selector.split(",").map((s) => s.trim()).filter(Boolean)) {
        const legitimate = part.includes('data-browser-size="full"') || part.includes('data-fold~="scene"');
        expect(legitimate, `selector hides the composer in a normal docked split: ${part}`).toBe(true);
      }
    }
  });
});
