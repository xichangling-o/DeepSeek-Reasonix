import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { WireEvent } from "../port/wire";
import { BACKGROUND_FLUSH_MS, VISIBLE_FLUSH_MS, createPacer } from "./deltas";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

const ev = (kind: WireEvent["kind"], text = ""): WireEvent => ({ kind, text }) as WireEvent;

function pacer(shown: boolean) {
  const seen: WireEvent[] = [];
  const p = createPacer((e) => seen.push(e));
  p.show(shown);
  return { p, seen };
}

describe("a pane being looked at", () => {
  // The reader draws the stream at the frame clock (reveal caps at 30fps), so
  // a continuing delta holds one frame instead of re-rendering the pane per
  // wire arrival — the burst's 0ms median gap otherwise multiplies pane
  // renders. The first delta of each stream still stamps immediately.
  it("stamps the first delta and holds the rest of the stream for one frame", () => {
    const { p, seen } = pacer(true);
    p.push(ev("turn_started"));
    p.push(ev("text", "a"));
    expect(seen.map((e) => e.text)).toEqual(["", "a"]);
    for (const c of "bcde") p.push(ev("text", c));
    expect(seen).toHaveLength(2);
    vi.advanceTimersByTime(VISIBLE_FLUSH_MS - 1);
    expect(seen).toHaveLength(2);
    vi.advanceTimersByTime(1);
    expect(seen.map((e) => e.text).join("")).toBe("abcde");
  });

  it("keeps other event kinds instantaneous, flushing the held stream ahead of them", () => {
    const { p, seen } = pacer(true);
    p.push(ev("text", "a"));
    p.push(ev("text", "b"));
    expect(seen.map((e) => e.text)).toEqual(["a"]);
    p.push(ev("tool_dispatch"));
    expect(seen.map((e) => e.kind)).toEqual(["text", "text", "tool_dispatch"]);
    p.push(ev("reasoning", "r"));
    expect(seen.map((e) => e.text)).toEqual(["a", "b", "", "r"]);
    vi.advanceTimersByTime(VISIBLE_FLUSH_MS);
    expect(seen).toHaveLength(4);
  });

  it("keeps the background hold a pane nobody sees, not the frame", () => {
    const { p, seen } = pacer(false);
    p.push(ev("text", "a"));
    for (const c of "bcd") p.push(ev("text", c));
    vi.advanceTimersByTime(VISIBLE_FLUSH_MS);
    expect(seen).toHaveLength(1);
    vi.advanceTimersByTime(BACKGROUND_FLUSH_MS);
    expect(seen.map((e) => e.text).join("")).toBe("abcd");
  });
});

describe("a pane nobody is looking at", () => {
  it("holds the deltas that continue a stream and releases them together, in order", () => {
    const { p, seen } = pacer(false);
    p.push(ev("turn_started"));
    p.push(ev("text", "a"));
    expect(seen.map((e) => e.text)).toEqual(["", "a"]);
    for (const c of "bcdef") p.push(ev("text", c));
    expect(seen).toHaveLength(2);
    vi.advanceTimersByTime(BACKGROUND_FLUSH_MS - 1);
    expect(seen).toHaveLength(2);
    vi.advanceTimersByTime(1);
    expect(seen.map((e) => e.text).join("")).toBe("abcdef");
  });

  it("delivers the first token of each stream at once so the thinking clock stops on time", () => {
    const { p, seen } = pacer(false);
    p.push(ev("turn_started"));
    p.push(ev("reasoning", "r1"));
    p.push(ev("reasoning", "r2"));
    expect(seen.map((e) => e.text)).toEqual(["", "r1"]);
    p.push(ev("text", "t1"));
    expect(seen.map((e) => e.text)).toEqual(["", "r1", "r2", "t1"]);
    p.push(ev("text", "t2"));
    expect(seen).toHaveLength(4);
  });

  it("delivers any other event at once, after whatever it was held behind", () => {
    const { p, seen } = pacer(false);
    p.push(ev("text", "a"));
    p.push(ev("text", "b"));
    p.push(ev("tool_dispatch"));
    expect(seen.map((e) => e.kind)).toEqual(["text", "text", "tool_dispatch"]);
    p.push(ev("text", "c"));
    p.push(ev("text", "d"));
    expect(seen.map((e) => e.text)).toEqual(["a", "b", "", "c"]);
  });

  it("releases everything held when it comes into view, without waiting for the timer", () => {
    const { p, seen } = pacer(false);
    p.push(ev("text", "a"));
    p.push(ev("text", "b"));
    p.push(ev("text", "c"));
    expect(seen).toHaveLength(1);
    p.show(true);
    expect(seen.map((e) => e.text)).toEqual(["a", "b", "c"]);
    vi.advanceTimersByTime(BACKGROUND_FLUSH_MS * 2);
    expect(seen).toHaveLength(3);
  });

  it("drops what it holds when the stream is rebuilt from the record", () => {
    const { p, seen } = pacer(false);
    p.push(ev("text", "a"));
    p.push(ev("text", "b"));
    p.drop();
    vi.advanceTimersByTime(BACKGROUND_FLUSH_MS * 2);
    expect(seen.map((e) => e.text)).toEqual(["a"]);
    p.push(ev("text", "c"));
    p.push(ev("text", "d"));
    expect(seen.map((e) => e.text)).toEqual(["a", "c"]);
  });
});
