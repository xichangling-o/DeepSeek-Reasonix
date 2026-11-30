// @vitest-environment jsdom
import { cleanup, render, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import "./testkit";
import { Markdown } from "./Markdown";
import { blockCacheStats, cachedBlockHast, sanitizeHast, renderBlockHast, type BlockFlags } from "./markdown_cache";
import type { LocalRefs } from "./Markdown";

afterEach(() => cleanup());

const DOC = "Read [the spec](spec.md) and [the notes](notes.md) first.\n\nA paragraph between.\n\nSee ![shot](shot.png) here.";

function noLink(): null {
	return null;
}

const localA: LocalRefs = {
	link: noLink,
	path: (href: string) => `ws-a/${href}`,
	image: (src: string) => `ws-a/${src}`,
};

const localB: LocalRefs = {
	link: noLink,
	path: (href: string) => `ws-b/${href}`,
	image: (src: string) => `ws-b/${src}`,
};

// The lazy highlighters settle their bits a render after the first one, so
// every cache assertion waits until the stats stop moving before it counts.
async function settled(): Promise<number> {
	let last = -1;
	await waitFor(() => {
		const now = blockCacheStats().entries;
		if (now !== last) {
			last = now;
			throw new Error("cache still settling");
		}
	});
	return last;
}

it("probe: renderBlockHast carries the highlight through the fresh stages", async () => {
	const hljs = (await import("rehype-highlight")).default;
	const flags: BlockFlags = { math: null, emoji: null, code: hljs };
	const src = "```go\nfunc main() {}\n```";
	const raw = cachedBlockHast(src, flags);
	expect(raw).toBeTruthy();
	if (!raw) return;
	const hastClasses: string[] = [];
	const hastWalk = (node: { tagName?: string; properties?: Record<string, unknown>; children?: unknown[] }) => {
		if (node.tagName) hastClasses.push(`${node.tagName}:${JSON.stringify(node.properties?.className ?? null)}`);
		for (const c of node.children ?? []) hastWalk(c as typeof node);
	};
	hastWalk(raw);
	console.error("PROBE-HAST", hastClasses.join("|") || "(none)");
	const root = structuredClone(raw);
	const clean = sanitizeHast(root);
	const cleanClasses: string[] = [];
	const cleanWalk = (node: { tagName?: string; properties?: Record<string, unknown>; children?: unknown[] }) => {
		if (node.tagName) cleanClasses.push(`${node.tagName}:${JSON.stringify(node.properties?.className ?? null)}`);
		for (const c of node.children ?? []) cleanWalk(c as typeof node);
	};
	cleanWalk(clean);
	console.error("PROBE-CLEAN", cleanClasses.join("|") || "(none)");
	const out = renderBlockHast(clean, {});
	const seen: string[] = [];
	const walk = (node: unknown) => {
		const el = node as { props?: { className?: string; children?: unknown } };
		if (el?.props?.className) seen.push(String(el.props.className));
		const kids = el?.props?.children;
		if (Array.isArray(kids)) kids.forEach(walk);
		else if (kids) walk(kids);
	};
	walk(out);
	console.error("PROBE-OUT", seen.join("|") || "(no className)");
	console.error("PROBE-JSON", JSON.stringify(out).slice(0, 500));
	expect(seen.join("|")).toContain("hljs");
});

describe("settled markdown block cache", () => {
	it("renders the same content identically and reuses the parse", async () => {
		const first = render(<Markdown text={DOC} local={localA} />);
		await settled();
		const firstHtml = first.container.innerHTML;
		expect(firstHtml).toContain("ws-a/spec.md");
		const before = blockCacheStats().entries;

		const again = render(<Markdown text={DOC} local={localA} />);
		await settled();
		expect(again.container.innerHTML).toBe(firstHtml);
		expect(blockCacheStats().entries).toBe(before);
	});

	it("resolves links and images against the current workspace, never the cached one", async () => {
		const a = render(<Markdown text={DOC} local={localA} />);
		await settled();
		expect(a.container.innerHTML).toContain("ws-a/spec.md");
		expect(a.container.querySelector("img")?.getAttribute("src")).toContain("ws-a/");

		const b = render(<Markdown text={DOC} local={localB} />);
		await settled();
		expect(b.container.innerHTML).toContain("ws-b/spec.md");
		expect(b.container.innerHTML).not.toContain("ws-a/spec.md");
		expect(b.container.querySelector("img")?.getAttribute("src")).toContain("ws-b/");
	});

	it("does not cache the live tail of a streaming message", async () => {
		const view = render(<Markdown text={DOC} streaming local={localA} />);
		// The settled parts between blank lines parse once and are held; the
		// tail that keeps growing must stay out of the cache instead.
		await settled();
		const before = blockCacheStats().entries;
		view.rerender(<Markdown text={`${DOC} more arrives mid-stream`} streaming local={localA} />);
		await waitFor(() => expect(view.container.innerHTML).toContain("mid-stream"));
		expect(blockCacheStats().entries).toBe(before);
	});
});
