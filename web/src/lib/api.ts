import type { AuthStatus, Grant, Item, Listing, PublicShare, Role, SearchResult, Share, Source, Token, TrashItem, Usage, User } from "./types";

/** Called when any request comes back 401; set by the auth store. */
export let onUnauthorized: (() => void) | null = null;
export function setOnUnauthorized(fn: (() => void) | null) {
  onUnauthorized = fn;
}

export class ApiError extends Error {
  code: string;
  status: number;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

/** Encode a source-relative path for use in a URL, keeping slashes. */
export function encodePath(path: string): string {
  return path
    .split("/")
    .filter(Boolean)
    .map((seg) => encodeURIComponent(seg))
    .join("/");
}

export function fsUrl(source: string, path: string): string {
  const p = encodePath(path);
  return `/api/fs/${encodeURIComponent(source)}${p ? "/" + p : ""}`;
}

export function rawUrl(source: string, path: string, opts: { download?: boolean; inline?: boolean } = {}): string {
  const q = new URLSearchParams();
  if (opts.download) q.set("dl", "1");
  if (opts.inline) q.set("inline", "1");
  const qs = q.toString();
  return `/api/raw/${encodeURIComponent(source)}/${encodePath(path)}${qs ? "?" + qs : ""}`;
}

export function previewUrl(source: string, path: string, size: 128 | 256 | 512 | 1024 = 256): string {
  return `/api/preview/${encodeURIComponent(source)}/${encodePath(path)}?size=${size}`;
}

async function request<T>(url: string, init: RequestInit = {}): Promise<T> {
  const res = await fetch(url, {
    ...init,
    credentials: "same-origin",
    headers: { Accept: "application/json", "X-Foldstow-Client": "web", ...(init.headers ?? {}) },
  });
  if (res.status === 401 && !url.startsWith("/api/auth/")) onUnauthorized?.();
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  let body: unknown = null;
  if (text) {
    try {
      body = JSON.parse(text);
    } catch {
      body = null;
    }
  }
  if (!res.ok) {
    const err = (body as { error?: { code?: string; message?: string } } | null)?.error;
    throw new ApiError(res.status, err?.code ?? "http_error", err?.message ?? `${res.status} ${res.statusText}`);
  }
  return body as T;
}

export const api = {
  health: () => request<{ status: string; version: string }>("/api/health"),
  sources: async () => (await request<{ sources: Source[] }>("/api/sources")).sources,
  usage: (source: string) => request<Usage>(`/api/usage/${encodeURIComponent(source)}`),
  list: (source: string, path: string) => request<Listing>(fsUrl(source, path)),
  stat: (source: string, path: string) => request<Item>(fsUrl(source, path)),
  mkdir: (source: string, path: string) =>
    request<Item>(fsUrl(source, path), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ type: "dir" }),
    }),
  move: (source: string, path: string, destination: string, overwrite = false) =>
    request<Item>(fsUrl(source, path), {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action: "move", destination, overwrite }),
    }),
  copy: (source: string, path: string, destination: string, overwrite = false) =>
    request<Item>(fsUrl(source, path), {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action: "copy", destination, overwrite }),
    }),
  /** Moves to trash; returns the trash id (or nothing when trash is disabled). */
  remove: (source: string, path: string) => request<{ trashId?: string } | undefined>(fsUrl(source, path), { method: "DELETE" }),
  removePermanently: (source: string, path: string) => request<void>(fsUrl(source, path) + "?permanent=1", { method: "DELETE" }),
  search: (source: string, q: string, path = "", limit = 200) => {
    const qs = new URLSearchParams({ source, q, path, limit: String(limit) });
    return request<SearchResult>(`/api/search?${qs}`);
  },
  text: async (source: string, path: string, maxBytes = 2_000_000): Promise<string> => {
    const res = await fetch(rawUrl(source, path, { inline: true }), {
      credentials: "same-origin",
      headers: { Range: `bytes=0-${maxBytes - 1}`, "X-Foldstow-Client": "web" },
    });
    if (!res.ok && res.status !== 206) throw new ApiError(res.status, "http_error", res.statusText);
    return res.text();
  },
};

