import type { Approval } from "../port/wire";
import type { Item, PlanStep } from "./session_types";

// The Tool name the kernel puts on a plan gate; `kind` says the same thing.
const PLAN_TOOL = "exit_plan_mode";

export const isPlanGate = (a: Approval) => a.kind === "plan" || a.tool === PLAN_TOOL;

// Whether a re-read answered what the pane already holds. Field-wise, never
// by reference: each fetch maps fresh rows the reducer would otherwise take
// as news.
export function samePlan(a: PlanStep[], b: PlanStep[]): boolean {
  return a.length === b.length && a.every((step, i) => {
    const was = b[i];
    return step.text === was.text && step.status === was.status && step.activeForm === was.activeForm && step.level === was.level;
  });
}

/** The newest plan card, once started, is the plan the kernel's list belongs
 *  to. It keeps the last non-empty list reported, which outlives the pane's.
 *  A re-read that answers the steps the card already holds allocates nothing —
 *  a completed re-read still stamps, because that is how the card learns its
 *  steps are done. */
export function stampPlan(items: Item[], plan: PlanStep[] | null): Item[] {
  if (!plan || plan.length === 0) return items;
  for (let i = items.length - 1; i >= 0; i--) {
    const it = items[i];
    if (it.t !== "approval" || !isPlanGate(it.a)) continue;
    if (it.verdict !== "start") return items;
    if (samePlan(it.steps ?? [], plan)) return items;
    const next = items.slice();
    next[i] = { ...it, steps: plan };
    return next;
  }
  return items;
}
