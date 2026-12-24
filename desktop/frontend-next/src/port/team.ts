// The Team workbench's wire shapes (WS1), mirroring the kernel's TeamRunSpec,
// team.Template and teamboard.Board JSON. One declaration so the reader and
// writer cannot drift.

export type TeamTaskState = "queued" | "running" | "review" | "done" | "failed";

export interface TeamTask {
  id: string;
  title: string;
  role: string;
  roleInvalid?: boolean;
  profile: string;
  state: TeamTaskState;
  nodeId?: string;
  attempt?: number;
  retryOf?: string;
  checkIds?: string[];
  ref?: string;
  result?: string;
  error?: string;
  failure?: string;
  read?: string[];
  wrote?: string[];
  tokens?: number;
  wallMs?: number;
  updatedAt: number;
}

export interface TeamBoard {
  schema: number;
  sessionId: string;
  templateId: string;
  goal: string;
  tasks: TeamTask[];
}

export interface TeamRole {
  id: string;
  name?: string;
  description?: string;
  profile: string;
  grant: string;
  writes?: string;
  disabled?: boolean;
}

export interface TeamTemplate {
  id: string;
  description?: string;
  roles: TeamRole[];
}

export interface TeamProfile {
  id: string;
  name?: string;
  description?: string;
  defaultGrant?: string;
}

export interface TeamTemplatesResponse {
  templates: TeamTemplate[];
  profiles: TeamProfile[];
}

export interface TeamRunSpec {
  goal: string;
  templateId: string;
  roles?: string[];
  root?: string;
}