const json = (body: unknown): RequestInit => ({ headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

export const auth = {
  status: () => request<AuthStatus>("/api/auth/status"),
  setup: (body: { username: string; password: string; displayName?: string }) =>
    request<User>("/api/auth/setup", { method: "POST", ...json(body) }),
  login: (body: { username: string; password: string }) => request<User>("/api/auth/login", { method: "POST", ...json(body) }),
  logout: () => request<void>("/api/auth/logout", { method: "POST" }),
  me: () => request<User>("/api/auth/me"),
  updateMe: (body: { displayName?: string; password?: string; currentPassword?: string }) =>
    request<User>("/api/auth/me", { method: "PATCH", ...json(body) }),
  tokens: async () => (await request<{ tokens: Token[] }>("/api/auth/tokens")).tokens,
  createToken: (body: { name: string; scope: "read" | "write"; expiresAt?: string | null }) =>
    request<{ token: Token; secret: string }>("/api/auth/tokens", { method: "POST", ...json(body) }),
  deleteToken: (id: number) => request<void>(`/api/auth/tokens/${id}`, { method: "DELETE" }),
};

export const shares = {
  list: async (all = false) => (await request<{ shares: Share[] }>(`/api/shares${all ? "?all=1" : ""}`)).shares,
  create: (body: { sourceId: string; path: string; password?: string; expiresAt?: string | null; maxDownloads?: number | null }) =>
    request<Share>("/api/shares", { method: "POST", ...json(body) }),
  update: (id: number, body: { password?: string | null; expiresAt?: string | null; maxDownloads?: number | null; disabled?: boolean }) =>
    request<Share>(`/api/shares/${id}`, { method: "PATCH", ...json(body) }),
  remove: (id: number) => request<void>(`/api/shares/${id}`, { method: "DELETE" }),
};

export const publicShare = {
  info: (token: string, path = "") => request<PublicShare>(`/api/share/${encodeURIComponent(token)}${path ? `?path=${encodeURIComponent(path)}` : ""}`),
  unlock: (token: string, password: string) => request<void>(`/api/share/${encodeURIComponent(token)}/unlock`, { method: "POST", ...json({ password }) }),
  rawUrl: (token: string, path = "", opts: { download?: boolean } = {}) =>
    `/api/share/${encodeURIComponent(token)}/raw/${encodePath(path)}${opts.download ? "?dl=1" : ""}`,
  previewUrl: (token: string, path: string, size: 128 | 256 | 512 | 1024 = 256) =>
    `/api/share/${encodeURIComponent(token)}/preview/${encodePath(path)}?size=${size}`,
  text: async (token: string, path = "", maxBytes = 2_000_000): Promise<string> => {
    const res = await fetch(`/api/share/${encodeURIComponent(token)}/raw/${encodePath(path)}`, {
      credentials: "same-origin",
      headers: { Range: `bytes=0-${maxBytes - 1}` },
    });
    if (!res.ok && res.status !== 206) throw new ApiError(res.status, "http_error", res.statusText);
    return res.text();
  },
};

export const trash = {
  list: (source: string) => request<{ items: TrashItem[]; total: number }>(`/api/trash/${encodeURIComponent(source)}`),
  restore: (source: string, id: string) => request<Item>(`/api/trash/${encodeURIComponent(source)}/${encodeURIComponent(id)}/restore`, { method: "POST" }),
  remove: (source: string, id: string) => request<void>(`/api/trash/${encodeURIComponent(source)}/${encodeURIComponent(id)}`, { method: "DELETE" }),
  empty: (source: string) => request<void>(`/api/trash/${encodeURIComponent(source)}`, { method: "DELETE" }),
};

export interface UserInput {
  username?: string;
  password?: string;
  displayName?: string;
  role?: Role;
  disabled?: boolean;
  grants?: Grant[];
}

export const admin = {
  users: async () => (await request<{ users: User[] }>("/api/admin/users")).users,
  user: (id: number) => request<User>(`/api/admin/users/${id}`),
  createUser: (body: UserInput) => request<User>("/api/admin/users", { method: "POST", ...json(body) }),
  updateUser: (id: number, body: UserInput) => request<User>(`/api/admin/users/${id}`, { method: "PATCH", ...json(body) }),
  deleteUser: (id: number) => request<void>(`/api/admin/users/${id}`, { method: "DELETE" }),
  sources: async () => (await request<{ sources: Source[] }>("/api/admin/sources")).sources,
};

export interface UploadHandle {
  promise: Promise<Item>;
  abort: () => void;
}

/** Upload a file with progress via XHR PUT (streams the body). */
export function uploadFile(
  source: string,
  path: string,
  file: File,
  onProgress: (loaded: number, total: number) => void,
  overwrite = false,
): UploadHandle {
  const xhr = new XMLHttpRequest();
  const promise = new Promise<Item>((resolve, reject) => {
    const url = fsUrl(source, path) + (overwrite ? "?overwrite=true" : "");
    xhr.open("PUT", url);
    xhr.setRequestHeader("Content-Type", file.type || "application/octet-stream");
    xhr.setRequestHeader("X-Foldstow-Client", "web");
    if (file.lastModified) xhr.setRequestHeader("X-Modified", new Date(file.lastModified).toISOString());
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable) onProgress(e.loaded, e.total);
    };
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          resolve(JSON.parse(xhr.responseText) as Item);
        } catch {
          resolve({ name: file.name, path, isDir: false, size: file.size, modified: new Date().toISOString(), mime: file.type });
        }
      } else {
        if (xhr.status === 401) onUnauthorized?.();
        let code = "http_error";
        let message = xhr.statusText || `HTTP ${xhr.status}`;
        try {
          const b = JSON.parse(xhr.responseText);
          code = b?.error?.code ?? code;
          message = b?.error?.message ?? message;
        } catch {
          /* ignore */
        }
        reject(new ApiError(xhr.status, code, message));
      }
    };
    xhr.onerror = () => reject(new ApiError(0, "network", "Network error during upload"));
    xhr.onabort = () => reject(new ApiError(0, "aborted", "Upload cancelled"));
    xhr.send(file);
  });
  return { promise, abort: () => xhr.abort() };
}

