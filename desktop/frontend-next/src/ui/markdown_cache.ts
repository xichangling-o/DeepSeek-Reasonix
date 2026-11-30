import { Fragment, jsx, jsxs } from "react/jsx-runtime";
import { unified } from "unified";
import remarkGfm from "remark-gfm";
import remarkMath from "remark-math";
import remarkParse from "remark-parse";
import remarkRehype from "remark-rehype";
import rehypeRaw from "rehype-raw";
import rehypeSanitize, { defaultSchema } from "rehype-sanitize";
import { toJsxRuntime } from "hast-util-to-jsx-runtime";
import type { Components } from "react-markdown";
import type { ReactNode } from "react";
import { remarkCodeSpanLink, remarkTrimAutolink } from "./autolink";

// Model output is untrusted markup, so raw HTML is parsed and then cut back to
// an allowlist. These four tags carry meaning no markdown syntax expresses;
// nothing that can navigate, load, or script survives the filter. Subscript and
// superscript ride here rather than on a shorthand plugin: Pandoc's ~2~ collides
// with GFM's ~~strikethrough~~, and one mechanism beats two that fight.
export const mdSchema = {
	...defaultSchema,
	tagNames: [...(defaultSchema.tagNames ?? []), "mark", "sub", "sup", "kbd"],
	attributes: {
		...defaultSchema.attributes,
		// KaTeX marks its output with classes; sanitizing runs before it, so the
		// math wrappers remark-math emits have to survive to be rendered.
		"*": [...(defaultSchema.attributes?.["*"] ?? []), "className"],
		// The cached stage highlights before the sanitizer runs, so the
		// highlighter's own class on the code element has to survive the same
		// filter the streaming path applies after its highlighter.
		// A superset of the default code rule: the highlighter's own class now
		// rides beside the language marker instead of being stripped from it.
		code: [["className", /^language-./, "hljs", /^hljs-/]],
	},
};

// A single tilde is how "500~1000" writes a range; read as strikethrough, two
// ranges on one line strike out everything between them. Only ~~ strikes.
export const BASE_REMARK = [[remarkGfm, { singleTilde: false }], remarkMath, remarkTrimAutolink, remarkCodeSpanLink];
// Order is load-bearing: raw parses HTML into nodes, sanitize prunes them, and
// katex renders afterwards so its generated markup is not pruned in turn.
export const BASE_REHYPE = [rehypeRaw, [rehypeSanitize, mdSchema]];

export type Plugin = unknown;
export type Slot = { plugin: Plugin | null; loading: Promise<void> | null; load: () => Promise<Plugin> };

export const KATEX: Slot = {
	plugin: null,
	loading: null,
	load: () =>
		Promise.all([import("rehype-katex"), import("katex/dist/katex.min.css")]).then(
			([mod]) => [mod.default, { throwOnError: false }] as Plugin,
		),
};
export const HLJS: Slot = { plugin: null, loading: null, load: () => import("rehype-highlight").then((m) => m.default) };
export const EMOJIS: Slot = { plugin: null, loading: null, load: () => import("remark-gemoji").then((m) => m.default) };

export interface HastNode {
	type: string;
	tagName?: string;
	properties?: Record<string, unknown>;
	value?: string;
	children?: HastNode[];
	[key: string]: unknown;
}

export interface HastRoot extends HastNode {
	type: "root";
	children: HastNode[];
}

/** Which optional attachers the block was written with. The values are the
 *  lazily loaded plugin instances themselves; the cache only counts them, and
 *  a processor is built from the instances it was first asked for with — a
 *  bit is only set when the instance exists, so that build never sees null. */
export interface BlockFlags {
	math: unknown;
	emoji: unknown;
	code: unknown;
}

const processors = new Map<number, { parse(src: string): unknown; runSync(tree: unknown): HastRoot }>();

// math | emoji | code, one bit each — the pipeline differs only in which of
// the three optional attachers ride along, so eight processors cover every
// block this app can render.
function flagsOf(flags: BlockFlags): number {
	return (flags.math ? 4 : 0) | (flags.emoji ? 2 : 0) | (flags.code ? 1 : 0);
}

