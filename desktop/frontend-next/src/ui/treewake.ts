const WAKE_SETTLE_MS = 100;
// Switching focus between two windows fired a full server round (~2s of
// /runtimes and /tree) per switch. Wakes within this interval keep the last
// read; real tree changes still arrive through onTreeChanged, ungated.
const WAKE_MIN_INTERVAL_MS = 10_000;

export function watchTreeWake(refresh: () => void): () => void {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let last = Number.NEGATIVE_INFINITY;
  const wake = () => {
    if (document.visibilityState !== "visible" || timer !== undefined) return;
    if (Date.now() - last < WAKE_MIN_INTERVAL_MS) return;
    timer = setTimeout(() => {
      timer = undefined;
      last = Date.now();
      refresh();
    }, WAKE_SETTLE_MS);
  };
  window.addEventListener("focus", wake);
  window.addEventListener("online", wake);
  window.addEventListener("pageshow", wake);
  document.addEventListener("visibilitychange", wake);
  return () => {
    clearTimeout(timer);
    window.removeEventListener("focus", wake);
    window.removeEventListener("online", wake);
    window.removeEventListener("pageshow", wake);
    document.removeEventListener("visibilitychange", wake);
  };
}
