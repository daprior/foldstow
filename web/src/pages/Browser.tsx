import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router";
import type { Item } from "@/lib/types";
import { api, encodePath, rawUrl, trash as trashApi } from "@/lib/api";
import { useAuth } from "@/store/auth";
import { useToasts } from "@/store/toasts";
import { ShareSheet } from "@/components/ShareSheet";
import { useFsActions, useListing, useSources } from "@/hooks/useFs";
import { usePrefs } from "@/store/prefs";
import { useSelection } from "@/store/selection";
import { filesFromDataTransfer, useUploads } from "@/store/uploads";
import { toast } from "@/store/toasts";
import { sortItems } from "@/lib/sort";
import { isEditable, mod } from "@/lib/keys";
import { baseName, parentPath } from "@/lib/format";
import { previewMode } from "@/lib/filetypes";
import { BrowserContext, hasDraggedFiles, type BrowserCtx, type DialogState } from "./browserContext";
import { Sidebar } from "@/components/Sidebar";
import { Frame, sheetClass } from "@/components/Frame";
import { useNarrow } from "@/hooks/useMedia";
import { Toolbar } from "@/components/Toolbar";
import { IconGrid } from "@/components/views/IconGrid";
import { ListView } from "@/components/views/ListView";
import { ColumnView } from "@/components/views/ColumnView";
import { Inspector } from "@/components/Inspector";
import { QuickLook } from "@/components/QuickLook";
import { ItemContextMenu } from "@/components/ItemContextMenu";
import { CommandPalette } from "@/components/CommandPalette";
import { UploadTray } from "@/components/UploadTray";
import { Dialogs } from "@/components/Dialogs";
import { StatusBar } from "@/components/StatusBar";
import { DropOverlay } from "@/components/DropOverlay";
import { EmptyFolder, LoadError, NoResults } from "@/components/EmptyState";

