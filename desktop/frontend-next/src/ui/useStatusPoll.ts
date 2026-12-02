import { useEffect } from "react";

// One read a second: the poll only feeds background jobs and settings the run
// does not echo, none of which move faster than that. A quarter-second cadence
// was measured as a steady slice of a live turn's CPU for nothing the eye
// catches; each read also diffs its whole payload against the last one.
const STATUS_POLL_MS = 1000;

// The next read is scheduled when the previous one settles, never on a clock: a
// kernel slower than the cadence would otherwise be asked again before it had
// answered, and the queue of unanswered reads is what starves the window's other
// requests of connections.
export function useStatusPoll(on: boolean, read: () => Promise<unknown>) {
  useEffect(() => {
    if (!on) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tick = () => {
      const next = () => {
        if (!stopped) timer = setTimeout(tick, STATUS_POLL_MS);
      };
      void read().then(next, next);
    };
    tick();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [on, read]);
}
