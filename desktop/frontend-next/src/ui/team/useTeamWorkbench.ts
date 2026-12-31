// State for the Team workbench: the board, the template catalog, the enabled
// role draft saved from the dialog, and the background poll that follows a
// running team run. One hook so Pane only wires the pieces.

import { useCallback, useEffect, useMemo, useState } from "react";
import { t } from "../../i18n";
import { HttpError, type AgentPort } from "../../port/port";
import type { TeamBoard, TeamTemplate, TeamTemplatesResponse } from "../../port/team";
import { enabledRoleIds, findTemplate } from "./roles";
import { usePageVisible } from "../shown";

export function useTeamWorkbench(port: AgentPort, tab: string) {
  const [board, setBoard] = useState<TeamBoard | null>(null);
  const [catalog, setCatalog] = useState<TeamTemplatesResponse | null>(null);
  // Which template the next run starts from. The settings dialog can switch
  // this, and a newly saved template becomes the selection, so creating one
  // and running it are one motion.
  const [templateId, setTemplateId] = useState("default");
  const [enabled, setEnabled] = useState<string[] | null>(null);
  const [rolesOpen, setRolesOpen] = useState(false);
  const pageVisible = usePageVisible();

  const refreshBoard = useCallback(() => {
    port.teamBoard().then(setBoard).catch(() => {});
  }, [port]);
  const template = useMemo(() => findTemplate(catalog, templateId), [catalog, templateId]);
  // Which template the next run starts from. Switching also resets the enabled
  // set to the newly selected roster: a stale list would name roles the
  // selected template does not carry, and the run would refuse them.
  const selectTemplate = useCallback((id: string) => {
    setTemplateId(id);
    const next = findTemplate(catalog, id);
    setEnabled(next ? next.roles.filter((role) => !role.disabled).map((role) => role.id) : null);
  }, [catalog]);
  const activeRoles = useMemo(() => enabled ?? enabledRoleIds(template), [enabled, template]);
  const active = !!board?.tasks?.some((task) => task.state === "queued" || task.state === "running");

  const loadCatalog = useCallback(() => {
    port.teamTemplates().then((res) => {
      setCatalog(res);
      setEnabled((prev) => prev ?? enabledRoleIds(findTemplate(res)));
    }).catch(() => {});
  }, [port]);

  useEffect(() => {
    loadCatalog();
  }, [loadCatalog]);
  useEffect(() => {
    if (tab === "team") refreshBoard();
  }, [tab, refreshBoard]);
  useEffect(() => {
    if (tab !== "team" || !active || !pageVisible) return;
    const id = setInterval(refreshBoard, 1200);
    return () => clearInterval(id);
  }, [tab, active, pageVisible, refreshBoard]);

  const openRoles = useCallback(() => {
    setRolesOpen(true);
    if (!catalog) loadCatalog();
  }, [catalog, loadCatalog]);
  const closeRoles = useCallback(() => setRolesOpen(false), []);
  const saveTemplate = useCallback(async (next: TeamTemplate) => {
    const saved = await port.saveTeamTemplate(next);
    // What was just saved is what the next run uses: creating a template and
    // selecting it are one motion, and the strip's count follows.
    setTemplateId(saved.id);
    setCatalog((prev) => {
      if (!prev) return { templates: [saved], profiles: [] };
      const exists = prev.templates.some((item) => item.id === saved.id);
      return {
        ...prev,
        templates: exists ? prev.templates.map((item) => item.id === saved.id ? saved : item) : [...prev.templates, saved],
      };
    });
    setEnabled(saved.roles.filter((role) => !role.disabled).map((role) => role.id));
    setRolesOpen(false);
  }, [port]);
  const teamError = useCallback((e: unknown): unknown => {
    if (e instanceof HttpError) {
      if (e.reason?.code) return e;
      if (e.status === 400) return t("team.error.template_unknown");
      if (e.status === 409) return t("team.error.run_active");
    }
    return e;
  }, []);
  const startRun = useCallback(async (text: string): Promise<{ ok: true } | { ok: false; error: unknown }> => {
    const roles = template ? activeRoles.filter((id) => template.roles.some((role) => role.id === id)) : undefined;
    if (roles && roles.length === 0) return { ok: false, error: t("team.error.no_roles") };
    try {
      await port.startTeamRun({
        goal: text,
        templateId: template?.id ?? templateId,
        ...(roles ? { roles } : {}),
      });
      return { ok: true };
    } catch (e) {
      return { ok: false, error: teamError(e) };
    }
  }, [port, template, templateId, activeRoles, teamError]);

  return {
    board, catalog, template, templateId, selectTemplate, activeRoles, active, rolesOpen,
    refreshBoard, openRoles, closeRoles, saveTemplate, teamError, startRun,
  };
}
