import { useEffect, useMemo } from "react";
import type { WireEvent } from "../port/wire";
import { usePageVisible } from "./shown";

export const BACKGROUND_FLUSH_MS = 1000;

// A visible pane draws its stream at the frame clock anyway (reveal.ts caps
// the reveal at 30fps), so delivering every wire delta to it only re-renders
// the whole pane several times per drawn frame — measured bursts arrive with a
// 0ms median gap. Holding a continuing delta for one frame coalesces the burst
// without moving what the reader sees; anything that is not that same stream
// still lands the moment it comes.
export const VISIBLE_FLUSH_MS = 33;

const DELTAS = new Set<WireEvent["kind"]>(["reasoning", "text"]);

export interface Pacer {
  push: (ev: WireEvent) => void;
  flush: () => void;
  show: (shown: boolean) => void;
  drop: () => void;
}

// A pane nobody is looking at still has to learn every event, but not at the
// wire's rate: each delta re-renders the whole pane. Only a delta continuing
// the same stream is held, so the first token of each stream and every other
// kind of event land at once, in order, and stamp the moment they really came.
export function createPacer(deliver: (ev: WireEvent) => void, flushMs = BACKGROUND_FLUSH_MS): Pacer {
  let held: WireEvent[] = [];
  let timer: ReturnType<typeof setTimeout> | undefined;
  let shown = true;
  let last: WireEvent["kind"] | "" = "";

  const flush = () => {
    clearTimeout(timer);
    timer = undefined;
    const batch = held;
    held = [];
    batch.forEach(deliver);
  };

  return {
    flush,
    push(ev) {
      const continues = DELTAS.has(ev.kind) && ev.kind === last;
      last = ev.kind;
      if (continues) {
        // Visible holds one frame (33ms); background holds the second-long
        // beat, because a pane nobody sees owes the event, not the rate.
        held.push(ev);
        timer ??= setTimeout(flush, shown ? VISIBLE_FLUSH_MS : flushMs);
        return;
      }
      flush();
      deliver(ev);
    },
    show(next) {
      shown = next;
      if (next) flush();
    },
    drop() {
      clearTimeout(timer);
      timer = undefined;
      held = [];
      last = "";
    },
  };
}

type Sink = (ev: WireEvent) => void;

export function useBackgroundDeltas(visible: boolean, state: Sink, trajectory: Sink) {
  const pageVisible = usePageVisible();
  const shown = visible && pageVisible;
  const pacer = useMemo(
    () => createPacer((ev) => {
      state(ev);
      trajectory(ev);
    }),
    [state, trajectory],
  );
  useEffect(() => pacer.show(shown), [pacer, shown]);
  useEffect(() => pacer.drop, [pacer]);
  return { pacer, shown };
}
