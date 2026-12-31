// The Settings-page entry into the same team-role dialog the composer strip
// and the Team workbench open. One dialog, three ways in.

import { useCallback, useEffect, useMemo, useState } from "react";
import { t } from "../../i18n";
import type { AgentPort } from "../../port/port";
import type { TeamTemplate, TeamTemplatesResponse } from "../../port/team";
import { SettingRow } from "../SettingRow";
import { TeamRoleSettingsDialog } from "./TeamRoleSettingsDialog";
import { findTemplate } from "./roles";

export function TeamRolesSetting({ port }: { port: AgentPort }) {
  const [catalog, setCatalog] = useState<TeamTemplatesResponse | null>(null);
  const [open, setOpen] = useState(false);
  const template = useMemo(() => findTemplate(catalog), [catalog]);
  const load = useCallback(() => {
    void Promise.resolve().then(() => port.teamTemplates()).then(setCatalog).catch(() => {});
  }, [port]);

  useEffect(() => {
    load();
  }, [load]);

  const save = useCallback(async (next: TeamTemplate) => {
    const saved = await port.saveTeamTemplate(next);
    setCatalog((prev) => {
      if (!prev) return { templates: [saved], profiles: [] };
      const exists = prev.templates.some((item) => item.id === saved.id);
      return {
        ...prev,
        templates: exists ? prev.templates.map((item) => item.id === saved.id ? saved : item) : [...prev.templates, saved],
      };
    });
    setOpen(false);
  }, [port]);

  return (
    <>
      <SettingRow id="team-roles" title={t("settings.team_roles")} desc={t("settings.team_roles_hint")}>
        <button
          type="button" className="spill" data-action="settings.team-roles"
          onClick={() => { setOpen(true); if (!catalog) load(); }}
        >
          {t("team.roster_manage")}
        </button>
      </SettingRow>
      {open && template && (
        <TeamRoleSettingsDialog
          template={template} templates={catalog?.templates ?? []} profiles={catalog?.profiles ?? []}
          onSave={save} onClose={() => setOpen(false)}
        />
      )}
    </>
  );
}
