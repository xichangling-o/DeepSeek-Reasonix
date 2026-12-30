import { describe, expect, it } from "vitest";
import tokens from "../styles/tokens.css?raw";
import studio from "../styles/studio.css?raw";
import selection from "./selection.css?raw";
import index from "./design.css?raw";
import editor from "../ui/CodeEditor.tsx?raw";

describe("text selection follows the theme", () => {
  it("derives the selection background from the accent in both schemes", () => {
    expect(tokens).toMatch(/--selection-bg: color-mix\(in srgb, var\(--accent\) 26%, transparent\);/);
    expect(tokens).toMatch(/--selection-bg: color-mix\(in srgb, var\(--accent\) 30%, transparent\);/);
  });

  it("paints only the selection background and keeps raw composer glyphs invisible", () => {
    expect(index).toContain('@import "./selection.css" layer(design);');
    const base = selection.match(/(?:^|\n)::selection\s*\{([^}]*)\}/)?.[1] ?? "";
    expect(base).toMatch(/background:\s*var\(--selection-bg\)/);
    expect(base).not.toMatch(/\bcolor\s*:/);
    expect(selection).toContain(".compose .fmain > textarea[data-chips]::selection { color: transparent; }");
  });

  it("uses a translucent chip wash and a selected chip state", () => {
    expect(selection).toMatch(/\.chipmirror \.skillchip \{[^}]*background:\s*color-mix\(in srgb, var\(--brand\) 10%, transparent\)/);
    expect(selection).toMatch(/\.chipmirror \.skillchip\[data-kind="subagent"\] \{[^}]*background:\s*color-mix\(in srgb, var\(--label-agent\) 10%, transparent\)/);
    expect(selection).toMatch(/\.chipmirror \.skillchip\[data-selected\] \{[^}]*background:\s*var\(--accent\)/);
    expect(selection).toMatch(/\.chipmirror \.skillchip\[data-selected\]\[data-kind="subagent"\] \{[^}]*background:\s*var\(--label-agent\)/);
    expect(studio).toMatch(/\.chipmirror \.skillchip \{[^}]*color:\s*var\(--brand\)/);
  });

  it("keeps the code editor on the same selection token", () => {
    expect(editor).toContain('backgroundColor: "var(--selection-bg)"');
  });
});
