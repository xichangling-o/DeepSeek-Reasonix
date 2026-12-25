// The mock port's team template catalog and role assignment. Kept beside
// mock.ts so the port class stays within its file-size budget.

import type { TeamBoard, TeamProfile, TeamRunSpec, TeamTask, TeamTemplate } from "./team";
import { HttpError } from "./port";

// With ?teamdemo in dev, a started mock run seeds one task per state so the
// workbench overview, groups, receipts and live controls can be reviewed
// without a kernel. Without it the mock stays faithful: every task is queued.
const TEAM_DEMO: Record<string, Partial<TeamTask>> = {
  explore: { state: "done", attempt: 1, wallMs: 18_000, tokens: 2_100, ref: "sa_explore92f", result: "找到 14 处入口，核心写入集中在 sessionstore，均可复用同一把会话锁。" },
  review: { state: "done", attempt: 1, wallMs: 24_000, tokens: 3_000, result: "未发现锁外写文件路径；建议把 schema 校验提前到 Save 之前。" },
  tester: { state: "done", attempt: 1, wallMs: 31_000, tokens: 2_400, checkIds: ["go test ./internal/session/..."], result: "新增 6 个用例覆盖 null tasks 与 schema 回退，go test 全部通过。" },
  map: { state: "done", attempt: 1, wallMs: 12_000, tokens: 1_600, result: "定位完成：rebuild.go:154、team_run.go:253，均已标注调用关系。" },
  analyze: { state: "running", attempt: 1, wallMs: 9_000, tokens: 800, messages: [{ from: "user", text: "优先看原子写入的失败分支" }, { from: "analyze", text: "已核对旧日志回退逻辑，继续检查迁移边界。" }] },
  plan: { state: "running", attempt: 1, wallMs: 11_000, tokens: 1_200 },
  "write-up": { state: "review", attempt: 1, wallMs: 35_000, tokens: 2_600, result: "已实现限定范围写入接口，等待清单中的最后一项检查。" },
  verify: { state: "failed", attempt: 1, wallMs: 44_000, tokens: 4_100, checkIds: ["verify release checklist"], error: "验证清单未闭合：缺少发布包 dry-run 回执" },
  coder: { state: "failed", attempt: 1, wallMs: 41_000, tokens: 3_800, error: "测试 2 项失败：team_custom_test.go 枚举未同步" },
  refactor: { state: "queued", attempt: 0 },
};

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
  const demo = typeof location !== "undefined" && location.search.includes("teamdemo");
  const tasks = template.roles
    .filter((role) => (wanted ? wanted.has(role.id) : !role.disabled))
    .map((role) => ({
      id: "task/" + role.id, title: role.name || role.id, role: role.id, profile: role.profile,
      state: "queued" as const, updatedAt: Date.now(),
      ...(demo ? TEAM_DEMO[role.id] : undefined),
    }));
  return { schema: 1, sessionId: "mock", templateId: spec.templateId, goal: spec.goal, tasks };
}

export function mockSteerTeamTask(board: TeamBoard, taskId: string, text: string): TeamBoard {
  const trimmed = text.trim();
  if (!trimmed) throw new HttpError(400, "team steering message is empty", { code: "team.steer_empty" });
  const task = board.tasks.find((candidate) => candidate.id === taskId);
  if (!task) throw new HttpError(400, "team task is not on this board", { code: "team.task_unknown" });
  if (task.state !== "running") throw new HttpError(409, "team task is not running", { code: "team.task_not_running" });
  return {
    ...board,
    tasks: board.tasks.map((candidate) => candidate.id === taskId
      ? { ...candidate, messages: [...(candidate.messages ?? []), { from: "user", text: trimmed, at: Date.now() }].slice(-8) }
      : candidate),
  };
}

export function mockStopTeamTask(board: TeamBoard, taskId: string): TeamBoard {
  const task = board.tasks.find((candidate) => candidate.id === taskId);
  if (!task) throw new HttpError(400, "team task is not on this board", { code: "team.task_unknown" });
  if (task.state !== "running") throw new HttpError(409, "team task is not running", { code: "team.task_not_running" });
  return {
    ...board,
    tasks: board.tasks.map((candidate) => candidate.id === taskId
      ? { ...candidate, state: "failed" as const, failure: "cancelled", error: "stopped by user" }
      : candidate),
  };
}
