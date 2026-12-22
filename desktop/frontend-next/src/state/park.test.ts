import { describe, expect, it } from "vitest";
import { initialState, reduce } from "./session";
import type { WireEvent } from "../port/wire";

const ev = (kind: WireEvent["kind"], text = "") => ({ kind, text }) as never;

describe("a parked pane", () => {
  it("releases the transcript's memory but keeps what the rail reports", () => {
    let s = reduce(initialState, { kind: "__user", text: "查一下", pending: false } as never);
    s = reduce(s, ev("text", "答案"));
    expect(s.items.length).toBeGreaterThan(0);
    s = reduce(s, { kind: "__park" } as never);
    expect(s.parked).toBe(true);
    expect(s.items).toEqual([]);
    expect(s.plan).toEqual([]);
    expect(s.outWindow).toEqual([]);
    // The rail's facts survive the park: a parked session still reports its
    // counts, its notices and its reading of the last turn.
    expect(s.interactions).toBe(initialState.interactions);
    expect(s.metrics).toBe(initialState.metrics);
    expect(s.runtime).toBe(initialState.runtime);
  });

  it("drops stream deltas wholesale while parked", () => {
    let s = reduce(initialState, { kind: "__park" } as never);
    const before = s;
    s = reduce(s, ev("text", "到达的增量"));
    s = reduce(s, ev("reasoning", "思考"));
    expect(s).toBe(before);
    expect(s.items).toEqual([]);
  });

  it("keeps lifecycle events flowing so the rail's running flag stays truthful", () => {
    let s = reduce(initialState, { kind: "__park" } as never);
    s = reduce(s, { kind: "__running", running: true } as never);
    expect(s.running).toBe(true);
    s = reduce(s, { kind: "__running", running: false } as never);
    expect(s.running).toBe(false);
  });

  it("reopens by dropping the parked mark; /history then rebuilds the span", () => {
    let s = reduce(initialState, { kind: "__park" } as never);
    expect(s.parked).toBe(true);
    s = reduce(s, { kind: "__unpark" } as never);
    expect(s.parked).toBe(false);
    const restored = reduce(s, { kind: "__restore", items: [{ t: "say", id: "i9", done: true, text: "回来" }] } as never);
    expect(restored.items).toHaveLength(1);
    expect(restored.parked).toBe(false);
  });
});
