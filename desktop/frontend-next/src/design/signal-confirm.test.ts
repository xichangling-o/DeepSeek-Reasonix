import { describe, expect, it } from "vitest";
import css from "./signal-confirm.css?raw";
import legacy from "../styles/signal-confirm.css?raw";
import designIndex from "./design.css?raw";
import legacyIndex from "../styles/legacy.css?raw";

const SURFACES = [
  ".flow .call[data-approval] .apv-ft .btn.btn",
  ".flow .call[data-approval] .apv-yolo-confirm .btn.btn",
  '.flow .call[data-k="plan"] .plan-card-foot .plan-card-btn.plan-card-btn',
  '.wsconfirm[role="alertdialog"] .btn.btn',
  '.preset-confirm[role="alertdialog"] .preset-confirm-actions .btn.btn',
  '.tabconfirm[role="alertdialog"] .a .btn.btn',
  '.rmtconfirm[role="alertdialog"] .btn.btn',
  ".confirm.confirm .act.act",
  '.workbench-close-ask[role="alertdialog"] .btn.btn',
];

// The geometric contract block is the first rule whose selector is the full
// surface list (the base geometry + neutral fill), not a state variant.
const geometry = (() => {
  const at = css.indexOf("gap: 6px;");
  return at < 0 ? "" : css.slice(css.lastIndexOf("{", at) + 1, css.indexOf("}", at));
})();

describe("every confirmation surface shares one button size and state set", () => {
  it("imports after the earlier Signal Desk sheets in both layers so it overrides the legacy prompt shell", () => {
    const confirmAt = designIndex.indexOf('@import "./signal-confirm.css" layer(design);');
    expect(confirmAt).toBeGreaterThan(designIndex.indexOf('@import "./signal-workdeck.css" layer(design);'));
    expect(legacyIndex.trimEnd().endsWith('@import "./signal-confirm.css" layer(legacy);')).toBe(true);
  });

  it("lists every confirmation action in the same unified selector", () => {
    for (const surface of SURFACES) expect(css, surface).toContain(surface);
    expect(css).toMatch(/:root:root :is\([\s\S]*?\.apv-ft \.btn\.btn/);
    expect(css).toMatch(/:is\([\s\S]*?\)::before/);
  });

  it("gives all of them the same 34px geometry, radius, padding and type", () => {
    expect(geometry).toMatch(/height:\s*34px/);
    expect(geometry).toMatch(/min-height:\s*34px/);
    expect(geometry).toMatch(/padding:\s*0 14px/);
    expect(geometry).toMatch(/border-radius:\s*var\(--r-md\)/);
    expect(geometry).toMatch(/font-size:\s*var\(--fs-ui\)/);
    expect(geometry).toMatch(/font-weight:\s*var\(--w-med\)/);
    expect(geometry).toMatch(/background:\s*var\(--sig-fill\)/);
    expect(geometry).toMatch(/box-shadow:\s*none/);
    expect(geometry).toMatch(/transform:\s*none/);
    expect(geometry).toMatch(/border:\s*1px solid transparent/);
    expect(css).not.toMatch(/gradient\(/);
  });

  it("keeps the old mixed 24/28/31/32px confirmation sizes out of the sheet", () => {
    expect(css).not.toMatch(/height:\s*(24|28|31|32)px/);
    expect(css).not.toMatch(/min-height:\s*(24|28|31|32)px/);
  });

  it("gives primary, danger and warning their own wash and keeps hover/focus/disabled shared", () => {
    expect(css).toMatch(/:is\(\[data-primary\]\)\s*\{\s*background:\s*var\(--sig-accent\)/);
    expect(css).toMatch(/:is\(\[data-danger\], \[data-deny\], \.danger\)\s*\{\s*background:\s*var\(--sig-danger-fill\)/);
    expect(css).toMatch(/:is\(\[data-yolo\], \[data-yolo-confirm\]\)\s*\{\s*background:\s*var\(--sig-confirm-warn-wash\)/);
    expect(css).toMatch(/:hover:not\(:disabled\)\s*\{[\s\S]*?transform:\s*none/);
    expect(css).toMatch(/:focus-visible\s*\{\s*outline:\s*2px solid var\(--sig-focus\)/);
    expect(css).toMatch(/:disabled\s*\{[\s\S]*?opacity:\s*\.55/);
    expect(css).toMatch(/:is\(\[data-primary\]\):disabled\s*\{[\s\S]*?background:\s*var\(--sig-fill\)/);
  });

  it("pins the approval shell in the legacy layer without touching ask or plan cards", () => {
    expect(legacy).toContain(".flow .call[data-approval] > .c");
    expect(legacy).toContain(":has(.apv:not([data-sealed]))");
    expect(legacy).toContain("border: 1px solid var(--sig-confirm-card-edge)");
    expect(legacy).toContain("border-radius: var(--r-lg)");
    expect(legacy).not.toContain("!important");
    expect(legacy).not.toContain("data-prompt] > .c");
    expect(legacy).not.toContain("data-k=\"plan\"");
  });
});
