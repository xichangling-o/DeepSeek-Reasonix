// The Team workbench (WS1): the team view and its controls. It is a full-canvas
// view like RunAnalysis; the board is the kernel's projection (teamboard), so
// this view reads it and sends the verbs the kernel answers.

import { useMemo, useState } from "react";
import { t } from "../../i18n";
import { elapsed as fmtElapsed, tokens as fmtTokens } from "../../i18n/format";
import type { TeamBoard, TeamTask, TeamTaskState, TeamTemplate } from "../../port/team";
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

const GROUP_ORDER: TeamTaskState[] = ["running", "review", "failed", "queued", "done"];
const LEGEND_ORDER: TeamTaskState[] = ["done", "review", "running", "failed", "queued"];

const LEGEND_KEY: Record<TeamTaskState, string> = {
  done: "team.legend.done",
  review: "team.legend.review",
  running: "team.legend.running",
  failed: "team.legend.failed",
  queued: "team.legend.queued",
};

const GROUP_HINT_KEY: Record<TeamTaskState, string> = {
  running: "team.group.running.hint",
  review: "team.group.review.hint",
  failed: "team.group.failed.hint",
  queued: "team.group.queued.hint",
  done: "team.group.done.hint",
};

function emptyCounts(): Record<TeamTaskState, number> {
  return { queued: 0, running: 0, review: 0, done: 0, failed: 0 };
}

function toneOf(role: string): number {
  let hash = 0;
  for (let i = 0; i < role.length; i += 1) hash = (hash * 31 + role.charCodeAt(i)) >>> 0;
  return hash % 5;
}

