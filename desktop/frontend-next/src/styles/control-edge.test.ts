import { describe, expect, it } from "vitest";

// A control is something a pointer has to find; a card is decoration. The
// control's own boundary is `--control-edge`, which owes 3:1 on every ground.
// What is left on `--border` is the rest: a hover tint, a selected outline, a
// floating panel's own frame.
//
// A pseudo-element is a panel, not a control: the list a select opens is the
// panel's frame, separated by its shadow.
const INTERACTIVE = /\b(input|button|select|textarea|checkbox|radio|switch|toggle|slider|\.btn\b|\.mode\b|\.field\b|\.chip\b|\.tab\b|\.seg\b|\.step\b|\.opt\b|\.act\b|\.act-|\.picker|\.mfind\b|\.mchip|\.tool-|\.kbd\b|\.row-act)/i;
const BORDER = /border(-color)?\s*:\s*[^;]*var\(--border\)/;

const SHEETS = import.meta.glob(["./*.css", "../design/*.css", "../ui/**/*.css"], {
  query: "?raw",
  import: "default",
  eager: true,
}) as Record<string, string>;

interface Hit {
  file: string;
  line: number;
  selector: string;
}

function offenders(): Hit[] {
  const out: Hit[] = [];
  for (const [file, css] of Object.entries(SHEETS)) {
    for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      if (!BORDER.test(m[2]!)) continue;
      const line = css.slice(0, m.index).split("\n").length;
      const selectors = m[1]!.replace(/\s+/g, " ").split(/,(?![^(]*\))/).map((s) => s.trim()).filter(Boolean);
      for (const selector of selectors) {
        if (selector.includes("::")) continue;
        if (INTERACTIVE.test(selector)) out.push({ file, line, selector: selector.replace(/\s*\{$/, "").trim() });
      }
    }
  }
  return out;
}

describe("a control's own boundary", () => {
  const hits = offenders();

  it("draws no control's boundary with --border", () => {
    expect(
      hits.map((h) => `  ${h.file}:${h.line} ${h.selector}`),
      `controls still drawing their boundary with --border: ${hits.length}`,
    ).toEqual([]);
  });

  it("draws the settings inputs, the picker, the checkboxes and the switches with a control token", () => {
    for (const [file, fragment, token] of [
      ["./kit.css", ".prefs-main :is(input", "var(--control-edge)"],
      ["./kit.css", "select:not([multiple]) {", "var(--control-edge)"],
      ["../design/controls-contract.css", 'button[role="checkbox"] {', "var(--control-edge)"],
      ["../design/controls-contract.css", ".sw {", "var(--faint)"],
    ] as const) {
      const css = SHEETS[file]!;
      const at = css.indexOf(fragment);
      expect(at, `${fragment} not found in ${file}`).toBeGreaterThan(-1);
      const body = css.slice(at, css.indexOf("}", at));
      expect(body, `${fragment} does not carry ${token}`).toContain(token);
    }
  });
});
