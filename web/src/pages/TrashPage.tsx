import { useEffect, useMemo, useState } from "react";
import { useNavigate, useParams } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RotateCcw, Trash2, PanelLeft } from "lucide-react";
import { clsx } from "clsx";
import { trash as trashApi, ApiError } from "@/lib/api";
import type { TrashItem } from "@/lib/types";
import { useSources, useFsActions } from "@/hooks/useFs";
import { usePrefs } from "@/store/prefs";
import { useAuth } from "@/store/auth";
import { toast } from "@/store/toasts";
import { formatBytes, formatDate, parentPath, pluralize } from "@/lib/format";
import { encodePath } from "@/lib/api";
import { Sidebar } from "@/components/Sidebar";
import { Frame, sheetClass } from "@/components/Frame";
import { useNarrow } from "@/hooks/useMedia";
import { useUI } from "@/store/ui";
import { FileIcon } from "@/components/FileIcon";
import { Sheet, Spinner, IconButton } from "@/components/ui";
import { Empty } from "@/components/EmptyState";
import { Dialogs } from "@/components/Dialogs";
import { BrowserContext, type BrowserCtx, type DialogState } from "./browserContext";
import { modLabel } from "@/lib/keys";

export function TrashPage() {
  const { source = "" } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const { data: sources } = useSources();
  const sourceInfo = sources?.find((s) => s.id === source);
  const prefs = usePrefs();
  const narrow = useNarrow();
  const setNavOpen = useUI((s) => s.setNavOpen);
  const retention = useAuth((s) => s.trash?.retentionDays ?? 0);
  const actions = useFsActions(source);
  const [dialog, setDialog] = useState<DialogState>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [confirm, setConfirm] = useState<"empty" | TrashItem[] | null>(null);

  useEffect(() => {
    document.title = "Trash – Foldstow";
  }, []);

  const q = useQuery({ queryKey: ["trash", source], queryFn: () => trashApi.list(source), enabled: !!source });
  const items = q.data?.items ?? [];

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ["trash", source] });
    void qc.invalidateQueries({ queryKey: ["listing", source] });
  };

  const restore = useMutation({
    mutationFn: async (list: TrashItem[]) => {
      const results = await Promise.allSettled(list.map((t) => trashApi.restore(source, t.id)));
      return results;
    },
    onSuccess: (results, list) => {
      refresh();
      setSelected(new Set());
      const ok = results.filter((r) => r.status === "fulfilled").length;
      const failed = results.find((r) => r.status === "rejected") as PromiseRejectedResult | undefined;
      if (ok) toast.success(ok === 1 ? `Restored “${list[0].name}”` : `Restored ${ok} items`);
      if (failed) toast.error("Some items couldn't be restored", (failed.reason as ApiError).message);
    },
  });

  const purge = useMutation({
    mutationFn: async (list: TrashItem[]) => Promise.allSettled(list.map((t) => trashApi.remove(source, t.id))),
    onSuccess: (_r, list) => {
      refresh();
      setSelected(new Set());
      setConfirm(null);
      toast.success(list.length === 1 ? "Deleted permanently" : `Deleted ${list.length} items permanently`);
    },
    onError: (e: ApiError) => toast.error("Couldn't delete", e.message),
  });

  const empty = useMutation({
    mutationFn: () => trashApi.empty(source),
    onSuccess: () => {
      refresh();
      setSelected(new Set());
      setConfirm(null);
      toast.success("Trash emptied");
    },
    onError: (e: ApiError) => toast.error("Couldn't empty trash", e.message),
  });

  const picked = useMemo(() => items.filter((i) => selected.has(i.id)), [items, selected]);

  // Minimal browser context so the shared sidebar works here.
  const ctx: BrowserCtx = {
    source,
    sourceInfo,
    readOnly: sourceInfo?.readOnly ?? false,
    path: "",
    items: [],
    go: (p) => navigate(`/s/${encodeURIComponent(source)}${p ? "/" + encodePath(p) : ""}`),
    open: () => undefined,
    quickLook: () => undefined,
    openDialog: setDialog,
    actions,
    pickUpload: () => undefined,
    dropItems: () => undefined,
    dropFiles: () => undefined,
    download: () => undefined,
    searchQuery: "",
    isSearching: false,
    inTrash: true,
  };

  return (
    <BrowserContext.Provider value={ctx}>
      <Frame sidebar={<Sidebar />}>
        <main className={sheetClass}>
          <header className="z-20 flex h-12 shrink-0 items-center gap-2 px-2 glass hairline-b">
            <IconButton label={prefs.sidebarOpen ? "Hide sidebar" : "Show sidebar"} shortcut={`${modLabel}\\`} onClick={() => (narrow ? setNavOpen(true) : prefs.toggleSidebar())}>
              <PanelLeft size={16} />
            </IconButton>
            <div className="ml-2 flex items-center gap-2 text-sm">
              <Trash2 size={15} className="text-ink-3" />
              <span className="font-semibold text-ink">Trash</span>
              <span className="text-ink-3">· {sourceInfo?.name ?? source}</span>
            </div>
            <div className="ml-auto flex items-center gap-1">
              {picked.length > 0 && (
                <>
                  <button className="btn btn-secondary h-7" onClick={() => restore.mutate(picked)} disabled={restore.isPending}>
                    <RotateCcw size={13} /> Restore {picked.length > 1 ? picked.length : ""}
                  </button>
                  <button className="btn btn-ghost h-7 text-danger" onClick={() => setConfirm(picked)}>
                    <Trash2 size={13} /> Delete now
                  </button>
                  <div className="mx-1 h-5 w-px bg-line" />
                </>
              )}
              <button className="btn btn-secondary h-7" onClick={() => setConfirm("empty")} disabled={items.length === 0}>
                Empty Trash
              </button>
            </div>
          </header>

          <div className="min-h-0 flex-1 overflow-auto scroll-quiet" onMouseDown={(e) => !(e.target as HTMLElement).closest("[data-row]") && setSelected(new Set())}>
            {q.isLoading ? (
              <div className="flex justify-center py-12 text-ink-3">
                <Spinner />
              </div>
            ) : items.length === 0 ? (
              <Empty icon={<Trash2 size={40} strokeWidth={1.25} />} title="Trash is empty" body={retention ? `Deleted items stay here for ${retention} days, then they're removed for good.` : "Deleted items stay here until you remove them."} />
            ) : (
              <table className="w-full border-collapse text-sm">
                <thead className="sticky top-0 z-10 bg-surface/90 text-xs text-ink-2 backdrop-blur-md">
                  <tr className="hairline-b">
                    <th className="h-[30px] px-4 text-left font-medium" style={{ paddingLeft: 44 }}>Name</th>
                    <th className="px-2 text-left font-medium">Original location</th>
                    <th className="px-2 text-left font-medium">Deleted</th>
                    <th className="px-2 text-right font-medium">Size</th>
                    <th className="w-24" />
                  </tr>
                </thead>
                <tbody>
                  {items.map((t, idx) => {
                    const isSel = selected.has(t.id);
                    return (
                      <tr
                        key={t.id}
                        data-row
                        onMouseDown={(e) => {
                          if (e.button !== 0) return;
                          setSelected((prev) => {
                            const next = e.metaKey || e.ctrlKey ? new Set(prev) : new Set<string>();
                            if (next.has(t.id)) next.delete(t.id);
                            else next.add(t.id);
                            return next;
                          });
                        }}
                        className={clsx("h-9 cursor-default", isSel ? "bg-accent text-accent-ink" : idx % 2 === 1 ? "bg-surface-2/60" : "", !isSel && "hover:bg-surface-3/70")}
                      >
                        <td className="px-4">
                          <div className="flex items-center gap-3">
                            <FileIcon item={{ name: t.name, path: t.originalPath, isDir: t.isDir, size: t.size, modified: t.deletedAt, mime: "" }} source={source} size={20} thumbs={false} />
                            <span className="truncate">{t.name}</span>
                          </div>
                        </td>
                        <td className={clsx("max-w-[260px] truncate px-2", isSel ? "text-accent-ink/80" : "text-ink-2")}>/{parentPath(t.originalPath)}</td>
                        <td className={clsx("px-2 whitespace-nowrap tnum", isSel ? "text-accent-ink/80" : "text-ink-2")}>
                          {formatDate(t.deletedAt)}
                          {t.deletedByName && <span className={isSel ? "text-accent-ink/60" : "text-ink-3"}> · {t.deletedByName}</span>}
                        </td>
                        <td className={clsx("px-2 text-right whitespace-nowrap tnum", isSel ? "text-accent-ink/80" : "text-ink-2")}>{t.isDir && !t.size ? "–" : formatBytes(t.size)}</td>
                        <td className="px-2">
                          <div className={clsx("flex justify-end gap-0.5", !isSel && "opacity-0 group-hover:opacity-100 [tr:hover_&]:opacity-100")}>
                            <IconButton label="Restore" onClick={(e) => { e.stopPropagation(); restore.mutate([t]); }} className={isSel ? "text-accent-ink hover:bg-white/20 hover:text-accent-ink" : ""}>
                              <RotateCcw size={14} />
                            </IconButton>
                            <IconButton label="Delete permanently" onClick={(e) => { e.stopPropagation(); setConfirm([t]); }} className={isSel ? "text-accent-ink hover:bg-white/20 hover:text-accent-ink" : "hover:text-danger"}>
                              <Trash2 size={14} />
                            </IconButton>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </div>
          <footer className="flex h-6 shrink-0 items-center justify-center px-3 text-2xs text-ink-3 hairline-t tnum">
            {pluralize(items.length, "item", "items")}
            {q.data?.total ? `, ${formatBytes(q.data.total)}` : ""}
            {picked.length > 0 ? ` · ${picked.length} selected` : ""}
          </footer>
        </main>
      </Frame>

      <Sheet
        open={confirm !== null}
        onOpenChange={(o) => !o && setConfirm(null)}
        title={confirm === "empty" ? "Empty the Trash?" : Array.isArray(confirm) && confirm.length === 1 ? `Delete “${confirm[0].name}” permanently?` : `Delete ${Array.isArray(confirm) ? confirm.length : 0} items permanently?`}
        description="This can't be undone."
      >
        <div className="flex justify-end gap-2">
          <button className="btn btn-secondary" onClick={() => setConfirm(null)} autoFocus>
            Cancel
          </button>
          <button className="btn btn-danger" onClick={() => (confirm === "empty" ? empty.mutate() : Array.isArray(confirm) && purge.mutate(confirm))} disabled={empty.isPending || purge.isPending}>
            {empty.isPending || purge.isPending ? <Spinner size={14} /> : confirm === "empty" ? "Empty Trash" : "Delete"}
          </button>
        </div>
      </Sheet>
      <Dialogs dialog={dialog} onClose={() => setDialog(null)} />
    </BrowserContext.Provider>
  );
}