// ---------------------------------------------------------------------------
// Resumable uploads (large files): POST, then PATCH 8 MiB chunks from the
// server's offset. Network errors retry with backoff and resume from HEAD.
// ---------------------------------------------------------------------------

/** Files at or above this size use the resumable protocol. */
export const RESUMABLE_THRESHOLD = 32 * 1024 * 1024;

interface ServerUpload {
  id: string;
  sourceId: string;
  path: string;
  size: number;
  offset: number;
  chunkSize: number;
}

async function uploadJSON<T>(url: string, init: RequestInit): Promise<T> {
  const res = await fetch(url, { ...init, credentials: "same-origin", headers: { Accept: "application/json", "X-Foldstow-Client": "web", ...(init.headers ?? {}) } });
  const text = await res.text();
  const body = text ? JSON.parse(text) : null;
  if (!res.ok) {
    if (res.status === 401) onUnauthorized?.();
    throw new ApiError(res.status, body?.error?.code ?? "http_error", body?.error?.message ?? res.statusText);
  }
  return body as T;
}

/** Send one chunk with XHR so we get upload progress. Resolves to the new offset, or the Item when finished. */
function sendChunk(id: string, offset: number, blob: Blob, onProgress: (sent: number) => void, register: (x: XMLHttpRequest) => void): Promise<{ offset: number; item?: Item }> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    register(xhr);
    xhr.open("PATCH", `/api/uploads/${encodeURIComponent(id)}`);
    xhr.setRequestHeader("Content-Type", "application/offset+octet-stream");
    xhr.setRequestHeader("Upload-Offset", String(offset));
    xhr.setRequestHeader("X-Foldstow-Client", "web");
    xhr.upload.onprogress = (e) => onProgress(e.loaded);
    xhr.onload = () => {
      const next = Number(xhr.getResponseHeader("Upload-Offset"));
      if (xhr.status === 204) return resolve({ offset: next });
      if (xhr.status === 200) return resolve({ offset: next, item: JSON.parse(xhr.responseText) as Item });
      let code = "http_error";
      let message = xhr.statusText;
      let serverOffset: number | undefined;
      try {
        const b = JSON.parse(xhr.responseText);
        code = b?.error?.code ?? code;
        message = b?.error?.message ?? message;
        serverOffset = typeof b?.offset === "number" ? b.offset : undefined;
      } catch {
        /* ignore */
      }
      if (xhr.status === 401) onUnauthorized?.();
      if (code === "offset_mismatch" && serverOffset !== undefined) return resolve({ offset: serverOffset });
      reject(new ApiError(xhr.status, code, message));
    };
    xhr.onerror = () => reject(new ApiError(0, "network", "Connection lost"));
    xhr.onabort = () => reject(new ApiError(0, "aborted", "Upload cancelled"));
    xhr.send(blob);
  });
}

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms));

