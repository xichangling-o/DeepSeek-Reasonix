// The Team workbench (WS1): the team view and its controls. It is a full-canvas
// view like RunAnalysis; the board is the kernel's projection (teamboard), so
// this view only reads it and sends the two verbs the kernel already answers.

import { t } from "../../i18n";
import type { TeamBoard, TeamTask, TeamTemplate } from "../../port/team";
import { StudioIcon } from "../StudioIcon";
import { isPresetRole, roleDescription, roleName, taskRoleName } from "./roles";

export interface TeamViewProps {
  goal: string;
  goalStatus: string;
  board: TeamBoard | null;
  canAct: boolean;
  template?: TeamTemplate | null;
  enabledRoles?: string[];
  onOpenRoles?: () => void;
  onRefresh: () => void;
  onRetry: (taskId: string) => void;
  onBack: () => void;
}

const STATE_KEY: Record<string, string> = {
  queued: "team.state.queued",
  running: "team.state.running",
  review: "team.state.review",
  done: "team.state.done",
  failed: "team.state.failed",
};

const GOAL_STATUS_KEY: Record<string, string> = {
  running: "team.goal_status.running",
  complete: "team.goal_status.complete",
  blocked: "team.goal_status.blocked",
  stopped: "team.goal_status.stopped",
};

export function TeamView({ goal, goalStatus, board, canAct, template, enabledRoles, onOpenRoles, onRefresh, onRetry, onBack }: TeamViewProps) {
  const tasks = board?.tasks ?? [];
  const haveGoal = goal.trim().length > 0;
  const statusKey = haveGoal ? GOAL_STATUS_KEY[goalStatus] : undefined;
  const live = goalStatus === "running";
  const roles = template?.roles ?? [];
  const enabledSet = new Set(enabledRoles ?? []);
  const enabledCount = roles.filter((role) => enabledSet.has(role.id)).length;
  return (
    <section className="team-view" data-testid="team-view">
      <header className="team-head">
        <button
          className="iconbtn team-back" type="button" data-action="pane.view" data-value="flow"
          aria-label={t("panels.back_to_the_conversation")} title={t("panels.back_to_the_conversation")}
          onClick={onBack}
        >
          <StudioIcon name="chevron" />
        </button>
        <h2>{t("common.team_workbench")}</h2>
        {statusKey && (
          <span className="team-status" data-v={live ? "running" : ""}>
            <i />{t(statusKey)}
          </span>
        )}
        <span className="team-acts">
          {onOpenRoles && template && (
            <button className="act" data-weak="" type="button" data-action="team.roles" onClick={onOpenRoles}>
              <StudioIcon name="team" />
              {t("team.action.roles")}
            </button>
          )}
          <button className="act team-refresh" type="button" data-action="team.refresh" onClick={onRefresh}>
            <StudioIcon name="refresh" />
            {t("team.action.refresh")}
          </button>
        </span>
      </header>
      <div className="team-goal">
        <span className="team-goal-label">{t("team.goal_label")}</span>
        <span className="team-goal-text">{haveGoal ? goal : t("team.goal_empty")}</span>
      </div>
      {template && roles.length > 0 && (
        <section className="team-roster" data-testid="team-roster">
          <div className="team-roster-hd">
            <h3>{t("team.roster_title")}</h3>
            <span className="count">
              {t("team.roster_count", { on: enabledCount, total: roles.length })}
            </span>
            {onOpenRoles && (
              <button className="act" data-weak="" type="button" data-action="team.roles" onClick={onOpenRoles}>
                {t("team.roster_manage")}
              </button>
            )}
          </div>
          <div className="team-roster-chips">
            {roles.map((role) => (
              <span
                key={role.id}
                className="team-chip"
                data-on={enabledSet.has(role.id) ? "" : undefined}
                data-custom={isPresetRole(role.id) ? undefined : ""}
                title={roleDescription(role) || undefined}
              >
                <b>{roleName(role)}</b><i>{role.id}</i>
                {!isPresetRole(role.id) && <em>{t("team.roles.custom_tag")}</em>}
              </span>
            ))}
          </div>
        </section>
      )}
      {tasks.length === 0 ? (
        <div className="team-empty">
          <p className="team-empty-title">{t("team.board_empty")}</p>
          <p className="team-empty-hint">{t("team.empty_hint")}</p>
        </div>
      ) : (
        <div className="team-grid" data-testid="team-tasks">
          {tasks.map((task) => <TeamCard key={task.id} task={task} canAct={canAct} onRetry={onRetry} />)}
        </div>
      )}
    </section>
  );
}

function TeamCard({ task, canAct, onRetry }: { task: TeamTask; canAct: boolean; onRetry: (taskId: string) => void }) {
  const stateKey = STATE_KEY[task.state];
  const custom = !isPresetRole(task.role);
  return (
    <article
      className="team-card" data-state={task.state} data-custom={custom ? "" : undefined}
      title={task.state === "failed" ? task.error : undefined}
    >
      <div className="team-card-head">
        <span className="team-card-name">{taskRoleName(task)}</span>
        <span className="team-card-role">{task.role}</span>
      </div>
      <span className="team-state" data-s={task.state}>
        <i />{stateKey ? t(stateKey) : task.state}
      </span>
      <div className="team-card-foot">
        <span>{t("team.attempts", { n: (task.attempt ?? 0) + 1 })}</span>
        {task.state === "failed" && canAct && (
          <button
            type="button" className="act team-retry" data-weak="" data-action="team.retry" data-target={task.id}
            onClick={() => onRetry(task.id)}
          >
            {t("team.action.retry")}
          </button>
        )}
      </div>
    </article>
  );
}