export function Browser({ source, path }: { source: string; path: string }) {
  const navigate = useNavigate();
  const { data: sources } = useSources();
  const sourceInfo = sources?.find((s) => s.id === source);
  const readOnly = sourceInfo?.readOnly ?? false;
  const listing = useListing(source, path);
  const actions = useFsActions(source);
  const prefs = usePrefs();
  const narrow = useNarrow();
  // The info panel is an overlay on phones: never start with it covering the files.
  useEffect(() => {
    if (narrow && usePrefs.getState().inspectorOpen) usePrefs.getState().toggleInspector();
  }, [narrow]);
  const scrollRef = useRef<HTMLDivElement>(null);
  const searchRef = useRef<HTMLInputElement>(null);
  const fileInput = useRef<HTMLInputElement>(null);
  const uploadDir = useRef<string>(path);

  const [dialog, setDialog] = useState<DialogState>(null);
  const [ql, setQl] = useState<Item | null>(null);
  const [palette, setPalette] = useState(false);
  const [query, setQuery] = useState("");
  const [deep, setDeep] = useState<{ q: string; items: Item[]; truncated: boolean } | null>(null);
  const [dropping, setDropping] = useState(false);
  const [sharing, setSharing] = useState<Item | null>(null);
  const trashEnabled = useAuth((s) => s.trash?.enabled ?? false);

  // Clear search and selection when the folder changes.
  useEffect(() => {
    setQuery("");
    setDeep(null);
    useSelection.getState().clear();
    scrollRef.current?.querySelector(".overflow-auto")?.scrollTo({ top: 0 });
  }, [source, path]);

  useEffect(() => {
    if (deep && deep.q !== query) setDeep(null);
  }, [query, deep]);

  // Title and recents
  useEffect(() => {
    const name = baseName(path) || sourceInfo?.name || "Foldstow";
    document.title = `${name} – Foldstow`;
    if (path) prefs.pushRecent({ source, path, name });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source, path, sourceInfo?.name]);

  const items = useMemo(() => {
    if (deep) return sortItems(deep.items, prefs.sortKey, prefs.sortDir, prefs.foldersFirst);
    const raw = (listing.data?.items ?? []).filter((i) => prefs.showHidden || !i.isHidden);
    const q = query.trim().toLowerCase();
    const filtered = q ? raw.filter((i) => i.name.toLowerCase().includes(q)) : raw;
    return sortItems(filtered, prefs.sortKey, prefs.sortDir, prefs.foldersFirst);
  }, [listing.data, prefs.showHidden, prefs.sortKey, prefs.sortDir, prefs.foldersFirst, query, deep]);

  const go = useCallback(
    (p: string) => {
      navigate(`/s/${encodeURIComponent(source)}${p ? "/" + encodePath(p) : ""}`);
    },
    [navigate, source],
  );

  const quickLook = useCallback((item: Item | null) => setQl(item), []);

  const open = useCallback(
    (item: Item) => {
      if (item.isDir) go(item.path);
      else if (previewMode(item) !== "none") setQl(item);
      else window.open(rawUrl(source, item.path, { inline: true }), "_blank", "noopener,noreferrer");
    },
    [go, source],
  );

  const download = useCallback(
    (list: Item[]) => {
      for (const it of list) {
        const a = document.createElement("a");
        a.href = rawUrl(source, it.path, { download: true });
        a.download = it.isDir ? `${it.name || sourceInfo?.name || "folder"}.zip` : it.name;
        a.style.display = "none";
        document.body.appendChild(a);
        a.click();
        a.remove();
      }
    },
    [source, sourceInfo?.name],
  );

  const dropItems = useCallback(
    (paths: string[], toDir: string, copy: boolean) => {
      const filtered = paths.filter((p) => parentPath(p) !== toDir && !(toDir + "/").startsWith(p + "/"));
      if (filtered.length === 0) return;
      if (copy) actions.copy.mutate({ paths: filtered, toDir });
      else actions.move.mutate({ paths: filtered, toDir });
      useSelection.getState().clear();
    },
    [actions],
  );

  const enqueue = useUploads((s) => s.enqueue);
  const dropFiles = useCallback(
    (dt: DataTransfer, toDir: string) => {
      if (readOnly) return toast.error("This source is read-only");
      void filesFromDataTransfer(dt).then((files) => {
        if (files.length) enqueue(source, toDir, files);
      });
    },
    [enqueue, readOnly, source],
  );

  /** Finder-style delete: straight to the trash with an Undo, or a confirm when trash is off. */
  const trashItems = useCallback(
    (list: Item[]) => {
      if (list.length === 0) return;
      if (!trashEnabled) {
        setDialog({ type: "delete", items: list });
        return;
      }
      useSelection.getState().clear();
      actions.remove.mutate(
        { paths: list.map((i) => i.path) },
        {
          onSuccess: (r) => {
            if (r.removed === 0) return;
            const ids = r.trashIds;
            useToasts.getState().push({
              kind: "info",
              title: list.length === 1 ? `Moved “${list[0].name}” to Trash` : `Moved ${r.removed} items to Trash`,
              duration: 6000,
              action: ids.length
                ? {
                    label: "Undo",
                    onClick: () => {
                      void Promise.allSettled(ids.map((id) => trashApi.restore(source, id))).then(() => {
                        actions.refresh(path, ...list.map((i) => parentPath(i.path)));
                        toast.success(ids.length === 1 ? "Restored" : `Restored ${ids.length} items`);
                      });
                    },
                  }
                : undefined,
            });
          },
        },
      );
    },
    [trashEnabled, actions, source, path],
  );

  const pickUpload = useCallback((dir?: string) => {
    uploadDir.current = dir ?? path;
    fileInput.current?.click();
  }, [path]);

  // Refresh listings when uploads land.
  const setOnDone = useUploads((s) => s.setOnDone);
  useEffect(() => {
    setOnDone((u) => {
      if (u.source === source) actions.refresh(u.dir, parentPath(u.path));
    });
  }, [setOnDone, actions, source]);

  const deepSearch = useCallback(async () => {
    const q = query.trim();
    if (q.length < 1) return;
    try {
      const r = await api.search(source, q, path);
      setDeep({ q, items: r.items, truncated: r.truncated });
      if (r.truncated) toast.info("Showing the first results", "Narrow the search to see everything.");
    } catch (e) {
      toast.error("Search failed", (e as Error).message);
    }
  }, [query, source, path]);

  // Step Quick Look through files only.
  const stepQl = useCallback(
    (dir: 1 | -1) => {
      setQl((cur) => {
        if (!cur) return cur;
        const files = items.filter((i) => !i.isDir);
        const i = files.findIndex((f) => f.path === cur.path);
        const next = files[i + dir];
        if (next) useSelection.getState().select(next.path);
        return next ?? cur;
      });
    },
    [items],
  );

  // ---- Keyboard -------------------------------------------------------------
  const typeBuf = useRef({ s: "", t: 0 });
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (ql || dialog || palette) return;
      if (isEditable(e.target)) return;
      const sel = useSelection.getState();
      const ordered = items.map((i) => i.path);
      const cursorIdx = sel.cursor ? ordered.indexOf(sel.cursor) : -1;
      const picked = items.filter((i) => sel.selected.has(i.path));
      const cols = prefs.viewMode === "icons" ? Number(scrollRef.current?.querySelector?.("[data-cols]")?.getAttribute("data-cols") ?? 1) : 1;

      const moveTo = (idx: number, extend: boolean) => {
        if (items.length === 0) return;
        const clamped = Math.max(0, Math.min(items.length - 1, idx));
        const target = ordered[clamped];
        if (extend) sel.range(ordered, target);
        else sel.select(target);
      };

      if (mod(e)) {
        switch (e.key.toLowerCase()) {
          case "a":
            e.preventDefault();
            sel.set(ordered, ordered[0] ?? null);
            return;
          case "k":
            e.preventDefault();
            setPalette(true);
            return;
          case "i":
            e.preventDefault();
            prefs.toggleInspector();
            return;
          case "r":
            e.preventDefault();
            actions.refresh(path);
            return;
          case "u":
            if (!readOnly) {
              e.preventDefault();
              pickUpload();
            }
            return;
          case "n":
            if (e.shiftKey && !readOnly) {
              e.preventDefault();
              setDialog({ type: "newFolder" });
            }
            return;
          case "1":
          case "2":
          case "3":
            e.preventDefault();
            prefs.setViewMode((["icons", "list", "columns"] as const)[Number(e.key) - 1]);
            return;
          case ".":
            if (e.shiftKey) {
              e.preventDefault();
              prefs.toggleHidden();
            }
            return;
          case "\\":
            e.preventDefault();
            prefs.toggleSidebar();
            return;
          case "[":
            e.preventDefault();
            navigate(-1);
            return;
          case "]":
            e.preventDefault();
            navigate(1);
            return;
          case "arrowup":
            e.preventDefault();
            if (path) go(parentPath(path));
            return;
          case "arrowdown":
          case "o":
            e.preventDefault();
            if (picked.length === 1) open(picked[0]);
            return;
          case "backspace":
            if (!readOnly && picked.length) {
              e.preventDefault();
              trashItems(picked);
            }
            return;
        }
        return;
      }

      switch (e.key) {
        case "ArrowRight":
          e.preventDefault();
          moveTo(cursorIdx < 0 ? 0 : cursorIdx + 1, e.shiftKey);
          return;
        case "ArrowLeft":
          e.preventDefault();
          moveTo(cursorIdx < 0 ? 0 : cursorIdx - 1, e.shiftKey);
          return;
        case "ArrowDown":
          e.preventDefault();
          moveTo(cursorIdx < 0 ? 0 : cursorIdx + cols, e.shiftKey);
          return;
        case "ArrowUp":
          e.preventDefault();
          moveTo(cursorIdx < 0 ? 0 : cursorIdx - cols, e.shiftKey);
          return;
        case "Home":
          e.preventDefault();
          moveTo(0, e.shiftKey);
          return;
        case "End":
          e.preventDefault();
          moveTo(items.length - 1, e.shiftKey);
          return;
        case "Enter":
          e.preventDefault();
          if (picked.length === 1) open(picked[0]);
          return;
        case " ":
          e.preventDefault();
          if (picked.length === 1 && !picked[0].isDir) setQl(picked[0]);
          return;
        case "Escape":
          sel.clear();
          setQuery("");
          return;
        case "Backspace":
          e.preventDefault();
          if (path) go(parentPath(path));
          return;
        case "Delete":
          if (!readOnly && picked.length) {
            e.preventDefault();
            trashItems(picked);
          }
          return;
        case "F2":
          if (!readOnly && picked.length === 1) {
            e.preventDefault();
            sel.setRenaming(picked[0].path);
          }
          return;
        case "/":
          e.preventDefault();
          searchRef.current?.focus();
          return;
        case "?":
          e.preventDefault();
          setDialog({ type: "shortcuts" });
          return;
      }

      // Type-to-select
      if (e.key.length === 1 && !e.altKey) {
        const now = performance.now();
        const buf = now - typeBuf.current.t < 700 ? typeBuf.current.s + e.key : e.key;
        typeBuf.current = { s: buf, t: now };
        const hit = items.find((i) => i.name.toLowerCase().startsWith(buf.toLowerCase()));
        if (hit) sel.select(hit.path);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [items, ql, dialog, palette, prefs, path, go, open, actions, readOnly, pickUpload, navigate, trashItems]);

  // ---- OS file drag ---------------------------------------------------------
  const dragDepth = useRef(0);
  const onDragEnter = (e: React.DragEvent) => {
    if (!hasDraggedFiles(e.dataTransfer)) return;
    dragDepth.current++;
    setDropping(true);
  };
  const onDragLeave = (e: React.DragEvent) => {
    if (!hasDraggedFiles(e.dataTransfer)) return;
    dragDepth.current = Math.max(0, dragDepth.current - 1);
    if (dragDepth.current === 0) setDropping(false);
  };
  const onDragOver = (e: React.DragEvent) => {
    if (hasDraggedFiles(e.dataTransfer)) {
      e.preventDefault();
      e.dataTransfer.dropEffect = "copy";
    }
  };
  const onDrop = (e: React.DragEvent) => {
    dragDepth.current = 0;
    setDropping(false);
    if (!hasDraggedFiles(e.dataTransfer)) return;
    e.preventDefault();
    dropFiles(e.dataTransfer, path);
  };

  const ctx: BrowserCtx = {
    source,
    sourceInfo,
    readOnly,
    path,
    items,
    go,
    open,
    quickLook,
    openDialog: setDialog,
    actions,
    pickUpload,
    dropItems,
    dropFiles,
    download,
    searchQuery: deep?.q ?? query,
    isSearching: !!deep || query.trim().length > 0,
    trashItems,
    share: setSharing,
  };

  const folderName = baseName(path) || sourceInfo?.name || "this location";
  const showPaths = !!deep;

  return (
    <BrowserContext.Provider value={ctx}>
      <div className="contents" onDragEnter={onDragEnter} onDragLeave={onDragLeave} onDragOver={onDragOver} onDrop={onDrop}>
      <Frame sidebar={<Sidebar />} inspector={prefs.inspectorOpen ? <Inspector listing={listing.data} /> : undefined} onCloseInspector={prefs.toggleInspector}>

        <main className={sheetClass}>
          <Toolbar query={query} onQuery={setQuery} onDeepSearch={deepSearch} searchRef={searchRef} />

          <ItemContextMenu>
            <div className="relative min-h-0 flex-1 outline-none">
              {listing.isLoading && !listing.data ? (
                <Skeleton mode={prefs.viewMode} />
              ) : listing.error ? (
                <LoadError message={listing.error.message} onRetry={() => listing.refetch()} />
              ) : items.length === 0 && (deep || query.trim()) ? (
                <NoResults query={deep?.q ?? query} />
              ) : items.length === 0 ? (
                <EmptyFolder readOnly={readOnly} onUpload={() => pickUpload()} onNewFolder={() => setDialog({ type: "newFolder" })} />
              ) : prefs.viewMode === "columns" && !deep && !narrow ? (
                <ColumnView items={items} />
              ) : (
                <div ref={scrollRef} className="h-full min-h-0">
                  {prefs.viewMode === "list" || (deep && prefs.viewMode === "columns") ? (
                    <ListView items={items} showPath={showPaths} />
                  ) : (
                    <IconGrid items={items} showPath={showPaths} />
                  )}
                </div>
              )}
              <DropOverlay active={dropping && !readOnly} folderName={folderName} />
            </div>
          </ItemContextMenu>

          <StatusBar />
        </main>

        </Frame>

        <input
          ref={fileInput}
          type="file"
          multiple
          className="hidden"
          onChange={(e) => {
            const files = Array.from(e.target.files ?? []).map((file) => ({ file, relPath: file.name }));
            if (files.length) enqueue(source, uploadDir.current, files);
            e.target.value = "";
          }}
        />

        <QuickLook item={ql} onClose={() => setQl(null)} onStep={stepQl} />
        <CommandPalette open={palette} onOpenChange={setPalette} />
        <Dialogs dialog={dialog} onClose={() => setDialog(null)} />
        <ShareSheet item={sharing} source={source} onClose={() => setSharing(null)} />
        <UploadTray />
      </div>
    </BrowserContext.Provider>
  );
}

function Skeleton({ mode }: { mode: string }) {
  if (mode === "list") {
    return (
      <div className="px-3 pt-[38px]">
        {Array.from({ length: 12 }).map((_, i) => (
          <div key={i} className="flex h-7 items-center gap-3 px-2" style={{ opacity: 1 - i * 0.07 }}>
            <div className="skeleton h-4 w-4" />
            <div className="skeleton h-3" style={{ width: `${30 + ((i * 37) % 40)}%` }} />
            <div className="skeleton ml-auto h-3 w-24" />
            <div className="skeleton h-3 w-14" />
          </div>
        ))}
      </div>
    );
  }
  return (
    <div className="flex flex-wrap gap-0 p-4">
      {Array.from({ length: 14 }).map((_, i) => (
        <div key={i} className="flex w-[140px] flex-col items-center pt-2" style={{ opacity: 1 - i * 0.06 }}>
          <div className="skeleton h-[76px] w-[76px] rounded-[var(--radius-md)]" />
          <div className="skeleton mt-3 h-3 w-16" />
        </div>
      ))}
    </div>
  );
}
