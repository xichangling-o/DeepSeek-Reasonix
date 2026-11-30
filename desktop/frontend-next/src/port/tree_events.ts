import { openLiveStream, type LiveStream } from "./livestream";

export const NoticeCodeSessionTreeChanged = "session_tree_changed";

// Each watchTree caller used to open its own EventSource on /tree/events;
// three resident streams spent the browser's six-connections-per-origin
// budget. One shared stream fans out to every subscriber and closes when the
// last one leaves.
let shared: { listeners: Set<() => void>; stream: LiveStream } | null = null;

export function watchTree(onChanged: () => void): () => void {
  if (!shared) {
    const listeners = new Set<() => void>();
    let seen: number | null = null;
    const stream = openLiveStream(
      () => "/tree/events" + (seen === null ? "" : `?lastEventId=${seen}`),
      (raw) => {
        let frame: { kind?: string; code?: string; seq?: number };
        try { frame = JSON.parse(raw); } catch { return; }
        if (!Number.isSafeInteger(frame.seq) || frame.seq! < 0) return;
        const real = frame.kind === "stream_gap" || frame.code === NoticeCodeSessionTreeChanged;
        if (!real && frame.kind !== "stream_watermark") return;
        if (seen === frame.seq) return;
        seen = frame.seq!;
        // A watermark only says the link lives; every caller reads once on
        // mount, so the heartbeat keeps the cursor without spending a re-read.
        if (!real) return;
        for (const listener of listeners) listener();
      },
    );
    shared = { listeners, stream };
  }
  shared.listeners.add(onChanged);
  return () => {
    const current = shared;
    if (!current?.listeners.delete(onChanged)) return;
    if (current.listeners.size === 0) {
      current.stream();
      shared = null;
    }
  };
}