export function TeamView({ goal, goalStatus, board, canAct, canControl, template, enabledRoles, onOpenRoles, onRefresh, onRetry, onSteer, onStop, onBack }: TeamViewProps) {
  const [roleFilter, setRoleFilter] = useState<string | null>(null);
  const tasks = board?.tasks ?? [];
  const haveGoal = goal.trim().length > 0;
  const statusKey = haveGoal ? GOAL_STATUS_KEY[goalStatus] : undefined;
  const roles = template?.roles ?? [];
  const enabledSet = new Set(enabledRoles ?? []);
  const enabledCount = roles.filter((role) => enabledSet.has(role.id)).length;
  const controls = canControl ?? canAct;

  const roleById = useMemo(() => new Map(roles.map((role) => [role.id, role])), [roles]);
  const counts = emptyCounts();
  for (const task of tasks) counts[task.state] += 1;
  const total = tasks.length;
  const doneCount = counts.done;
  const percent = total > 0 ? Math.round((doneCount / total) * 100) : 0;
  const wroteFiles = useMemo(() => [...new Set(tasks.flatMap((task) => task.wrote ?? []))], [tasks]);
  const receiptTasks = tasks.filter((task) => task.role === "verify" || (task.checkIds?.length ?? 0) > 0);
  const visibleTasks = roleFilter ? tasks.filter((task) => task.role === roleFilter) : tasks;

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
          <span className="team-status" data-v={goalStatus}>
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

      <section className="team-hero" aria-label={t("team.goal_label")}>
        <div className="team-hero-top">
          <div className="team-goal-main">
            <div className="team-goal-label-row">
              <span className="team-goal-label">{t("team.goal_label")}</span>
              {template && <span className="team-tag">{t("team.hero.template_tag", { id: template.id })}</span>}
              {template && roles.length > 0 && <span className="team-tag">{t("team.hero.roles_tag", { n: roles.length })}</span>}
            </div>
            <div className="team-goal-text">{haveGoal ? goal : t("team.goal_empty")}</div>
          </div>
          {total > 0 && (
            <div className="team-score">
              <div className="team-score-v">{doneCount} / {total}</div>
              <div className="team-score-k">{t("team.hero.completed")} <b>{percent}%</b></div>
            </div>
          )}
        </div>
        {total > 0 && (
          <>
            <div className="team-seg-bar" role="img" aria-label={t("team.hero.distribution")}>
              {LEGEND_ORDER.map((state) => counts[state] > 0 && (
                <span key={state} className="team-seg" data-s={state} style={{ flex: `${counts[state]} 1 0` }} />
              ))}
            </div>
            <div className="team-legend">
              {LEGEND_ORDER.map((state) => (
                <span key={state} className="team-legend-item">
                  <i className="team-legend-dot" data-s={state} />
                  <span>{t(LEGEND_KEY[state])}</span>
                  <b>{counts[state]}</b>
                </span>
              ))}
            </div>
            <div className="team-hero-detail">
              <div className="team-hero-col">
                <h4>{t("team.hero.files")} <span>{t("team.hero.files_count", { n: wroteFiles.length })}</span></h4>
                {wroteFiles.length > 0 ? (
                  <ul className="team-file-list">
                    {wroteFiles.slice(0, 5).map((file) => (
                      <li key={file} className="team-file-row">
                        <span className="team-file-ico">W</span>
                        <span className="team-file-path" title={file}>{file}</span>
                      </li>
                    ))}
                    {wroteFiles.length > 5 && <li className="team-file-more">+{wroteFiles.length - 5}</li>}
                  </ul>
                ) : (
                  <p className="team-hero-empty">{t("team.hero.no_files")}</p>
                )}
              </div>
              <div className="team-hero-col">
                <h4>{t("team.hero.receipts")} <span>{t("team.hero.receipts_count", { n: receiptTasks.length })}</span></h4>
                {receiptTasks.length > 0 ? (
                  <ul className="team-receipts">
                    {receiptTasks.slice(0, 4).map((task) => {
                      const icon = task.state === "done" ? "✓" : task.state === "failed" ? "✕" : "!";
                      const code = task.checkIds?.length ? task.checkIds.join(", ") : task.title?.trim() || task.role;
                      const meta = STATE_KEY[task.state] ? t(STATE_KEY[task.state]) : task.state;
                      return (
                        <li key={task.id} className="team-receipt" data-state={task.state}>
                          <span className="team-receipt-ico">{icon}</span>
                          <code className="team-receipt-code" title={code}>{code}</code>
                          <span className="team-receipt-meta">{meta}</span>
                        </li>
                      );
                    })}
                  </ul>
                ) : (
                  <p className="team-hero-empty">{t("team.hero.no_receipts")}</p>
                )}
              </div>
            </div>
          </>
        )}
      </section>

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
            {roles.map((role) => {
              const roleTask = tasks.find((task) => task.role === role.id);
              return (
                <button
                  key={role.id}
                  type="button"
                  className="team-chip"
                  data-on={enabledSet.has(role.id) ? "" : undefined}
                  data-custom={isPresetRole(role.id) ? undefined : ""}
                  data-state={roleTask?.state ?? "idle"}
                  data-filter={roleFilter === role.id ? "" : undefined}
                  aria-pressed={roleFilter === role.id}
                  title={roleDescription(role) || undefined}
                  onClick={() => setRoleFilter((current) => current === role.id ? null : role.id)}
                >
                  <b>{roleName(role)}</b><i>{role.id}</i>
                  {!isPresetRole(role.id) && <em>{t("team.roles.custom_tag")}</em>}
                </button>
              );
            })}
          </div>
        </section>
      )}

      {tasks.length === 0 ? (
        <div className="team-empty">
          <p className="team-empty-title">{t("team.board_empty")}</p>
          <p className="team-empty-hint">{t("team.empty_hint")}</p>
        </div>
      ) : visibleTasks.length === 0 ? (
        <div className="team-empty">
          <p className="team-empty-title">{t("team.filter_empty")}</p>
        </div>
      ) : (
        <div className="team-groups" data-testid="team-tasks">
          {GROUP_ORDER.map((state) => {
            const group = visibleTasks.filter((task) => task.state === state);
            if (group.length === 0) return null;
            return (
              <section key={state} className="team-group" data-group={state}>
                <header className="team-group-head">
                  <i className="team-group-dot" data-s={state} />
                  <h3>{t(LEGEND_KEY[state])}</h3>
                  <span className="team-group-count">{group.length}</span>
                  <span className="team-group-sub">{t(GROUP_HINT_KEY[state])}</span>
                  {state === "failed" && canAct && group.length > 1 && (
                    <button
                      type="button" className="act team-retry-all" data-weak=""
                      data-action="team.retry-failed"
                      onClick={() => group.filter((task) => task.role !== "summary").forEach((task) => onRetry(task.id))}
                    >
                      {t("team.action.retry_failed")}
                    </button>
                  )}
                </header>
                <div className="team-grid">
                  {group.map((task) => (
                    <TeamCard
                      key={task.id} task={task} canAct={canAct} canControl={controls}
                      grant={roleById.get(task.role)?.grant}
                      onRetry={onRetry} onSteer={onSteer} onStop={onStop}
                    />
                  ))}
                </div>
              </section>
            );
          })}
        </div>
      )}
    </section>
  );
}

