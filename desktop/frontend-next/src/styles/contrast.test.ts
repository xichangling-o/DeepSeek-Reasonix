import { describe, expect, it } from "vitest";

const SHEETS = import.meta.glob("./{tokens,studio}.css", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const tokens = SHEETS["./tokens.css"]!;
const studio = SHEETS["./studio.css"]!;

// The Studio loads legacy.css and then design.css, and both carry a light
// scheme. A later sheet wins a tie and one more attribute wins outright, so a
// token's value is decided by specificity and order — not by which file looks
// like the owner. The resolver below is those two rules and nothing else.

type Pick = { css: string; selector: string; specificity: number };

function declarations(css: string, selector: string): Record<string, string> {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const rule = new RegExp(`(?:^|[}\\n])\\s*${escaped}\\s*\\{([^}]*)\\}`, "g");
  const out: Record<string, string> = {};
  for (const m of css.matchAll(rule)) {
    for (const d of m[1]!.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) out[d[1]!] = d[2]!.trim();
  }
  return out;
}

function resolve(picks: Pick[]): Record<string, string> {
  const best = new Map<string, { value: string; specificity: number; order: number }>();
  let order = 0;
  for (const pick of picks) {
    for (const [name, value] of Object.entries(declarations(pick.css, pick.selector))) {
      order += 1;
      const seen = best.get(name);
      if (!seen || pick.specificity > seen.specificity || (pick.specificity === seen.specificity && order > seen.order)) {
        best.set(name, { value, specificity: pick.specificity, order });
      }
    }
  }
  return Object.fromEntries([...best].map(([name, v]) => [name, v.value]));
}

/** A value may name another token; the alias resolves against the same map. */
function literal(value: string, map: Record<string, string>, depth = 0): string {
  const m = /^var\((--[\w-]+)\)$/.exec(value.trim());
  if (!m || depth > 4) return value.trim();
  const next = map[m[1]!];
  return next ? literal(next, map, depth + 1) : value.trim();
}

function light(contrast: string): Record<string, string> {
  const map = resolve([
    { css: tokens, selector: ':root[data-theme="light"]', specificity: 2 },
    { css: studio, selector: ':root[data-theme="light"]', specificity: 2 },
    ...(contrast ? [{ css: tokens, selector: `:root[data-theme="light"][data-contrast="${contrast}"]`, specificity: 3 }] : []),
  ]);
  const out: Record<string, string> = {};
  for (const [name, value] of Object.entries(map)) out[name] = literal(value, map);
  return out;
}

type Rgb = [number, number, number];

function srgbToLinear(c: number): number {
  const v = c / 255;
  return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
}
function linearToSrgb(v: number): number {
  const c = v <= 0.0031308 ? v * 12.92 : 1.055 * Math.pow(v, 1 / 2.4) - 0.055;
  return Math.max(0, Math.min(255, Math.round(c * 255)));
}
function luminance([r, g, b]: Rgb): number {
  return 0.2126 * srgbToLinear(r) + 0.7152 * srgbToLinear(g) + 0.0722 * srgbToLinear(b);
}
function contrast(a: Rgb, b: Rgb): number {
  const [hi, lo] = luminance(a) > luminance(b) ? [luminance(a), luminance(b)] : [luminance(b), luminance(a)];
  return (hi + 0.05) / (lo + 0.05);
}
function oklch(L: number, C: number, H: number): Rgb {
  const h = (H * Math.PI) / 180;
  const a = C * Math.cos(h);
  const b = C * Math.sin(h);
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3;
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3;
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3;
  return [
    linearToSrgb(4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s),
    linearToSrgb(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s),
    linearToSrgb(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s),
  ];
}
function color(value: string): Rgb {
  const hex = /^#([0-9a-f]{6})$/i.exec(value.trim());
  if (hex) {
    const n = hex[1]!;
    return [0, 2, 4].map((i) => parseInt(n.slice(i, i + 2), 16)) as Rgb;
  }
  const lch = /^oklch\(\s*([\d.]+)%\s+([\d.]+)\s+([\d.]+)\s*\)$/.exec(value.trim());
  if (lch) return oklch(parseFloat(lch[1]!) / 100, parseFloat(lch[2]!), parseFloat(lch[3]!));
  throw new Error(`not a colour: ${value}`);
}
function hue(value: string): number {
  const lch = /^oklch\(\s*([\d.]+)%\s+([\d.]+)\s+([\d.]+)\s*\)$/.exec(value.trim());
  if (lch) return parseFloat(lch[3]!);
  const [r, g, b] = color(value).map(srgbToLinear);
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return ((Math.atan2(B, A) * 180) / Math.PI + 360) % 360;
}
function lab(rgb: Rgb): Rgb {
  const R = srgbToLinear(rgb[0]);
  const G = srgbToLinear(rgb[1]);
  const B = srgbToLinear(rgb[2]);
  const f = (t: number) => (t > 0.008856 ? Math.cbrt(t) : 7.787 * t + 16 / 116);
  const x = f((R * 0.4122214708 + G * 0.3576399299 + B * 0.1805108166) / 0.95047);
  const y = f(R * 0.2126 + G * 0.7152 + B * 0.0722);
  const z = f((R * 0.0193308187 + G * 0.1191947798 + B * 0.9505321522) / 1.08883);
  return [116 * y - 16, 500 * (x - y), 200 * (y - z)];
}
function deltaE(a: Rgb, b: Rgb): number {
  const A = lab(a);
  const B = lab(b);
  return Math.hypot(A[0] - B[0], A[1] - B[1], A[2] - B[2]);
}

const INKS = ["--text", "--muted", "--faint", "--ghost"] as const;
const GROUNDS = ["--page", "--surface", "--raised", "--overlay"] as const;

// The floor each ink owes the ground it lands on. Every ink is small text, so
// every step owes AA; a step the reader chose may soften the body, never the
// quiet end.
const FLOOR = {
  normal: { "--text": 4.5, "--muted": 4.5, "--faint": 4.5, "--ghost": 4.5 },
  soft: { "--text": 4.5, "--muted": 4.5, "--faint": 4.5, "--ghost": 4.5 },
  strong: { "--text": 4.5, "--muted": 4.5, "--faint": 4.5, "--ghost": 4.5 },
} as const;

describe("the light theme's ink ladder", () => {
  it("has one owner: the shell states no ink of its own", () => {
    const shell = declarations(studio, ':root[data-theme="light"]');
    for (const ink of INKS) {
      expect(shell[ink], `studio.css states ${ink} for the light scheme`).toBeUndefined();
    }
  });

  it("keeps one hue across every contrast step", () => {
    const steps = ["normal", "soft", "strong"].map((step) => light(step));
    for (const ink of INKS) {
      const hues = steps.map((map) => hue(map[ink]!));
      for (const h of hues) expect(Math.abs(h - hues[0]!), `${ink} changes hue between steps`).toBeLessThan(0.001);
    }
  });

  it("reads at its floor on every ground it lands on", () => {
    for (const [step, floors] of Object.entries(FLOOR)) {
      const map = light(step);
      for (const ink of INKS) {
        for (const ground of GROUNDS) {
          const ratio = contrast(color(map[ink]!), color(map[ground]!));
          expect(ratio, `${ink} on ${ground} at the ${step} step`).toBeGreaterThanOrEqual(floors[ink]);
        }
      }
    }
  });

  it("does not change the surfaces when the step changes", () => {
    const base = light("");
    for (const step of ["normal", "soft", "strong"]) {
      const map = light(step);
      for (const ground of GROUNDS) expect(map[ground], `${ground} moves at the ${step} step`).toBe(base[ground]);
    }
  });

  it("leaves the quiet end where it is in the soft step", () => {
    const base = light("");
    const soft = light("soft");
    expect(soft["--faint"]).toBe(base["--faint"]);
    expect(soft["--ghost"]).toBe(base["--ghost"]);
    expect(contrast(color(soft["--text"]!), color(base["--surface"]!))).toBeLessThan(
      contrast(color(base["--text"]!), color(base["--surface"]!)),
    );
  });

  it("keeps the quiet ink equal to the faint one in every step", () => {
    for (const step of ["", "normal", "soft", "strong"]) {
      const map = light(step);
      expect(map["--ghost"], `ghost differs from faint at the ${step || "unset"} step`).toBe(map["--faint"]);
    }
  });
});

describe("the light theme's meanings", () => {
  const map = light("normal");

  it("reads the control boundary on every ground a control sits on", () => {
    for (const ground of GROUNDS) {
      const ratio = contrast(color(map["--control-edge"]!), color(map[ground]!));
      expect(ratio, `--control-edge on ${ground}`).toBeGreaterThanOrEqual(3);
    }
  });

  it("keeps a decorative stroke decorative", () => {
    expect(contrast(color(map["--border"]!), color(map["--surface"]!))).toBeLessThan(2);
  });

  it("gives the product action a readable label and a readable ground", () => {
    expect(contrast(color(map["--accent-fg"]!), color(map["--accent"]!))).toBeGreaterThanOrEqual(4.5);
    expect(contrast(color(map["--accent-ink"]!), color(map["--accent-wash"]!))).toBeGreaterThanOrEqual(4.5);
    expect(contrast(color(map["--accent"]!), color(map["--surface"]!))).toBeGreaterThanOrEqual(4.5);
  });

  it("gives each status its own readable mark and ink", () => {
    expect(contrast(color(map["--net-ink"]!), color(map["--net-wash"]!))).toBeGreaterThanOrEqual(4.5);
    expect(contrast(color(map["--deleg"]!), color(map["--deleg-wash"]!))).toBeGreaterThanOrEqual(4.5);
    for (const hue of ["--ok", "--warn", "--err"]) {
      expect(contrast(color(map[hue]!), color(map["--surface"]!)), `${hue} on the surface`).toBeGreaterThanOrEqual(3);
    }
    for (const ink of ["--ok-ink", "--warn-ink", "--err-ink"]) {
      expect(contrast(color(map[ink]!), color(map["--surface"]!)), `${ink} on the surface`).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("keeps the five chart series apart and readable", () => {
    const cats = ["--cat-1", "--cat-2", "--cat-3", "--cat-4", "--cat-5"];
    for (const cat of cats) {
      expect(contrast(color(map[cat]!), color(map["--surface"]!)), `${cat} on the surface`).toBeGreaterThanOrEqual(3);
    }
    for (let i = 0; i < cats.length; i += 1) {
      for (let j = i + 1; j < cats.length; j += 1) {
        const d = deltaE(color(map[cats[i]!]!), color(map[cats[j]!]!));
        expect(d, `${cats[i]} against ${cats[j]}`).toBeGreaterThanOrEqual(15);
      }
    }
  });

  it("does not paint a decorative role with a status hue", () => {
    expect(map["--link"]).toBe(map["--accent"]);
    expect(map["--brand"]).toBe(map["--accent"]);
    expect(map["--halo"]).toBe(map["--accent"]);
  });
});
