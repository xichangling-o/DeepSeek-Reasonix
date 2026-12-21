import { EXTERNAL_REF_PREFIX, externalDisplayPath } from "./refkeys";

// A user turn carries what it referenced as @path tokens, the grammar the
// kernel resolves into the model's context. The window reads the same tokens
// so the bubble shows readable reference cards instead of the opaque paths.
export type RefSource = "workspace" | "attachment" | "external" | "session";
export type RefKind = "file" | "folder" | "image" | "session";

export interface MessageRef {
  /** The token without its leading @, unescaped. */
  token: string;
  name: string;
  /** What the card's tooltip shows: the readable path, never the token hash. */
  path: string;
  kind: RefKind;
  source: RefSource;
}

const IMAGE_EXT = /\.(png|jpe?g|gif|webp|bmp|svg|tiff?|ico|avif|heic|heif)$/i;
const NAMED = /(^|\s)@\[([^\]\r\n]+)\]\(([^)\s]+)\)/g;
const TRAILING = /[.,;!?)\]}，。；！？）】]+$/;
const EXTENSION = /(?:^|\/)[^/]+\.[a-z0-9]{1,16}$/i;
const ATTACHMENT_PREFIX = ".reasonix/attachments/";

function isImage(path: string): boolean {
  return IMAGE_EXT.test(path);
}

function baseName(path: string): string {
  const clean = path.replace(/[\\/]+$/, "");
  return clean.split(/[\\/]/).at(-1) ?? clean;
}

function externalRef(token: string): MessageRef | null {
  const head = EXTERNAL_REF_PREFIX + "/";
  if (!token.startsWith(head)) return null;
  const parts = token.split("/");
  if (parts.length < 3 || !parts[1]) return null;
  const rel = externalDisplayPath(token);
  const folder = parts.length === 3 && !token.endsWith("/");
  return {
    token,
    name: baseName(rel),
    path: rel,
    kind: folder ? "folder" : isImage(rel) ? "image" : "file",
    source: "external",
  };
}

function classify(token: string, label?: string): MessageRef | null {
  if (token.startsWith("session:")) {
    const id = token.slice("session:".length);
    if (!id) return null;
    return { token, name: id, path: token, kind: "session", source: "session" };
  }
  const external = externalRef(token);
  if (external) return external;
  if (token.startsWith(ATTACHMENT_PREFIX)) {
    return {
      token,
      name: label || baseName(token),
      path: token,
      kind: isImage(token) ? "image" : "file",
      source: "attachment",
    };
  }
  const slashed = token.includes("/") || token.includes("\\");
  const folder = token.endsWith("/") || token.endsWith("\\");
  if (!slashed && !EXTENSION.test(token)) return null;
  return {
    token,
    name: label || baseName(token),
    path: token,
    kind: folder ? "folder" : isImage(token) ? "image" : "file",
    source: "workspace",
  };
}

interface Hit {
  from: number;
  to: number;
  ref: MessageRef;
}

// One '@' token at i, the kernel's grammar: non-whitespace bytes, with a
// backslash before a space or tab keeping it inside the token.
function tokenEnd(text: string, at: number): { end: number; token: string } {
  let token = "";
  let j = at;
  while (j < text.length) {
    const ch = text[j];
    if (ch === "\\" && j + 1 < text.length && (text[j + 1] === " " || text[j + 1] === "\t")) {
      token += text[j + 1];
      j += 2;
      continue;
    }
    if (/\s/.test(ch)) break;
    token += ch;
    j += 1;
  }
  return { end: j, token };
}

/** Splits a user message into the readable text and the references it names.
 *  Unknown @mentions and emails stay in the text. */
export function parseMessageRefs(text: string): { text: string; refs: MessageRef[] } {
  const hits: Hit[] = [];
  const namedSpans: [number, number][] = [];
  for (const m of text.matchAll(NAMED)) {
    const lead = m[1] ?? "";
    const from = (m.index ?? 0) + lead.length;
    const ref = classify(m[3], m[2].trim());
    if (!ref) continue;
    hits.push({ from, to: from + m[0].length - lead.length, ref });
    namedSpans.push([from, from + m[0].length - lead.length]);
  }
  for (let i = 0; i < text.length; i++) {
    if (text[i] !== "@") continue;
    if (i > 0 && !/\s/.test(text[i - 1])) continue;
    if (namedSpans.some(([from, to]) => i >= from && i < to)) continue;
    const { end, token: raw } = tokenEnd(text, i + 1);
    const trimmed = raw.replace(TRAILING, "");
    if (!trimmed) continue;
    const ref = classify(trimmed);
    if (!ref) continue;
    // Trailing punctuation is never escaped, so its count trims the raw span 1:1.
    hits.push({ from: i, to: end - (raw.length - trimmed.length), ref });
  }
  hits.sort((a, b) => a.from - b.from);
  const seen = new Set<string>();
  let out = "";
  let at = 0;
  const ordered: Hit[] = [];
  for (const hit of hits) {
    if (hit.from < at) continue;
    if (seen.has(hit.ref.token)) {
      // A repeated reference still leaves the text; the card is shown once.
      out += text.slice(at, hit.from);
      at = hit.to;
      continue;
    }
    seen.add(hit.ref.token);
    ordered.push(hit);
    out += text.slice(at, hit.from);
    at = hit.to;
  }
  out += text.slice(at);
  const cleaned = out
    .replace(/[ \t]+([.,;!?)\]}，。；！？）】])/g, "$1")
    .replace(/[ \t]{2,}/g, " ")
    .trim();
  return { text: cleaned, refs: ordered.map((h) => h.ref) };
}
