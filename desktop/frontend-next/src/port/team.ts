// The Team workbench's wire shapes (WS1), mirroring the kernel's TeamRunSpec
// and teamboard.Board JSON. One declaration so the reader and writer cannot
// drift.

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
  updatedAt: number;
}

export interface TeamBoard {
  schema: number;
  sessionId: string;
  templateId: string;
  goal: string;
  tasks: TeamTask[];
}

export interface TeamRunSpec {
  goal: string;
  templateId: string;
  root?: string;
}
