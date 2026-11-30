import type { RuntimeNotice } from "./session";

// A code-less warn notice is the kernel's raw diagnostic voice — skill
// discovery says the same thing for the same file each session it opens, and
// the file's problem does not change between sessions. Reading it once is the
// whole of the response it needs, so an acknowledgement outlives the session.
export const isRawKernelWarning = (n: Pick<RuntimeNotice, "level" | "code">): boolean =>
  n.level === "warn" && !n.code;

const PREFIX = "rx-kernel-warning-seen:";

export function kernelWarningSeen(text: string): boolean {
  try { return localStorage.getItem(PREFIX + encodeURIComponent(text)) === "1"; }
  catch { return false; }
}

export function seeKernelWarning(text: string): void {
  try { localStorage.setItem(PREFIX + encodeURIComponent(text), "1"); } catch { /* storage unavailable */ }
}

export const unseenKernelWarning = (n: RuntimeNotice): boolean =>
  !isRawKernelWarning(n) || !kernelWarningSeen(n.text);
