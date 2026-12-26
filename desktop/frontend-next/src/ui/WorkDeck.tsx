// The composer's work deck (Signal Desk): subthreads and background tasks run
// beside the conversation. This is a reading surface: it never changes what the
// kernel does. Selecting a chip shows that task's live log, and the existing
// workbench/window still owns the full transcript and stop paths.

import { useEffect, useRef, useState } from "react";
import { t } from "../i18n";
import { reason } from "../i18n/kernel";
import { elapsed as fmtElapsed } from "../i18n/format";
import type { JobEntry, JobOutput } from "../port/port";
import { shortArgs } from "./args";
import { CopyButton } from "./CopyButton";
import { delegateStatus, delegateStatusLabel, type DelegateStatus } from "./delegation";
import { AgentTranscript } from "./panels/AgentTranscript";
import { usePageVisible, useShown } from "./shown";
import { agentName, type Task } from "./panels/Agents";
import { jobName } from "./panels/JobName";
import { JobOutputView } from "./panels/JobOutputView";

type Filter = "all" | "sub" | "job";
type Tone = "running" | "done" | "failed" | "stopped" | "idle";

interface Entry {
  key: string;
  kind: "sub" | "job";
  id: string;
  chip: string;
  tone: Tone;
  statusLabel: string;
  elapsedText: string;
  act: string;
  command: string;
  task?: Task;
  job?: JobEntry;
}

const JOB_ENDED: Record<string, string> = { done: "common.done_2", failed: "common.failed", killed: "plan.stopped", interrupted: "common.interrupted" };
const POLL_MS = 2000;

const subTone = (status: DelegateStatus): Tone =>
  status === "running" ? "running" : status === "done" ? "done" : "failed";

const jobTone = (status: string): Tone =>
  status === "running" ? "running" : status === "done" ? "done" : status === "failed" ? "failed" : "stopped";

function subagentLog(task: Task): string {
  const lines: string[] = [];
  for (const child of task.children) {
    const name = child.resolvedName || child.name;
    const arg = shortArgs(child.args ?? "");
    const bad = Boolean(child.err || child.refusalCode);
    lines.push(`${bad ? "✗" : "✓"} ${name}${arg ? " " + arg : ""}`);
    if (child.err) lines.push(`  ${child.err}`);
  }
  if (task.running) lines.push(`→ ${t("common.running")}…`);
  if (task.tool.err) lines.push(task.tool.err);
  if (task.tool.output) {
    if (lines.length) lines.push("");
    lines.push(task.tool.output);
  }
  return lines.length ? lines.join("\n") : t("subagent.no_steps_recorded_yet");
}

