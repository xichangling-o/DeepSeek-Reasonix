import type { AgentPort, JobEntry, JobOutput } from "../port/port";
import type { PaneView } from "../state/paneview";
import type { Task } from "./panels/Agents";
import { cancelJob } from "./jobcancel";
import { WorkDeck } from "./WorkDeck";

export function PaneWorkDeck({ tab, tasks, jobs, readJob, openRun, openJob, port, notify, refreshStatus }: {
  tab: PaneView;
  tasks: Task[];
  jobs: JobEntry[];
  readJob: (id: string) => Promise<JobOutput>;
  openRun: (callId: string) => Promise<boolean>;
  openJob: (job: JobEntry) => void;
  port: AgentPort;
  notify: (e: unknown) => void;
  refreshStatus: () => Promise<void>;
}) {
  if (tab !== "flow") return null;
  return (
    <WorkDeck
      tasks={tasks}
      jobs={jobs}
      readJob={readJob}
      onCancelJob={(id) => cancelJob(port, id, notify, refreshStatus).then(() => {})}
      onOpenRun={openRun}
      onOpenJob={openJob}
    />
  );
}
