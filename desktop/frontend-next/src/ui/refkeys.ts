// How the window names a referenced file that lives outside the workspace.
// The kernel mints an opaque @token for a dropped external path; the workbench
// opens it by that token, and its tab title comes from the readable tail.
export const EXTERNAL_REF = ".external-ref";
export const EXTERNAL_REF_PREFIX = "__reasonix_external_folder";

/** The workbench key of an external @-reference token. The token path is kept
 *  after the prefix so the last segment is still the file's own name. */
export function externalRefPath(token: string): string {
  return `${EXTERNAL_REF}/${token}`;
}

/** The readable part of an external token: __reasonix_external_folder/<hash>/
 *  <folder>[/<path...>] drops the hash and reads as <folder>[/<path...>]. */
export function externalDisplayPath(token: string): string {
  const parts = token.split("/");
  if (parts.length <= 2) return parts.at(-1) ?? token;
  return parts.slice(2).join("/");
}

/** A workbench key that names an external @token: the token, the path inside
 *  its registered root (what the kernel resolves), and the readable display. */
export function parseExternalRef(path: string): { token: string; rel: string; display: string } | null {
  const head = `${EXTERNAL_REF}/${EXTERNAL_REF_PREFIX}/`;
  if (!path.startsWith(head)) return null;
  const token = path.slice(EXTERNAL_REF.length + 1);
  const parts = token.split("/");
  return { token, rel: parts.slice(3).join("/"), display: externalDisplayPath(token) };
}
