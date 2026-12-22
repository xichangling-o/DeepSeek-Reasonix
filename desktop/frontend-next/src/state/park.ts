import type { SessionState } from "./session_types";

// 切走即停放：一个没人看的 pane 不再持有转录，也不再应用内核推来的流式
// delta——记录在磁盘上，回来时 /history 会把停放的跨度整个重建。计数器
// （interactions / metrics / runtime）刻意保留：停放中的会话在侧栏上仍要
// 如实汇报自己的状态。运行中的任务不受影响——它在内核里以低于常态的优先级
// 继续跑完，事件只决定侧栏的 running 旗子，不决定内存里那句话写到哪。
export type ParkEvent = { kind: "__park" } | { kind: "__unpark" };

/** 停放事件折叠；不是停放事件时返回 undefined，调用方继续走原折叠。 */
export function foldPark(s: SessionState, ev: { kind: string }): SessionState | undefined {
  // 停放中的 delta 整体丢弃：磁盘是记录的权威，重开时按记录重建。
  if (s.parked && (ev.kind === "text" || ev.kind === "reasoning")) return s;
  if (ev.kind === "__park") return {
    ...s,
    parked: true,
    items: [], plan: [], outWindow: [], outLive: 0, executions: {},
    waiting: {}, steerQueue: [], takenBack: [], awaitingTurnStart: [], subagentPhase: {},
  };
  if (ev.kind === "__unpark") return { ...s, parked: false };
  return undefined;
}
