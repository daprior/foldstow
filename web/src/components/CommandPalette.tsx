import { useEffect, useMemo, useRef, useState } from "react";
import { Dialog } from "radix-ui";
import { useQuery } from "@tanstack/react-query";
import { Search, FolderPlus, Upload, LayoutGrid, List, Columns3, Moon, Sun, Eye, CornerDownLeft, PanelRight, Keyboard } from "lucide-react";
import { clsx } from "clsx";
import type { Item } from "@/lib/types";
import { api } from "@/lib/api";
import { usePrefs } from "@/store/prefs";
import { useSelection } from "@/store/selection";
import { FileIcon } from "./FileIcon";
import { Kbd } from "./ui";
import { useBrowser } from "@/pages/browserContext";
import { modLabel, shiftLabel } from "@/lib/keys";
import { parentPath } from "@/lib/format";

interface Action {
  id: string;
  label: string;
  hint?: string;
  icon: React.ReactNode;
  run: () => void;
  keywords?: string;
}

export function CommandPalette({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { source, path, go, open: openItem, openDialog, pickUpload, readOnly } = useBrowser();
  const { setViewMode, theme, setTheme, toggleHidden, showHidden, toggleInspector } = usePrefs();
  const [q, setQ] = useState("");
  const [idx, setIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (open) {
      setQ("");
      setIdx(0);
      setTimeout(() => inputRef.current?.focus(), 10);
    }
  }, [open]);

  const actions: Action[] = useMemo(
    () =>
      [
        !readOnly && { id: "new-folder", label: "New Folder", hint: `${modLabel}${shiftLabel}N`, icon: <FolderPlus size={15} />, run: () => openDialog({ type: "newFolder" }) },
        !readOnly && { id: "upload", label: "Upload Files…", hint: `${modLabel}U`, icon: <Upload size={15} />, run: () => pickUpload() },
        { id: "view-icons", label: "View as Icons", hint: `${modLabel}1`, icon: <LayoutGrid size={15} />, run: () => setViewMode("icons") },
        { id: "view-list", label: "View as List", hint: `${modLabel}2`, icon: <List size={15} />, run: () => setViewMode("list") },
        { id: "view-columns", label: "View as Columns", hint: `${modLabel}3`, icon: <Columns3 size={15} />, run: () => setViewMode("columns") },
        { id: "inspector", label: "Toggle Info Panel", hint: `${modLabel}I`, icon: <PanelRight size={15} />, run: toggleInspector },
        { id: "hidden", label: showHidden ? "Hide Hidden Files" : "Show Hidden Files", hint: `${modLabel}${shiftLabel}.`, icon: <Eye size={15} />, run: toggleHidden },
        {
          id: "theme",
          label: theme === "dark" ? "Switch to Light Appearance" : "Switch to Dark Appearance",
          icon: theme === "dark" ? <Sun size={15} /> : <Moon size={15} />,
          run: () => setTheme(theme === "dark" ? "light" : "dark"),
          keywords: "theme dark light mode appearance",
        },
        { id: "shortcuts", label: "Keyboard Shortcuts", hint: "?", icon: <Keyboard size={15} />, run: () => openDialog({ type: "shortcuts" }) },
      ].filter(Boolean) as Action[],
    [readOnly, openDialog, pickUpload, setViewMode, toggleInspector, showHidden, toggleHidden, theme, setTheme],
  );

  const filteredActions = useMemo(() => {
    const s = q.trim().toLowerCase();
    if (!s) return actions;
    return actions.filter((a) => a.label.toLowerCase().includes(s) || a.keywords?.includes(s));
  }, [q, actions]);

  const [debounced, setDebounced] = useState("");
  useEffect(() => {
    const t = setTimeout(() => setDebounced(q.trim()), 180);
    return () => clearTimeout(t);
  }, [q]);

  const search = useQuery({
    queryKey: ["palette-search", source, debounced],
    queryFn: () => api.search(source, debounced, "", 40),
    enabled: open && debounced.length >= 2,
    staleTime: 10_000,
  });
  const files: Item[] = debounced.length >= 2 ? search.data?.items ?? [] : [];

  const rows = useMemo(() => [...filteredActions.map((a) => ({ kind: "action" as const, a })), ...files.map((f) => ({ kind: "file" as const, f }))], [filteredActions, files]);

  useEffect(() => setIdx(0), [rows.length, q]);

  const pick = (i: number) => {
    const r = rows[i];
    if (!r) return;
    onOpenChange(false);
    if (r.kind === "action") r.a.run();
    else {
      const f = r.f;
      if (f.isDir) go(f.path);
      else {
        const dir = parentPath(f.path);
        if (dir !== path) go(dir);
        setTimeout(() => {
          useSelection.getState().select(f.path);
          openItem(f);
        }, 50);
      }
    }
  };

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-[80] bg-ink/10 dark:bg-black/40" style={{ animation: "fade-in 120ms var(--ease-out)" }} />
        <Dialog.Content
          className="fixed top-[14vh] left-1/2 z-[81] w-[min(600px,calc(100vw-32px))] -translate-x-1/2 overflow-hidden rounded-[var(--radius-lg)] bg-surface shadow-lg outline-none"
          style={{ animation: "pop-in 180ms var(--ease-out)" }}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setIdx((i) => Math.min(rows.length - 1, i + 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setIdx((i) => Math.max(0, i - 1));
            } else if (e.key === "Enter") {
              e.preventDefault();
              pick(idx);
            }
          }}
        >
          <Dialog.Title className="sr-only">Command palette</Dialog.Title>
          <Dialog.Description className="sr-only">Search files or run a command</Dialog.Description>
          <div className="flex h-12 items-center gap-2.5 px-4 hairline-b">
            <Search size={16} className="text-ink-3" />
            <input
              ref={inputRef}
              value={q}
              onChange={(e) => setQ(e.target.value)}
              placeholder="Search files or type a command…"
              className="h-full flex-1 bg-transparent text-base text-ink outline-none placeholder:text-ink-3"
            />
            <Kbd>esc</Kbd>
          </div>
          <div className="max-h-[52vh] overflow-y-auto p-1.5 scroll-quiet">
            {filteredActions.length > 0 && <Group title="Commands" />}
            {rows.map((r, i) => {
              const active = i === idx;
              if (r.kind === "action")
                return (
                  <button key={r.a.id} onMouseEnter={() => setIdx(i)} onClick={() => pick(i)} className={clsx("flex h-9 w-full items-center gap-3 rounded-[var(--radius-sm)] px-2.5 text-left text-sm", active ? "bg-accent text-accent-ink" : "text-ink")}>
                    <span className={active ? "text-accent-ink" : "text-ink-2"}>{r.a.icon}</span>
                    <span className="flex-1">{r.a.label}</span>
                    {r.a.hint && <span className={clsx("text-xs tnum", active ? "text-accent-ink/70" : "text-ink-3")}>{r.a.hint}</span>}
                  </button>
                );
              const first = rows.findIndex((x) => x.kind === "file") === i;
              return (
                <div key={r.f.path}>
                  {first && <Group title={search.data?.truncated ? "Files (first 40)" : "Files"} />}
                  <button onMouseEnter={() => setIdx(i)} onClick={() => pick(i)} className={clsx("flex h-9 w-full items-center gap-3 rounded-[var(--radius-sm)] px-2.5 text-left text-sm", active ? "bg-accent text-accent-ink" : "text-ink")}>
                    <FileIcon item={r.f} source={source} size={18} thumbs={false} />
                    <span className="truncate">{r.f.name}</span>
                    <span className={clsx("ml-1 min-w-0 flex-1 truncate text-xs", active ? "text-accent-ink/70" : "text-ink-3")}>{parentPath(r.f.path) || "/"}</span>
                    {active && <CornerDownLeft size={13} className="text-accent-ink/70" />}
                  </button>
                </div>
              );
            })}
            {debounced.length >= 2 && search.isFetching && <div className="px-3 py-2 text-xs text-ink-3">Searching…</div>}
            {debounced.length >= 2 && !search.isFetching && files.length === 0 && filteredActions.length === 0 && <div className="px-3 py-6 text-center text-sm text-ink-3">Nothing matches “{q}”</div>}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}

function Group({ title }: { title: string }) {
  return <div className="px-2.5 pt-2 pb-1 text-2xs font-semibold tracking-[0.02em] text-ink-3 uppercase">{title}</div>;
}
