// The team role vocabulary shared by the composer strip, the role settings
// dialog and the workbench roster. Preset ids are localized from the message
// catalogue; custom roles carry their own name and description from the
// template stored beside the session.

import { t } from "../../i18n";
import type { TeamProfile, TeamRole, TeamTemplate, TeamTemplatesResponse } from "../../port/team";

export const PRESET_ROLE_IDS = [
  "explore", "review", "tester", "map", "analyze",
  "plan", "write-up", "verify", "coder", "refactor",
] as const;

const PRESET_ROLES = new Set<string>(PRESET_ROLE_IDS);

export const PROFILE_IDS = [
  "explore", "review", "test", "locate", "research", "plan", "write-up",
  "verify", "coder", "refactor", "diagnose", "security-review", "worker",
] as const;

// Literal key tables: the message-table guard reads source strings, so the
// role ids with punctuation stay spelled out here instead of only built at
// runtime.
const PRESET_ROLE_KEYS: Record<string, { name: string; desc: string }> = {
  explore: { name: "team.role.explore.name", desc: "team.role.explore.desc" },
  review: { name: "team.role.review.name", desc: "team.role.review.desc" },
  tester: { name: "team.role.tester.name", desc: "team.role.tester.desc" },
  map: { name: "team.role.map.name", desc: "team.role.map.desc" },
  analyze: { name: "team.role.analyze.name", desc: "team.role.analyze.desc" },
  plan: { name: "team.role.plan.name", desc: "team.role.plan.desc" },
  "write-up": { name: "team.role.write_up.name", desc: "team.role.write_up.desc" },
  verify: { name: "team.role.verify.name", desc: "team.role.verify.desc" },
  coder: { name: "team.role.coder.name", desc: "team.role.coder.desc" },
  refactor: { name: "team.role.refactor.name", desc: "team.role.refactor.desc" },
  // Not a template role: the kernel's own delivery pass merges the roles'
  // results into one final report at the end of a run.
  summary: { name: "team.role.summary.name", desc: "team.role.summary.desc" },
};

const PROFILE_KEYS: Record<string, string> = {
  explore: "team.profile.explore",
  review: "team.profile.review",
  test: "team.profile.test",
  locate: "team.profile.locate",
  research: "team.profile.research",
  plan: "team.profile.plan",
  "write-up": "team.profile.write_up",
  verify: "team.profile.verify",
  coder: "team.profile.coder",
  refactor: "team.profile.refactor",
  diagnose: "team.profile.diagnose",
  "security-review": "team.profile.security_review",
  worker: "team.profile.worker",
};

export const isPresetRole = (id: string): boolean => PRESET_ROLES.has(id);

export function roleName(role: TeamRole): string {
  const keys = PRESET_ROLE_KEYS[role.id];
  if (keys) return t(keys.name);
  return role.name?.trim() || role.id;
}

export function taskRoleName(task: { role: string; title?: string }): string {
  const keys = PRESET_ROLE_KEYS[task.role];
  if (keys) return t(keys.name);
  return task.title?.trim() || task.role;
}

export function roleDescription(role: TeamRole): string {
  const keys = PRESET_ROLE_KEYS[role.id];
  if (keys) return t(keys.desc);
  return role.description?.trim() || "";
}

export function roleIsWrite(role: TeamRole): boolean {
  return role.grant === "write";
}

export function profileLabel(id: string, profiles: TeamProfile[] = []): string {
  const key = PROFILE_KEYS[id];
  if (key) return t(key);
  return profiles.find((p) => p.id === id)?.name?.trim() || id;
}

export function findTemplate(catalog: TeamTemplatesResponse | null, id = "default"): TeamTemplate | null {
  if (!catalog) return null;
  return catalog.templates.find((tmpl) => tmpl.id === id)
    ?? catalog.templates.find((tmpl) => tmpl.id === "default")
    ?? catalog.templates[0]
    ?? null;
}

export function enabledRoleIds(template: TeamTemplate | null): string[] {
  if (!template) return [];
  return template.roles.filter((role) => !role.disabled).map((role) => role.id);
}
