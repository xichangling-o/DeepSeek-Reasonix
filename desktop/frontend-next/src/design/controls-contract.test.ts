import { describe, expect, it } from "vitest";

const SHEETS = import.meta.glob(["./*.css", "../styles/*.css"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const TSX = import.meta.glob("../ui/**/*.tsx", { query: "?raw", import: "default", eager: true }) as Record<string, string>;
const contract = SHEETS["./controls-contract.css"]!;

describe("the shared control families live in one contract", () => {
  it("defines segmented, switch, checkbox, tab, menu, icon and row primitives", () => {
    for (const fragment of [
      ":root .seg {", ":root .seg button {", ":root .sw {", ':root button[role="checkbox"] {',
      ".fbk-tabs > [role=\"tab\"]", ".prefs-nav button", "button[role=\"menuitem\"]",
      ":root .iconbtn {", ".workbench-filelist button",
    ]) expect(contract, fragment).toContain(fragment);
  });

  it("lets two-line scope options wrap inside their buttons", () => {
    const scope = contract.match(/:root \.seg\.scope button \{[^}]+\}/)?.[0] ?? "";
    expect(scope).toContain("flex: 1 1 auto");
    expect(scope).toContain("height: auto");
    expect(scope).toContain("white-space: normal");
    expect(scope).toContain("overflow-wrap: anywhere");
    const desc = contract.match(/:root \.seg\.scope button i \{[^}]+\}/)?.[0] ?? "";
    expect(desc).toContain("white-space: normal");
  });

  it("keeps earlier sheets from redrawing those controls", () => {
    const forbidden: [string, string][] = [
      ["../styles/studio.css", ".switch-control"],
      ["../styles/app.css", ".scope button {"],
      ["../styles/app.css", ".rmtkinds button"],
      ["../styles/app.css", ".mline .tick i"],
      ["../styles/workbench-changes.css", ".workbench-stage:hover"],
      ["./workbench.css", ".blogin-x {"],
      ["./workbench.css", ".workbench-filebar .workbench-save {"],
      ["./notices.css", ".preset-confirm .pc-x"],
      ["./feedback.css", ".fbk-icon {"],
      ["./settings.css", ".mkc-x {"],
      ["./recovery.css", ".ns-dlg .ns-x"],
      ["./plan.css", ".compose .studio-todo-close {"],
      ["./rows.css", ".ds-row .ds-more:hover"],
      ["./composer.css", ".mode-menu button.mi {"],
      ["./terminal.css", ".term-menu > button {"],
      ["./aurora.css", '.prefs-nav button[aria-selected="true"] {'],
      ["./aurora.css", ".sessrow.ds-row[data-on]"],
    ];
    const found: string[] = [];
    for (const [file, needle] of forbidden) {
      const sheet = SHEETS[file];
      expect(sheet, `${file} missing`).toBeTruthy();
      if (sheet!.includes(needle)) found.push(`${file}: ${needle}`);
    }
    expect(found).toEqual([]);
  });

  it("uses the shared switch and segmented classes in the components", () => {
    expect(TSX["../ui/AddProvider.tsx"]).not.toContain("switch-control");
    expect(TSX["../ui/AddProvider.tsx"]).toContain('className="sw"');
    expect(TSX["../ui/AddServer.tsx"]).toContain('className="scope seg"');
    expect(TSX["../ui/Hooks.tsx"]).toContain('className="scope seg"');
    expect(TSX["../ui/Remotes.tsx"]).toContain('className="rmtkinds seg"');
    expect(TSX["../ui/MemoryProactiveRow.tsx"]).toContain('className="memproactive-seg seg"');
  });

  it("puts the migrated close and row icon buttons on the shared icon button class", () => {
    for (const file of [
      "PresetLeave.tsx", "Feedback.tsx", "FeedbackDetail.tsx", "MarketConfirm.tsx", "RewindNotice.tsx",
      "BrowserLogin.tsx", "BroughtResults.tsx", "WorktreeChip.tsx", "RenameSession.tsx", "NativeSessionImport.tsx",
      "BackupRestore.tsx", "PlanFold.tsx", "PaneTabs.tsx", "WorkbenchPanel.tsx", "WorkbenchFileBar.tsx",
      "SessionRowActions.tsx", "Workspaces.tsx", "document/PdfPreview.tsx", "document/OfficePreview.tsx",
    ]) {
      const source = TSX[`../ui/${file}`];
      expect(source, `${file} missing`).toBeTruthy();
      expect(source, file).toContain("iconbtn");
    }
  });
});
