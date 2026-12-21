import { describe, expect, it } from "vitest";

const SOURCES = import.meta.glob("../ui/**/*.tsx", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const SHEETS = import.meta.glob(["./*.css", "../styles/*.css", "../ui/**/*.css"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;

// Components whose whole job is asking or telling the person something; their
// actions must come from the shared button vocabulary.
const PROMPT_COMPONENTS = [
  "StallBar.tsx", "RuntimeBar.tsx", "ErrorBar.tsx", "AutoArchiveNotice.tsx", "LevelUpNotice.tsx",
  "PostureNote.tsx", "ConnectNote.tsx", "RestoreNotice.tsx", "RootMissingBanner.tsx", "RemoteNotice.tsx",
  "cards/NoticeCard.tsx", "cards/BackgroundJob.tsx", "WorkspaceConfirm.tsx", "CompactNow.tsx",
  "SessionBatch.tsx", "WorkbenchCloseAsk.tsx", "TerminalCloseAsk.tsx", "AgentRunView.tsx", "MemorySuggestRow.tsx",
];

const UNIFIED = /\b(btn|act|kbtn|lnk|spill)\b/;

function buttonTags(source: string): { tag: string; line: number }[] {
  const out: { tag: string; line: number }[] = [];
  for (const m of source.matchAll(/<button\b/g)) {
    let depth = 0;
    let j = m.index!;
    while (j < source.length) {
      if (source[j] === "{") depth += 1;
      else if (source[j] === "}") depth = Math.max(0, depth - 1);
      else if (source[j] === ">" && depth === 0) break;
      j += 1;
    }
    out.push({ tag: source.slice(m.index!, j + 1), line: source.slice(0, m.index!).split("\n").length });
  }
  return out;
}

function classNameOf(tag: string): string | undefined {
  const m = /className=(?:"([^"]*)"|\{([^}]*)\})/.exec(tag);
  return m ? m[1] ?? m[2] ?? "" : undefined;
}

describe("every prompt action comes from the shared button vocabulary", () => {
  it("gives every button in a notice, stall, restore or confirm prompt a unified class", () => {
    const missing: string[] = [];
    for (const name of PROMPT_COMPONENTS) {
      const source = SOURCES[`../ui/${name}`];
      expect(source, `${name} missing from sources`).toBeTruthy();
      for (const { tag, line } of buttonTags(source!)) {
        const cls = classNameOf(tag);
        if (cls === undefined || !UNIFIED.test(cls)) missing.push(`${name}:${line} ${cls ?? "<no className>"}`);
      }
    }
    expect(missing).toEqual([]);
  });

  it("does not regress the shared sheets into drawing bare notice buttons again", () => {
    const forbidden: [string, string][] = [
      ["./notices.css", "> button {"],
      ["./notices.css", ".toast-actions .act {"],
      ["./notices.css", ".preset-confirm-actions .btn {"],
      ["./notices.css", ".gone-acts .btn {"],
      ["./composer.css", ".posturenote button {"],
      ["../ui/RestoreNotice.css", ".restore-notice button {"],
      ["../styles/notice.css", ".notice-bar .nbtn"],
      ["./jobs.css", ".tool-bg-note > button"],
      ["./subagent.css", ".agentrun-note > button"],
      ["./seltools.css", ".sel-tools > button"],
      ["./plan.css", ".studio-todo-acts > button"],
      ["./terminal.css", ".term-exit > button"],
      ["./suggest.css", ".msug-acts > button"],
      ["./workbench.css", ".workbench-state-acts > button"],
      ["./workbench.css", ".bfail .bfail-acts > button"],
      ["./workbench.css", ".workbench-close-ask button"],
      ["../styles/overview.css", ".compact-now .wsconfirm-a button"],
      ["../styles/overview.css", '.errbar[data-cause="root-missing"] > button'],
      ["../styles/overview.css", ".studio-overview-foot > button"],
      ["../styles/overview.css", ".chrome-context-foot > .manage"],
      ["../styles/overview.css", ".chrome-context-foot .compact-now > .btn"],
      ["../styles/studio.css", ".remote-closed button"],
      ["../styles/app.css", ".errbar button"],
      ["../styles/app.css", ".rtbar button"],
      ["../styles/app.css", ".wsconfirm-a button"],
      ["../styles/app.css", ".tabconfirm .a button"],
      ["../styles/app.css", ".rmtconfirm button"],
      ["../styles/app.css", ".rmtlnk"],
      ["../styles/app.css", ".sharecopy"],
      ["../styles/session-batch.css", ".session-batch-head button"],
      ["../styles/session-batch.css", ".session-batch-actions button"],
      ["../styles/compact-now.css", ".compact-now .wsconfirm-a button"],
      ["../styles/workbench-changes.css", ".workbench-discard-ask [data-danger]"],
      ["../styles/studio.css", ".session-pop-export > button"],
    ];
    const found: string[] = [];
    for (const [file, needle] of forbidden) {
      const sheet = SHEETS[file];
      expect(sheet, `${file} missing from sheets`).toBeTruthy();
      if (sheet!.includes(needle)) found.push(`${file} still styles ${needle}`);
    }
    expect(found).toEqual([]);
  });

  it("keeps the session export actions on the shared button contract, not menu-row geometry", () => {
    // The menu-row contract sets width:100% and row padding on role=menuitem;
    // the export row's two format actions carry the shared compact weak-button
    // classes instead, so the menu contract must skip them and legacy must not
    // draw a second pill appearance.
    const sheet = SHEETS["./controls-contract.css"]!;
    expect(sheet).toContain(":not(.head):not(.act):not(.btn):not(.kbtn)");
    expect(sheet).toMatch(/\.session-pop-export > button\.act\s*\{[^}]*gap:\s*0/);
    const source = SOURCES["../ui/SessionMenu.tsx"]!;
    const exportButtons = [...source.matchAll(/<button\b[^>]*data-action="session\.export"[^>]*>/g)].map((m) => m[0]);
    expect(exportButtons).toHaveLength(2);
    for (const tag of exportButtons) {
      expect(tag).toMatch(/className="act"/);
      expect(tag).toMatch(/data-weak=""/);
    }
  });

  it("draws every action button as a rounded rectangle, never a capsule", () => {
    const kit = SHEETS["../styles/kit.css"]!;
    const base = /:is\(\.kbtn, \.act, \.btn\)\s*\{([^}]*)\}/.exec(kit)?.[1] ?? "";
    expect(base).toMatch(/border-radius:\s*var\(--r-sm\)/);
    const offenders: string[] = [];
    for (const [file, css] of Object.entries(SHEETS)) {
      for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
        if (!/--r-pill|999px/.test(m[2]!)) continue;
        const selector = m[1]!.replace(/\s+/g, " ").trim();
        if (/(\.btn\b|\.act\b|\.kbtn\b|\.spill\b)/.test(selector)) offenders.push(`${file}: ${selector.slice(0, 80)}`);
      }
    }
    expect(offenders).toEqual([]);
  });

  it("marks the danger confirm row's accent edge in the error hue", () => {
    const sheet = SHEETS["./controls-contract.css"]!;
    expect(sheet).toMatch(/\.wsconfirm\[data-danger\]\s*\{\s*border-left-color:\s*var\(--err\)/);
  });

  it("ratchets classless buttons so a new action picks a shared class instead of hiding", () => {
    const bare: string[] = [];
    for (const [file, source] of Object.entries(SOURCES)) {
      if (file.includes(".test.")) continue;
      for (const { tag, line } of buttonTags(source)) {
        if (classNameOf(tag) === undefined) bare.push(`${file.replace("../ui/", "")}:${line}`);
      }
    }
    // Specialised controls (menu rows, tabs, icon-only triggers) remain custom;
    // a new classless button must either take a unified class or lower this cap.
    expect(bare.length, `classless buttons: ${bare.join(", ")}`).toBeLessThanOrEqual(200);
  });
});
