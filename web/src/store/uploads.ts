import { create } from "zustand";
import { RESUMABLE_THRESHOLD, uploadFile, uploadResumable } from "@/lib/api";
import { joinPath } from "@/lib/format";

export type UploadStatus = "queued" | "uploading" | "done" | "error" | "cancelled";

export interface Upload {
  id: string;
  source: string;
  /** Destination path of the file inside the source. */
  path: string;
  /** Folder the upload was dropped into (used to refresh listings). */
  dir: string;
  name: string;
  size: number;
  loaded: number;
  status: UploadStatus;
  error?: string;
  file: File;
  abort?: () => void;
  startedAt?: number;
  finishedAt?: number;
}

interface UploadsState {
  uploads: Upload[];
  trayOpen: boolean;
  onDone?: (u: Upload) => void;
  enqueue: (source: string, dir: string, files: { file: File; relPath: string }[]) => void;
  cancel: (id: string) => void;
  retry: (id: string) => void;
  clearFinished: () => void;
  setTrayOpen: (open: boolean) => void;
  setOnDone: (fn: (u: Upload) => void) => void;
}

const CONCURRENCY = 3;
let seq = 0;

export const useUploads = create<UploadsState>()((set, get) => {
  const pump = () => {
    const state = get();
    const active = state.uploads.filter((u) => u.status === "uploading").length;
    const slots = CONCURRENCY - active;
    if (slots <= 0) return;
    const next = state.uploads.filter((u) => u.status === "queued").slice(0, slots);
    for (const u of next) start(u.id);
  };

  const update = (id: string, patch: Partial<Upload>) =>
    set((s) => ({ uploads: s.uploads.map((u) => (u.id === id ? { ...u, ...patch } : u)) }));

  const start = (id: string) => {
    const u = get().uploads.find((x) => x.id === id);
    if (!u || u.status !== "queued") return;
    const send = u.file.size >= RESUMABLE_THRESHOLD ? uploadResumable : uploadFile;
    const handle = send(u.source, u.path, u.file, (loaded) => update(id, { loaded }));
    update(id, { status: "uploading", abort: handle.abort, startedAt: Date.now() });
    handle.promise
      .then(() => {
        update(id, { status: "done", loaded: u.size, finishedAt: Date.now(), abort: undefined });
        const done = get().uploads.find((x) => x.id === id);
        if (done) get().onDone?.(done);
      })
      .catch((err: Error & { code?: string }) => {
        update(id, {
          status: err.code === "aborted" ? "cancelled" : "error",
          error: err.message,
          finishedAt: Date.now(),
          abort: undefined,
        });
      })
      .finally(pump);
  };

  return {
    uploads: [],
    trayOpen: false,
    enqueue: (source, dir, files) => {
      const items: Upload[] = files.map(({ file, relPath }) => ({
        id: `u${++seq}-${Date.now()}`,
        source,
        dir,
        path: joinPath(dir, relPath),
        name: relPath,
        size: file.size,
        loaded: 0,
        status: "queued",
        file,
      }));
      set((s) => ({ uploads: [...s.uploads, ...items], trayOpen: true }));
      pump();
    },
    cancel: (id) => {
      const u = get().uploads.find((x) => x.id === id);
      if (!u) return;
      if (u.status === "uploading") u.abort?.();
      else if (u.status === "queued") update(id, { status: "cancelled", finishedAt: Date.now() });
    },
    retry: (id) => {
      update(id, { status: "queued", loaded: 0, error: undefined });
      pump();
    },
    clearFinished: () =>
      set((s) => ({ uploads: s.uploads.filter((u) => u.status === "queued" || u.status === "uploading") })),
    setTrayOpen: (trayOpen) => set({ trayOpen }),
    setOnDone: (onDone) => set({ onDone }),
  };
});

/** Expand a DataTransfer (drop) into files with their relative paths, walking dropped folders. */
export async function filesFromDataTransfer(dt: DataTransfer): Promise<{ file: File; relPath: string }[]> {
  const out: { file: File; relPath: string }[] = [];
  const items = Array.from(dt.items ?? []);
  const entries = items
    .map((it) => (typeof it.webkitGetAsEntry === "function" ? it.webkitGetAsEntry() : null))
    .filter((e): e is FileSystemEntry => !!e);

  if (entries.length === 0) {
    for (const f of Array.from(dt.files)) out.push({ file: f, relPath: f.name });
    return out;
  }

  const walk = async (entry: FileSystemEntry, prefix: string): Promise<void> => {
    if (entry.isFile) {
      const file = await new Promise<File>((res, rej) => (entry as FileSystemFileEntry).file(res, rej));
      out.push({ file, relPath: joinPath(prefix, entry.name) });
    } else if (entry.isDirectory) {
      const reader = (entry as FileSystemDirectoryEntry).createReader();
      const all: FileSystemEntry[] = [];
      // readEntries returns in batches of up to 100
      for (;;) {
        const batch = await new Promise<FileSystemEntry[]>((res, rej) => reader.readEntries(res, rej));
        if (batch.length === 0) break;
        all.push(...batch);
      }
      for (const child of all) await walk(child, joinPath(prefix, entry.name));
    }
  };
  for (const e of entries) await walk(e, "");
  return out;
}
