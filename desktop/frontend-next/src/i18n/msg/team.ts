import type { Messages } from "./types";

// The Team workbench's copy (WS1). Keys keep the "team." area prefix; the
// error keys are the ones D.3 names, so a kernel error surface and this table
// cannot drift apart in wording.
export const TEAM: Messages = {
  "team.action.refresh": { zh: "刷新", en: "Refresh" },
  "team.action.retry": { zh: "重试", en: "Retry" },
  "team.action.start": { zh: "开始团队任务", en: "Start the team run" },
  "team.attempts": { zh: "{n} 次尝试", en: "{n} attempts" },
  "team.board_empty": { zh: "尚无执行记录。发起一次团队任务后，这里会显示每个角色的节点与状态。", en: "No executions yet. Start a team run and each role's node and state will show up here." },
  "team.empty_hint": { zh: "在下方输入区的「团队」入口发起一次团队任务。", en: "Start a team run from the Team entry in the composer below." },
  "team.entry_label": { zh: "团队", en: "Team" },
  "team.goal_empty": { zh: "还没有团队目标。", en: "No team goal yet." },
  "team.goal_label": { zh: "团队目标", en: "Team goal" },
  "team.goal_placeholder": { zh: "描述这次团队任务的目标…", en: "Describe what this team run should achieve…" },
  "team.goal_status.blocked": { zh: "已阻塞", en: "Blocked" },
  "team.goal_status.complete": { zh: "已完成", en: "Complete" },
  "team.goal_status.running": { zh: "运行中", en: "Running" },
  "team.goal_status.stopped": { zh: "已停止", en: "Stopped" },
  "team.mode_exit": { zh: "退出团队模式", en: "Exit team mode" },
  "team.mode_hint": { zh: "发送后创建团队任务板并设为当前目标", en: "Sending creates the team board and sets it as the goal" },
  "team.mode_label": { zh: "团队任务", en: "Team task" },
  "team.mode_template": { zh: "default · {n} 个角色", en: "default · {n} roles" },
  "team.state.done": { zh: "完成", en: "Done" },
  "team.state.failed": { zh: "失败", en: "Failed" },
  "team.state.queued": { zh: "排队中", en: "Queued" },
  "team.state.review": { zh: "待确认", en: "In review" },
  "team.state.running": { zh: "运行中", en: "Running" },
  "team.error.template_unknown": { zh: "模板不存在：请从已注册的模板中选择。", en: "Unknown template: pick one from the registry." },
  "team.error.not_bound": { zh: "会话未绑定团队模板，无法重试。", en: "The session is not bound to a team template, so there is nothing to retry." },
};