function TeamCard({
  task, canAct, canControl, grant, onRetry, onSteer, onStop,
}: {
  task: TeamTask;
  canAct: boolean;
  canControl: boolean;
  grant?: string;
  onRetry: (taskId: string) => void;
  onSteer?: (taskId: string, text: string) => void | Promise<void>;
  onStop?: (taskId: string) => void | Promise<void>;
}) {
  const [draft, setDraft] = useState("");
  const [resultOpen, setResultOpen] = useState(false);
  const stateKey = STATE_KEY[task.state];
  const custom = !isPresetRole(task.role);
  // The kernel's own delivery pass: it cannot be steered, stopped or retried
  // by hand, and it carries no template grant.
  const summary = task.role === "summary";
  const messages = task.messages ?? [];
  const displayName = taskRoleName(task);
  const rawTitle = task.title?.trim() ?? "";
  const showTitle = rawTitle.length > 0 && rawTitle !== displayName && rawTitle !== task.role;
  const submitSteer = () => {
    const text = draft.trim();
    if (!text || !onSteer) return;
    setDraft("");
    void onSteer(task.id, text);
  };
  const live = task.state === "running" && canControl;
  const failure = task.error || task.failure;
  const grantLabel = grant === "write" ? t("team.roles.writable") : grant === "read" ? t("team.roles.readonly") : "";
  return (
    <article
      className="team-card" data-state={task.state} data-custom={custom ? "" : undefined}
      data-summary={summary ? "" : undefined}
      title={task.state === "failed" ? task.error : undefined}
    >
      <div className="team-card-head">
        <span className="team-card-ava" data-tone={toneOf(task.role)}>{displayName.slice(0, 1)}</span>
        <span className="team-card-name">{displayName}</span>
        <span className="team-card-role">{task.role}</span>
        {grantLabel && (
          <span className="team-card-grant" data-write={grant === "write" ? "" : undefined}>{grantLabel}</span>
        )}
      </div>
      {showTitle && <div className="team-card-title">{rawTitle}</div>}
      <div className="team-card-meta">
        <span className="team-state" data-s={task.state}>
          <i />{stateKey ? t(stateKey) : task.state}
        </span>
        {typeof task.wallMs === "number" && task.wallMs > 0 && (
          <span className="team-card-elapsed">{fmtElapsed(task.wallMs)}</span>
        )}
        {typeof task.tokens === "number" && task.tokens > 0 && (
          <span className="team-card-tokens">{fmtTokens(task.tokens)} tokens</span>
        )}
      </div>
      {failure && <div className="team-card-err">{failure}</div>}
      {task.result && (
        <div className="team-card-result-wrap">
          <div className={`team-card-result${resultOpen ? " is-open" : ""}`}>{task.result}</div>
          <button
            type="button" className="act team-result-toggle" data-weak=""
            aria-expanded={resultOpen} onClick={() => setResultOpen((open) => !open)}
          >
            {t(resultOpen ? "team.action.collapse_result" : "team.action.expand_result")}
          </button>
        </div>
      )}
      {messages.length > 0 && (
        <ul className="team-card-msgs" data-testid="team-task-messages">
          {messages.map((message, index) => {
            const fromUser = message.from === "user";
            const from = fromUser ? t("team.msg.you") : message.from === task.role ? displayName : message.from;
            return (
              <li key={`${message.at ?? 0}-${index}`} className="team-msg" data-from={fromUser ? "user" : undefined}>
                <b>{from}</b>{message.text}
              </li>
            );
          })}
        </ul>
      )}
      {live && !summary && (onSteer || onStop) && (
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
        {task.state === "failed" && canAct && !summary && (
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
