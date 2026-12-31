import type { UIAction } from "./actions";

// Team role settings dialog and roster entries; split out of actions.ts to
// keep the registry file under its ceiling.
export const TEAM_ACTIONS: UIAction[] = [
  { id: "team.steer", kind: "kernel-mutation", target: "entity", proof: "interaction" },
  { id: "team.stop", kind: "kernel-mutation", target: "entity", proof: "interaction" },
  { id: "team.roles", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-close", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-all", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-toggle", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-new", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-edit", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-delete", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-field", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-grant", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-form-key", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-form-cancel", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-form-save", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-save", kind: "kernel-mutation", target: "none", proof: "authority-effect" },
  { id: "team.roles-cancel", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-template", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-template-new", kind: "view", target: "none", proof: "interaction" },
  { id: "team.roles-template-create", kind: "view", target: "none", proof: "interaction" },
  { id: "settings.team-roles", kind: "view", target: "none", proof: "interaction" },
  { id: "team.retry-failed", kind: "kernel-mutation", target: "none", proof: "interaction" },
];
