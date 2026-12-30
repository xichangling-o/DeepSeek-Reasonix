// The composer's slash-word contract. A "/" opens a word at the line start,
// after whitespace, or after a non-path character such as CJK prose; the
// kernel owns the replacement span, these helpers only decide when to ask.
export interface SlashWord {
  from: number;
  to: number;
  token: string;
}

// A URL or filesystem path continues across "/", so a slash after one of these
// characters never opens a skill word.
const PATH_BEFORE = /[A-Za-z0-9._~:/\\-]/;

// slashWord returns the slash word under the caret when "/" opens a word past
// the line start. A slash at column zero belongs to the leading-slash branch.
export function slashWord(text: string, caret: number): SlashWord | null {
  const head = text.slice(0, caret);
  const from = head.search(/\/\S*$/);
  if (from <= 0 || head[from + 1] === "/" || PATH_BEFORE.test(head[from - 1])) return null;
  const rest = text.slice(from).search(/\s/);
  return { from, to: rest < 0 ? text.length : from + rest, token: text.slice(from, caret) };
}

// inSlashWord reports whether the caret rests in a slash word at the line start
// or after prose, so loading is announced only while the list is waited on.
export function inSlashWord(text: string, caret: number): boolean {
  const head = text.slice(0, caret);
  const from = head.search(/\/\S*$/);
  if (from < 0) return false;
  if (from === 0) return true;
  return head[from + 1] !== "/" && !PATH_BEFORE.test(head[from - 1]);
}

function opensToken(text: string, caret: number, mark: string): boolean {
  for (let i = caret - 1; i >= 0; i--) {
    const ch = text[i];
    if (ch === "\n") return false;
    if (ch === " " || ch === "\t") {
      if (i > 0 && text[i - 1] === "\\") { i--; continue; }
      return false;
    }
    if (ch === mark) return i === 0 || text[i - 1] === " " || text[i - 1] === "\t" || text[i - 1] === "\n";
  }
  return false;
}

// atWord and hashWord report whether the caret sits in an @-reference or a
// #-conversation word: the only tokens outside a slash word that ask the kernel.
export const atWord = (text: string, caret: number): boolean => opensToken(text, caret, "@");
export const hashWord = (text: string, caret: number): boolean => opensToken(text, caret, "#");

// mightComplete gates the request for a non-slash-word completion.
export function mightComplete(text: string, caret: number): boolean {
  return text.startsWith("/") || atWord(text, caret) || hashWord(text, caret);
}