export function WorkDeck({ tasks, jobs, readJob, onCancelJob, onOpenRun, onOpenJob }: {
  tasks: Task[];
  jobs: JobEntry[];
  readJob?: (id: string) => Promise<JobOutput>;
  onCancelJob?: (id: string) => Promise<void>;
  onOpenRun?: (callId: string) => Promise<boolean>;
  onOpenJob?: (job: JobEntry) => void;
}) {
  const [filter, setFilter] = useState<Filter>("all");
  const [collapsed, setCollapsed] = useState(false);
  const [selectedKey, setSelectedKey] = useState("");
  const [now, setNow] = useState(() => Date.now());
  const [jobOut, setJobOut] = useState<Record<string, JobOutput>>({});
  const [jobErr, setJobErr] = useState<Record<string, string>>({});
  const [stopping, setStopping] = useState(false);
  const [transcriptId, setTranscriptId] = useState("");
  const [fallbackJob, setFallbackJob] = useState<JobEntry | null>(null);
  const logRef = useRef<HTMLPreElement>(null);
  const shown = useShown();
  const visible = usePageVisible();

  const orderedTasks = [...tasks].sort((a, b) => Number(b.running) - Number(a.running));
  const subEntries: Entry[] = orderedTasks.map((task) => {
    const status = delegateStatus(task.running, task.tool);
    const children = task.children;
    const last = children[children.length - 1];
    const step = last ? `${last.resolvedName || last.name}${shortArgs(last.args ?? "") ? " " + shortArgs(last.args ?? "") : ""}` : "";
    const elapsedMs = task.tool.durationMs
      ?? (task.running && task.tool.startedAt ? Math.max(0, now - task.tool.startedAt) : 0);
    const command = `${task.tool.resolvedName || task.tool.name}${task.tool.args ? " " + shortArgs(task.tool.args) : ""}`;
    const desc = task.tool.profile?.label?.trim() || shortArgs(task.tool.args ?? "");
    return {
      key: `sub:${task.id}`, kind: "sub", id: task.id,
      chip: `⑂ ${agentName(task)}`,
      tone: subTone(status),
      statusLabel: delegateStatusLabel(status),
      elapsedText: elapsedMs > 0 ? fmtElapsed(elapsedMs) : "",
      act: task.running ? (step ? t("workdeck.working", { step }) : t("common.running")) : (desc || delegateStatusLabel(status)),
      command, task,
    };
  });
  const jobEntries: Entry[] = jobs.map((job) => {
    const running = job.status === "running";
    const elapsedMs = running ? Math.max(0, now - job.startedAt) : job.endedAt ? Math.max(0, job.endedAt - job.startedAt) : 0;
    const ended = JOB_ENDED[job.status];
    return {
      key: `job:${job.id}`, kind: "job", id: job.id,
      chip: jobName(job),
      tone: jobTone(job.status),
      statusLabel: running ? t("common.running") : t(ended ?? job.status),
      elapsedText: elapsedMs > 0 ? fmtElapsed(elapsedMs) : "",
      act: job.description?.trim() || job.label || job.id,
      command: job.detail?.trim() || (job.description?.trim() ? job.label : "") || jobName(job),
      job,
    };
  });
  const all = [...subEntries, ...jobEntries];
  const entries = filter === "all" ? all : filter === "sub" ? subEntries : jobEntries;
  const selected = entries.find((entry) => entry.key === selectedKey) ?? entries[0];
  const selJob = selected?.kind === "job" ? selected.job : undefined;
  const selJobId = selJob?.id ?? "";
  const selJobRunning = selJob?.status === "running";
  const anyRunning = all.some((entry) => entry.tone === "running");

  useEffect(() => {
    if (!anyRunning || !shown || !visible || collapsed) return;
    setNow(Date.now());
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [anyRunning, shown, visible, collapsed]);

  useEffect(() => {
    if (!selJobId || !readJob || !shown || !visible || collapsed) return;
    let alive = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tick = () => {
      readJob(selJobId)
        .then((out) => {
          if (!alive) return;
          setJobOut((prev) => {
            const old = prev[selJobId];
            return old && old.text === out.text && old.status === out.status ? prev : { ...prev, [selJobId]: out };
          });
          setJobErr((prev) => {
            if (!(selJobId in prev)) return prev;
            const next = { ...prev };
            delete next[selJobId];
            return next;
          });
          if (out.status === "running") timer = setTimeout(tick, POLL_MS);
        })
        .catch((e: unknown) => {
          if (!alive) return;
          setJobErr((prev) => ({ ...prev, [selJobId]: reason(e) }));
          if (selJobRunning) timer = setTimeout(tick, POLL_MS * 2);
        });
    };
    tick();
    return () => {
      alive = false;
      if (timer) clearTimeout(timer);
    };
  }, [selJobId, selJobRunning, readJob, shown, visible, collapsed]);

  const out = selJob ? jobOut[selJob.id] : undefined;
  const noOut = selJob ? (out?.text || selJob.tail || jobErr[selJob.id] || t("panels.no_output_yet")) : "";
  const logText = selected?.kind === "job" ? noOut : selected?.task ? subagentLog(selected.task) : "";
  const subRunning = subEntries.filter((entry) => entry.tone === "running").length;
  const jobRunning = jobEntries.filter((entry) => entry.tone === "running").length;
  const summary = subRunning + jobRunning > 0
    ? t("workdeck.summary_running", { subs: subEntries.length, jobs: jobRunning })
    : t("workdeck.summary_idle", { subs: subEntries.length, jobs: jobEntries.length });

  useEffect(() => {
    const el = logRef.current;
    if (!el) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 80) el.scrollTop = el.scrollHeight;
  }, [logText, selected?.key]);

  if (all.length === 0) return null;

  const openFull = () => {
    if (!selected) return;
    if (selected.kind === "job") {
      const job = selected.job;
      if (!job) return;
      if (onOpenJob) onOpenJob(job);
      else if (readJob) setFallbackJob(job);
      return;
    }
    const task = selected.task;
    if (!task) return;
    void (async () => {
      const call = task.tool.id;
      if (call && onOpenRun && await onOpenRun(call)) return;
      setTranscriptId(task.id);
    })();
  };

  const stopSelected = async () => {
    if (!selJob || !onCancelJob) return;
    setStopping(true);
    try {
      await onCancelJob(selJob.id);
    } finally {
      setStopping(false);
    }
  };

  const tabs: [Filter, string][] = [
    ["all", "workdeck.tab_all"],
    ["sub", "workdeck.tab_sub"],
    ["job", "workdeck.tab_job"],
  ];
  const transcriptTask = transcriptId ? tasks.find((task) => task.id === transcriptId) ?? null : null;

  return (
    <section className="workdeck" data-testid="work-deck" data-collapsed={collapsed ? "" : undefined} aria-label={t("workdeck.label")}>
      <div className="wd-head">
        <div className="wd-types" role="group" aria-label={t("workdeck.tabs")}>
          {tabs.map(([id, key]) => (
            <button key={id} type="button" className="wd-type" data-action="workdeck.filter" data-value={id} aria-pressed={filter === id} onClick={() => setFilter(id)}>
              {t(key)}
            </button>
          ))}
        </div>
        <div className="wd-tasks">
          {entries.map((entry) => (
            <button
              key={entry.key} type="button" className="wd-chip"
              data-action="workdeck.select" data-target={entry.id}
              data-state={entry.tone} data-kind={entry.kind}
              aria-pressed={selected?.key === entry.key}
              aria-label={entry.chip}
              onClick={() => { setSelectedKey(entry.key); setCollapsed(false); }}
            >
              <i className="wd-dot" />{entry.chip}
            </button>
          ))}
        </div>
        <span className="wd-summary">{summary}</span>
        <button
          type="button" className="wd-btn wd-toggle"
          data-action="workdeck.toggle"
          aria-expanded={!collapsed}
          onClick={() => setCollapsed((was) => !was)}
        >
          {collapsed ? t("common.expand") : t("common.collapse")} <span aria-hidden="true">{collapsed ? "⌄" : "⌃"}</span>
        </button>
      </div>
      {!collapsed && (
        selected ? (
          <>
            <div className="wd-meta">
              <span className="wd-pill" data-s={selected.tone}><i />{selected.statusLabel}</span>
              <span className="wd-act" title={selected.act}>{selected.act}</span>
              {selected.elapsedText && <span className="wd-elapsed">{selected.elapsedText}</span>}
              <div className="wd-acts">
                <CopyButton text={logText} className="wd-copy" label={t("panels.copy_output")} />
                <button type="button" className="wd-btn" data-action="workdeck.full-view" onClick={openFull}>{t("workdeck.full_view")}</button>
                {selJob && selJob.status === "running" && onCancelJob && (
                  <button type="button" className="wd-btn wd-stop" data-action="workdeck.stop" data-target={selJob.id} disabled={stopping} onClick={() => void stopSelected()}>
                    {stopping ? t("common.stopping") : t("common.stop")}
                  </button>
                )}
              </div>
            </div>
            <pre className="wd-log" ref={logRef} tabIndex={0} aria-label={t("workdeck.output")}>{logText}</pre>
            <div className="wd-foot">
              <code className="wd-cmd" title={selected.command}>{selected.command}</code>
              <span className="wd-hint">{t("workdeck.log_hint")}</span>
            </div>
          </>
        ) : (
          <div className="wd-empty">{t("workdeck.empty_filter")}</div>
        )
      )}
      {transcriptTask && <AgentTranscript task={transcriptTask} onClose={() => setTranscriptId("")} />}
      {fallbackJob && readJob && (
        <JobOutputView job={fallbackJob} read={readJob} onClose={() => setFallbackJob(null)} onCancel={onCancelJob} />
      )}
    </section>
  );
}