function processorFor(bits: number, flags: BlockFlags) {
	const existing = processors.get(bits);
	if (existing) return existing;
	const remark = [...BASE_REMARK, ...(bits & 2 ? [flags.emoji] : [])];
	// The cached stage stops before the sanitize: link and image resolution
	// has to run ahead of it (a file: url the workspace holds is rewritten
	// before the protocol filter can strip it), and katex has to run after it
	// (its generated markup must not be pruned). Both are fresh tree walks;
	// only the expensive parse and highlight are cached.
	const rehype = [...BASE_REHYPE.slice(0, 1), ...(bits & 1 ? [flags.code] : [])];
	const frozen = unified()
		.use(remarkParse)
		.use(remark as never)
		.use(remarkRehype, { allowDangerousHtml: true })
		.use(rehype as never)
		.freeze();
	const proc = {
		parse: (src: string) => frozen.parse(src),
		runSync: (tree: unknown) => frozen.runSync(tree as never) as HastRoot,
	};
	processors.set(bits, proc);
	return proc;
}

// A raw node a sanitizer or transformer missed reads as text, never as markup
// — the same belt-and-braces pass react-markdown runs before the JSX build.
function rawToText(node: HastNode) {
	const kids = node.children;
	if (!kids) return;
	for (let i = kids.length - 1; i >= 0; i--) {
		const child = kids[i];
		if (child.type === "raw") kids[i] = { type: "text", value: child.value ?? "" };
		else rawToText(child);
	}
}

// Fresh per mount: the sanitizer runs after link and image resolution, and
// katex after the sanitizer — the same order the streaming path holds.
const sanitizer = unified().use(rehypeSanitize as never, mdSchema as never).freeze();
let katexProc: { runSync(tree: unknown): HastRoot } | null = null;

function katexProcessor() {
	if (!katexProc && KATEX.plugin) {
		katexProc = { runSync: (tree: unknown) => unified().use(KATEX.plugin as never).freeze().runSync(tree as never) as HastRoot };
	}
	return katexProc;
}

// The cache holds parsed trees, whose bytes are a multiple of the block's own
// text. Both bounds exist because a long-lived session's history viewed once
// must not balloon the renderer: count keeps the map small, and blocks past
// the size cap render uncached the way they always did.
const CACHE_LIMIT = 120;
const CACHE_SRC_LIMIT = 48 * 1024;
const cache = new Map<string, HastRoot>();
let cacheBytes = 0;

function entryBytes(key: string): number {
	return key.length - key.indexOf("\n") - 1;
}

/** The parsed, highlighted tree of one settled block, cached by content and
 *  shape. Parsing a 20 KB document costs tens of milliseconds and virtualized
 *  scrolling mounts blocks over and over — this is what makes the second pass
 *  over the same history cheap. Returns null for a block too big to cache;
 *  the caller renders that one uncached, as before. */
export function cachedBlockHast(body: string, flags: BlockFlags): HastRoot | null {
	// A single multi-megabyte blob would sit in the cache forever; past the
	// cap a block renders uncached, exactly the way it did before.
	if (body.length > CACHE_SRC_LIMIT) return null;
	const key = `${flagsOf(flags)}\n${body}`;
	const hit = cache.get(key);
	if (hit) return hit;
	const bits = flagsOf(flags);
	const proc = processorFor(bits, flags);
	const root = proc.runSync(proc.parse(body));
	rawToText(root);
	cache.set(key, root);
	cacheBytes += entryBytes(key);
	while (cacheBytes > CACHE_LIMIT && cache.size > 1) {
		const oldest = cache.keys().next().value;
		if (oldest === undefined) break;
		cache.delete(oldest);
		cacheBytes -= entryBytes(oldest);
	}
	return root;
}

/** Builds the React tree off a hast root with the components and closures of
 *  this very mount. The cached stage is everything that only depends on the
 *  block's text; link and image resolution reads the workspace as it is now. */
export function renderBlockHast(root: HastRoot, components: Components): ReactNode {
	const out = toJsxRuntime(root as never, {
		Fragment,
		jsx,
		jsxs,
		components: components as never,
		ignoreInvalidStyle: true,
		passKeys: true,
		passNode: true,
	});
	return out;
}

export function sanitizeHast(root: HastRoot): HastRoot {
	const out = sanitizer.runSync(root as never) as HastRoot;
	if (typeof process !== "undefined") console.error("SANITIZE-DBG in-hljs=", JSON.stringify(root).includes("hljs"), "out-hljs=", JSON.stringify(out).includes("hljs"));
	return out;
}

export function katexHast(root: HastRoot): HastRoot {
	const proc = katexProcessor();
	const out = proc ? (proc.runSync(root as never) as HastRoot) : root;
	if (typeof process !== "undefined") console.error("KATEX-DBG in-hljs=", JSON.stringify(root).includes("hljs"), "out-hljs=", JSON.stringify(out).includes("hljs"));
	return out;
}

export function blockCacheStats(): { entries: number } {
	return { entries: cache.size };
}
