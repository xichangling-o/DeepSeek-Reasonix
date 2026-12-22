// The mock port's team template catalog and role assignment. Kept beside
// mock.ts so the port class stays within its file-size budget.

import type { TeamBoard, TeamProfile, TeamRunSpec, TeamTemplate } from "./team";

export const mockTeamProfiles: TeamProfile[] = [
  { id: "explore", defaultGrant: "read" }, { id: "review", defaultGrant: "read" },
  { id: "test", defaultGrant: "read" }, { id: "locate", defaultGrant: "read" },
  { id: "research", defaultGrant: "read" }, { id: "plan", defaultGrant: "read" },
  { id: "write-up", defaultGrant: "read" }, { id: "verify", defaultGrant: "read" },
  { id: "coder", defaultGrant: "write" }, { id: "refactor", defaultGrant: "write" },
  { id: "diagnose", defaultGrant: "read" }, { id: "security-review", defaultGrant: "read" },
  { id: "worker", defaultGrant: "read" },
];

export function defaultMockTeamTemplate(): TeamTemplate {
  return {
    id: "default",
    roles: [
      { id: "explore", profile: "explore", grant: "read" },
      { id: "review", profile: "review", grant: "read" },
      { id: "tester", profile: "test", grant: "read" },
      { id: "map", profile: "locate", grant: "read" },
      { id: "analyze", profile: "research", grant: "read" },
      { id: "plan", profile: "plan", grant: "read" },
      { id: "write-up", profile: "write-up", grant: "read" },
      { id: "verify", profile: "verify", grant: "read" },
      { id: "coder", profile: "coder", grant: "write" },
      { id: "refactor", profile: "refactor", grant: "write" },
    ],
  };
}

export function cloneMockTeamTemplate(template: TeamTemplate): TeamTemplate {
  return { ...template, roles: template.roles.map((role) => ({ ...role })) };
}

export function mockTeamRunBoard(template: TeamTemplate, spec: TeamRunSpec): TeamBoard {
  const wanted = spec.roles ? new Set(spec.roles) : null;
  const tasks = template.roles
    .filter((role) => (wanted ? wanted.has(role.id) : !role.disabled))
    .map((role) => ({
      id: "task/" + role.id, title: role.name || role.id, role: role.id, profile: role.profile,
      state: "queued" as const, updatedAt: Date.now(),
    }));
  return { schema: 1, sessionId: "mock", templateId: spec.templateId, goal: spec.goal, tasks };
}