export function uploadResumable(
  source: string,
  path: string,
  file: File,
  onProgress: (loaded: number, total: number) => void,
  overwrite = false,
): UploadHandle {
  let current: XMLHttpRequest | null = null;
  let aborted = false;
  let uploadId: string | null = null;

  const promise = (async (): Promise<Item> => {
    // Resume an unfinished upload of the same file if the server still has one.
    let up: ServerUpload | undefined;
    try {
      const existing = await uploadJSON<{ uploads: ServerUpload[] }>("/api/uploads", { method: "GET" });
      up = existing.uploads.find((u) => u.sourceId === source && u.path === path && u.size === file.size);
    } catch {
      /* listing is best effort */
    }
    if (!up) {
      up = await uploadJSON<ServerUpload>("/api/uploads", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ sourceId: source, path, size: file.size, overwrite, modified: file.lastModified ? new Date(file.lastModified).toISOString() : undefined }),
      });
    }
    uploadId = up.id;
    let offset = up.offset;
    const chunk = up.chunkSize || 8 * 1024 * 1024;
    let failures = 0;
    onProgress(offset, file.size);

    for (;;) {
      if (aborted) throw new ApiError(0, "aborted", "Upload cancelled");
      const end = Math.min(file.size, offset + chunk);
      try {
        const r = await sendChunk(up.id, offset, file.slice(offset, end), (sent) => onProgress(offset + sent, file.size), (x) => (current = x));
        failures = 0;
        if (r.item) {
          onProgress(file.size, file.size);
          return r.item;
        }
        offset = r.offset;
        onProgress(offset, file.size);
      } catch (e) {
        const err = e as ApiError;
        if (err.code === "aborted" || aborted) throw err;
        // Transient: lost connection, server restart, a concurrent request. Ask the server where we are and go on.
        const transient = err.status === 0 || err.status >= 500 || err.code === "busy";
        if (!transient || ++failures > 8) throw err;
        await sleep(Math.min(15_000, 500 * 2 ** failures));
        try {
          const s = await uploadJSON<ServerUpload>(`/api/uploads/${encodeURIComponent(up.id)}`, { method: "GET" });
          offset = s.offset;
        } catch {
          /* try the chunk again from the same offset */
        }
      }
    }
  })();

  return {
    promise,
    abort: () => {
      aborted = true;
      current?.abort();
      if (uploadId) void fetch(`/api/uploads/${encodeURIComponent(uploadId)}`, { method: "DELETE", credentials: "same-origin", headers: { "X-Foldstow-Client": "web" } });
    },
  };
}
