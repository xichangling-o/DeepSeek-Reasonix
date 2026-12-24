// The Team workbench (WS1): the team view and its controls. It is a full-canvas
// view like RunAnalysis; the board is the kernel's projection (teamboard), so
// this view reads it and sends the verbs the kernel answers.

import { useState } from "react";
import { t } from "../../i18n";
import type { TeamBoard, TeamTask, TeamTemplate } from "../../port/team";
import { StudioIcon } from "../StudioIcon";
import { isPresetRole, roleDescription, roleName, taskRoleName } from "./roles";

export interface TeamViewProps {
  goal: string;
  goalStatus: string;
  board: TeamBoard | null;
  canAct: boolean;
  canControl?: boolean;
  template?: TeamTemplate | null;
  enabledRoles?: string[];
  onOpenRoles?: () => void;
  onRefresh: () => void;
  onRetry: (taskId: string) => void;
  onSteer?: (taskId: string, text: string) => void | Promise<void>;
  onStop?: (taskId: string) => void | Promise<void>;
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

export function TeamView({ goal, goalStatus, board, canAct, canControl, template, enabledRoles, onOpenRoles, onRefresh, onRetry, onSteer, onStop, onBack }: TeamViewProps) {
  const tasks = board?.tasks ?? [];
  const haveGoal = goal.trim().length > 0;
  const statusKey = haveGoal ? GOAL_STATUS_KEY[goalStatus] : undefined;
  const live = goalStatus === "running";
  const roles = template?.roles ?? [];
  const enabledSet = new Set(enabledRoles ?? []);
  const enabledCount = roles.filter((role) => enabledSet.has(role.id)).length;
  const controls = canControl ?? canAct;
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
          {tasks.map((task) => (
            <TeamCard
              key={task.id} task={task} canAct={canAct} canControl={controls}
              onRetry={onRetry} onSteer={onSteer} onStop={onStop}
            />
          ))}
        </div>
      )}
    </section>
  );
}

function TeamCard({
  task, canAct, canControl, onRetry, onSteer, onStop,
}: {
  task: TeamTask;
  canAct: boolean;
  canControl: boolean;
  onRetry: (taskId: string) => void;
  onSteer?: (taskId: string, text: string) => void | Promise<void>;
  onStop?: (taskId: string) => void | Promise<void>;
}) {
  const [draft, setDraft] = useState("");
  const stateKey = STATE_KEY[task.state];
  const custom = !isPresetRole(task.role);
  const messages = task.messages ?? [];
  const submitSteer = () => {
    const text = draft.trim();
    if (!text || !onSteer) return;
    setDraft("");
    void onSteer(task.id, text);
  };
  const live = task.state === "running" && canControl;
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
      {messages.length > 0 && (
        <ul className="team-card-msgs" data-testid="team-task-messages">
          {messages.map((message, index) => {
            const fromUser = message.from === "user";
            const from = fromUser ? t("team.msg.you") : message.from === task.role ? taskRoleName(task) : message.from;
            return (
              <li key={`${message.at ?? 0}-${index}`} className="team-msg" data-from={fromUser ? "user" : undefined}>
                <b>{from}</b>{message.text}
              </li>
            );
          })}
        </ul>
      )}
      {live && (onSteer || onStop) && (
        <div className="team-card-ctl">
          {onSteer && (
            <>
              <input
                className="team-steer-input" value={draft}
                placeholder={t("team.steer_placeholder")} aria-label={t("team.steer_placeholder")}
                data-action-change="team.steer" data-action-keydown="team.steer" data-target={task.id}
                onChange={(event) => setDraft(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                    event.preventDefault();
                    submitSteer();
                  }
                }}
              />
              <button
                type="button" className="act team-steer" data-weak="" data-action="team.steer" data-target={task.id}
                disabled={draft.trim().length === 0}
                onClick={submitSteer}
              >
                {t("team.action.steer")}
              </button>
            </>
          )}
          {onStop && (
            <button
              type="button" className="act team-stop" data-danger="" data-action="team.stop" data-target={task.id}
              onClick={() => void onStop(task.id)}
            >
              {t("team.action.stop")}
            </button>
          )}
        </div>
      )}
      <div className="team-card-foot">
        <span>{t("team.attempts", { n: (task.attempt ?? 0) + 1 })}</span>
        {task.ref && <code className="team-card-ref" title={task.ref}>{task.ref}</code>}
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
