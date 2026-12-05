import { createContext, useContext } from "react";
import type { Item, Source } from "@/lib/types";
import type { useFsActions } from "@/hooks/useFs";

export type DialogState =
  | { type: "newFolder" }
  | { type: "rename"; item: Item }
  | { type: "delete"; items: Item[] }
  | { type: "shortcuts" }
  | null;

export interface BrowserCtx {
  source: string;
  sourceInfo: Source | undefined;
  readOnly: boolean;
  path: string;
  /** Visible, sorted items of the current folder (or search results). */
  items: Item[];
  /** Navigate to a folder in the same source. */
  go: (path: string) => void;
  /** Open an item: folders navigate, files open Quick Look. */
  open: (item: Item) => void;
  quickLook: (item: Item | null) => void;
  openDialog: (d: DialogState) => void;
  actions: ReturnType<typeof useFsActions>;
  /** Start a native file picker for uploads into `dir` (defaults to current folder). */
  pickUpload: (dir?: string) => void;
  /** Move or copy a set of item paths into a folder. */
  dropItems: (paths: string[], toDir: string, copy: boolean) => void;
  /** Upload dropped OS files into a folder. */
  dropFiles: (dt: DataTransfer, toDir: string) => void;
  download: (items: Item[]) => void;
  searchQuery: string;
  isSearching: boolean;
  /** Move items to the trash (or delete permanently when trash is disabled). */
  trashItems?: (items: Item[]) => void;
  /** Open the share sheet for one item. */
  share?: (item: Item) => void;
  /** True on the trash page, where the sidebar highlights Trash. */
  inTrash?: boolean;
}

export const BrowserContext = createContext<BrowserCtx | null>(null);

export function useBrowser(): BrowserCtx {
  const ctx = useContext(BrowserContext);
  if (!ctx) throw new Error("useBrowser outside Browser");
  return ctx;
}

export const DND_MIME = "application/x-foldstow-items";

export function readDraggedPaths(dt: DataTransfer): { source: string; paths: string[] } | null {
  try {
    const raw = dt.getData(DND_MIME);
    if (!raw) return null;
    const v = JSON.parse(raw) as unknown;
    if (!v || typeof v !== "object") return null;
    const { source, paths } = v as { source?: unknown; paths?: unknown };
    if (typeof source !== "string" || !Array.isArray(paths) || paths.length > 10_000) return null;
    if (!paths.every((p) => typeof p === "string" && p.length < 4096)) return null;
    return { source, paths: paths as string[] };
  } catch {
    return null;
  }
}

export function hasDraggedFiles(dt: DataTransfer | null): boolean {
  if (!dt) return false;
  return Array.from(dt.types ?? []).includes("Files") && !Array.from(dt.types ?? []).includes(DND_MIME);
}
