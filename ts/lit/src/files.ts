import { validPath } from "@sourcehaven/halyard";

/** How the app moves files: uploads for `file` inputs (spec 6.5.2, 11.1), downloads for download links. */
export interface FileTransport {
  /** Uploads a file and returns its upload id. */
  upload(file: File, signal?: AbortSignal): Promise<string>;
  /** Fetches a server path and saves the answer as a file. name, when given, is the file name. */
  download(path: string, name?: string): Promise<void>;
}

/**
 * Returns a file transport for a Halyard base URL. Uploads go through
 * upload, such as `HalyardClient.upload`; downloads fetch `{base}{path}`
 * with fetchFn, which carries the credentials, and save the answer.
 */
export function fileTransport(
  base: string,
  fetchFn: typeof fetch,
  upload: (file: File, signal?: AbortSignal) => Promise<string>,
  headers: () => Record<string, string> = () => ({}),
): FileTransport {
  const root = base.replace(/\/+$/, "");
  return {
    upload,
    async download(path, name) {
      const url = downloadURL(root, path);
      if (!url) throw new Error("halyard: bad download path");
      const res = await fetchFn(url, { headers: { ...headers(), Accept: "*/*" } });
      if (!res.ok) throw new Error(`halyard: download failed: ${res.status}`);
      const blob = await res.blob();
      saveBlob(blob, name || dispositionName(res.headers.get("Content-Disposition")) || path.split("/").pop() || "download");
    },
  };
}

/**
 * Returns the URL of a download path on root, or null when the path is not
 * one the client may follow or the URL would leave root: browsers resolve
 * `.` and `..` segments, also as `%2e`, so such a path is refused. Some
 * servers decode `%2f` to a slash, so it ends a segment too.
 */
export function downloadURL(root: string, path: string): string | null {
  if (!validPath(path) || /\\|%5c/i.test(path)) return null;
  const segments = path.split("?")[0]!.split(/\/|%2f/i);
  if (segments.some((s) => /^(\.|%2e){1,2}$/i.test(s))) return null;
  let u: URL;
  let base: URL;
  try {
    u = new URL(root + path);
    base = new URL(root + "/");
  } catch {
    return null;
  }
  return u.href.startsWith(base.href) ? u.href : null;
}

/** Returns the file name of a Content-Disposition header, cleaned, or "". */
export function dispositionName(h: string | null): string {
  if (!h) return "";
  const star = /filename\*\s*=\s*(?:UTF-8'')?([^;]+)/i.exec(h);
  if (star) {
    try {
      return sanitizeName(decodeURIComponent(star[1]!.trim().replace(/^"|"$/g, "")));
    } catch {
      /* fall through to the plain name */
    }
  }
  const plain = /filename\s*=\s*("([^"]*)"|[^;]+)/i.exec(h);
  return plain ? sanitizeName((plain[2] ?? plain[1] ?? "").trim()) : "";
}

/** Replaces path separators and control and format characters, and cuts the name at 200 code points. */
export function sanitizeName(n: string): string {
  return Array.from(n.replace(/[\\/\p{Cc}\p{Cf}\u2028\u2029]/gu, "_"))
    .slice(0, 200)
    .join("");
}

function saveBlob(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = sanitizeName(name);
  a.rel = "noopener";
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}

/**
 * Returns path as a link of this origin: `pathname + search` of
 * `new URL(path, origin)`. Null when it is not an absolute path, holds a
 * backslash (also encoded) or a control character, or resolves to another
 * origin. Defence in depth on top of the core path rules, so a server path
 * never becomes an open redirect.
 */
export function sameOriginPath(path: string, origin: string): string | null {
  if (!path.startsWith("/") || /[\\\u0000-\u001f\u007f]|%5c/i.test(path)) return null;
  let u: URL;
  try {
    u = new URL(path, origin);
  } catch {
    return null;
  }
  return u.origin === origin ? u.pathname + u.search : null;
}

/** Reports whether a click should open in place: a plain left click with no modifier. Otherwise the browser handles the link. */
export function plainClick(e: MouseEvent): boolean {
  return e.button === 0 && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey;
}
