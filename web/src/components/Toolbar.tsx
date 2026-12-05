import { useEffect, useRef, useState, type DragEvent } from "react";
import { useNavigate } from "react-router";
import { DropdownMenu } from "radix-ui";
import {
  ChevronLeft,
  ChevronRight,
  ChevronDown,
  LayoutGrid,
  List,
  Columns3,
  Search,
  X,
  FolderPlus,
  Upload,
  PanelLeft,
  PanelRight,
  ArrowDownUp,
  Check,
  Eye,
  EyeOff,
  HardDrive,
  MoreHorizontal,
  Download,
  RefreshCw,
} from "lucide-react";
import { clsx } from "clsx";
import { usePrefs } from "@/store/prefs";
import { IconButton, Kbd } from "./ui";
import { modLabel, shiftLabel } from "@/lib/keys";
import type { SortKey, ViewMode } from "@/lib/types";
import { DND_MIME, hasDraggedFiles, readDraggedPaths, useBrowser } from "@/pages/browserContext";
import { useSources } from "@/hooks/useFs";
import { useNarrow } from "@/hooks/useMedia";
import { useUI } from "@/store/ui";

export function Toolbar({
  query,
  onQuery,
  onDeepSearch,
  searchRef,
}: {
  query: string;
  onQuery: (q: string) => void;
  onDeepSearch: () => void;
  searchRef: React.RefObject<HTMLInputElement | null>;
}) {
  const navigate = useNavigate();
  const { viewMode, setViewMode, sidebarOpen, inspectorOpen, toggleSidebar, toggleInspector, sortKey, sortDir, setSort, showHidden, toggleHidden, iconSize, setIconSize } = usePrefs();
  const { openDialog, pickUpload, readOnly, actions, path, download } = useBrowser();
  const narrow = useNarrow();
  const setNavOpen = useUI((s) => s.setNavOpen);

  return (
    <header className="z-20 flex h-12 shrink-0 items-center gap-1 px-2 glass hairline-b max-md:pt-[env(safe-area-inset-top)] max-md:h-[calc(3rem+env(safe-area-inset-top))]">
      <IconButton label={sidebarOpen ? "Hide sidebar" : "Show sidebar"} shortcut={`${modLabel}\\`} onClick={() => (narrow ? setNavOpen(true) : toggleSidebar())} active={false}>
        <PanelLeft size={16} />
      </IconButton>

      <div className="ml-1 flex items-center max-md:hidden">
        <IconButton label="Back" shortcut={`${modLabel}[`} onClick={() => navigate(-1)}>
          <ChevronLeft size={17} />
        </IconButton>
        <IconButton label="Forward" shortcut={`${modLabel}]`} onClick={() => navigate(1)}>
          <ChevronRight size={17} />
        </IconButton>
      </div>

      <Breadcrumb />

      <div className="ml-auto flex items-center gap-1">
        <SearchField ref={searchRef} value={query} onChange={onQuery} onEnter={onDeepSearch} />

        <div className="max-md:hidden">
          <ViewSwitcher value={viewMode} onChange={setViewMode} />
        </div>

        <DropdownMenu.Root>
          <DropdownMenu.Trigger asChild>
            <button className="tb max-md:hidden" aria-label="Sort and view options">
              <ArrowDownUp size={15} />
              <ChevronDown size={11} className="-ml-1 text-ink-3" />
            </button>
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content className="menu z-50" align="end" sideOffset={6}>
              <DropdownMenu.Label className="px-2 py-1 text-2xs font-semibold tracking-[0.02em] text-ink-3 uppercase">Sort by</DropdownMenu.Label>
              {(
                [
                  ["name", "Name"],
                  ["kind", "Kind"],
                  ["modified", "Date Modified"],
                  ["size", "Size"],
                ] as [SortKey, string][]
              ).map(([k, label]) => (
                <DropdownMenu.Item key={k} className="menu-item" onSelect={() => setSort(k)}>
                  <span className="w-4">{sortKey === k && <Check size={13} />}</span>
                  {label}
                  {sortKey === k && <span className="menu-hint">{sortDir === "asc" ? "↑" : "↓"}</span>}
                </DropdownMenu.Item>
              ))}
              {viewMode === "icons" && (
                <>
                  <DropdownMenu.Separator className="menu-sep" />
                  <DropdownMenu.Label className="px-2 py-1 text-2xs font-semibold tracking-[0.02em] text-ink-3 uppercase">Icon size</DropdownMenu.Label>
                  {(
                    [
                      ["s", "Small"],
                      ["m", "Medium"],
                      ["l", "Large"],
                    ] as const
                  ).map(([k, label]) => (
                    <DropdownMenu.Item key={k} className="menu-item" onSelect={() => setIconSize(k)}>
                      <span className="w-4">{iconSize === k && <Check size={13} />}</span>
                      {label}
                    </DropdownMenu.Item>
                  ))}
                </>
              )}
              <DropdownMenu.Separator className="menu-sep" />
              <DropdownMenu.Item className="menu-item" onSelect={toggleHidden}>
                <span className="w-4">{showHidden ? <EyeOff size={13} /> : <Eye size={13} />}</span>
                {showHidden ? "Hide hidden files" : "Show hidden files"}
                <span className="menu-hint">
                  {modLabel}
                  {shiftLabel}.
                </span>
              </DropdownMenu.Item>
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>

        <div className="mx-1 h-5 w-px bg-line max-md:hidden" />

        {!readOnly && !narrow && (
          <>
            <IconButton label="New folder" shortcut={`${modLabel}${shiftLabel}N`} onClick={() => openDialog({ type: "newFolder" })}>
              <FolderPlus size={16} />
            </IconButton>
            <IconButton label="Upload files" shortcut={`${modLabel}U`} onClick={() => pickUpload()}>
              <Upload size={16} />
            </IconButton>
          </>
        )}

        <DropdownMenu.Root>
          <DropdownMenu.Trigger asChild>
            <button className="tb" aria-label="More">
              <MoreHorizontal size={16} />
            </button>
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content className="menu z-50" align="end" sideOffset={6}>
              {narrow && (
                <>
                  {!readOnly && (
                    <>
                      <DropdownMenu.Item className="menu-item" onSelect={() => pickUpload()}>
                        <Upload size={14} /> Upload files
                      </DropdownMenu.Item>
                      <DropdownMenu.Item className="menu-item" onSelect={() => openDialog({ type: "newFolder" })}>
                        <FolderPlus size={14} /> New folder
                      </DropdownMenu.Item>
                    </>
                  )}
                  <DropdownMenu.Item className="menu-item" onSelect={() => setViewMode(viewMode === "list" ? "icons" : "list")}>
                    {viewMode === "list" ? <LayoutGrid size={14} /> : <List size={14} />} {viewMode === "list" ? "View as icons" : "View as list"}
                  </DropdownMenu.Item>
                  <DropdownMenu.Item className="menu-item" onSelect={toggleHidden}>
                    {showHidden ? <EyeOff size={14} /> : <Eye size={14} />} {showHidden ? "Hide hidden files" : "Show hidden files"}
                  </DropdownMenu.Item>
                  <DropdownMenu.Separator className="menu-sep" />
                </>
              )}
              <DropdownMenu.Item className="menu-item" onSelect={() => download([{ name: path.split("/").pop() || "root", path, isDir: true, size: 0, modified: "", mime: "" }])}>
                <Download size={14} /> Download folder as ZIP
              </DropdownMenu.Item>
              <DropdownMenu.Item className="menu-item" onSelect={() => actions.refresh(path)}>
                <RefreshCw size={14} /> Refresh
                <span className="menu-hint">{modLabel}R</span>
              </DropdownMenu.Item>
              <DropdownMenu.Separator className="menu-sep" />
              <DropdownMenu.Item className="menu-item" onSelect={() => openDialog({ type: "shortcuts" })}>
                Keyboard shortcuts
                <span className="menu-hint">?</span>
              </DropdownMenu.Item>
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>

        <IconButton className="max-md:hidden" label={inspectorOpen ? "Hide info" : "Show info"} shortcut={`${modLabel}I`} onClick={toggleInspector} active={inspectorOpen}>
          <PanelRight size={16} />
        </IconButton>
      </div>
    </header>
  );
}

function ViewSwitcher({ value, onChange }: { value: ViewMode; onChange: (v: ViewMode) => void }) {
  const opts: { v: ViewMode; Icon: typeof LayoutGrid; label: string; key: string }[] = [
    { v: "icons", Icon: LayoutGrid, label: "Icons", key: "1" },
    { v: "list", Icon: List, label: "List", key: "2" },
    { v: "columns", Icon: Columns3, label: "Columns", key: "3" },
  ];
  const idx = opts.findIndex((o) => o.v === value);
  return (
    <div className="relative mx-1 inline-flex h-7 items-center rounded-[var(--radius-sm)] bg-surface-3 p-0.5" role="radiogroup" aria-label="View">
      <div
        className="absolute top-0.5 bottom-0.5 w-7 rounded-[5px] seg-thumb"
        style={{ left: 2 + idx * 28, transition: "left 220ms var(--ease-spring)" }}
      />
      {opts.map(({ v, Icon, label, key }) => (
        <IconButton
          key={v}
          label={`View as ${label}`}
          shortcut={`${modLabel}${key}`}
          role="radio"
          aria-checked={value === v}
          onClick={() => onChange(v)}
          className={clsx("relative z-10 h-6 w-7 min-w-0 rounded-[5px] bg-transparent px-0 hover:bg-transparent", value === v ? "text-ink" : "text-ink-3 hover:text-ink-2")}
        >
          <Icon size={14} />
        </IconButton>
      ))}
    </div>
  );
}

import { forwardRef } from "react";
const SearchField = forwardRef<HTMLInputElement, { value: string; onChange: (v: string) => void; onEnter: () => void }>(function SearchField({ value, onChange, onEnter }, ref) {
  const [focused, setFocused] = useState(false);
  const wide = focused || value.length > 0;
  return (
    <div
      className={clsx("relative flex h-7 items-center rounded-[var(--radius-sm)] bg-surface-3 transition-[width,box-shadow] duration-200", wide ? "w-[260px] max-md:w-[180px]" : "w-[160px] max-md:w-[112px]")}
      style={{ boxShadow: focused ? "0 0 0 1px var(--accent), 0 0 0 4px var(--accent-ring)" : undefined, transitionTimingFunction: "var(--ease-out)" }}
    >
      <Search size={13} className="absolute left-2 text-ink-3" />
      <input
        ref={ref}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onKeyDown={(e) => {
          if (e.key === "Enter") onEnter();
          if (e.key === "Escape") {
            onChange("");
            (e.target as HTMLInputElement).blur();
          }
          e.stopPropagation();
        }}
        placeholder="Search"
        aria-label="Search this folder"
        className="h-full w-full bg-transparent pr-7 pl-7 text-sm text-ink outline-none placeholder:text-ink-3"
      />
      {value ? (
        <button className="absolute right-1.5 flex h-4 w-4 items-center justify-center rounded-full bg-ink-3 text-surface hover:bg-ink-2" onClick={() => onChange("")} aria-label="Clear search">
          <X size={10} strokeWidth={3} />
        </button>
      ) : (
        !focused && <Kbd className="absolute right-1.5 h-4 min-w-4 text-[10px]">/</Kbd>
      )}
    </div>
  );
});

function Breadcrumb() {
  const { source, path, go, dropItems, dropFiles, readOnly } = useBrowser();
  const { data: sources } = useSources();
  const name = sources?.find((s) => s.id === source)?.name ?? source;
  const segs = path.split("/").filter(Boolean);
  const crumbs = [{ label: name, path: "", root: true }, ...segs.map((s, i) => ({ label: s, path: segs.slice(0, i + 1).join("/"), root: false }))];

  // Collapse the middle when there are many segments.
  const MAX = 5;
  let shown: (typeof crumbs[number] | { ellipsis: true; hidden: typeof crumbs })[] = crumbs;
  if (crumbs.length > MAX) {
    shown = [crumbs[0], { ellipsis: true, hidden: crumbs.slice(1, crumbs.length - 2) }, ...crumbs.slice(-2)];
  }

  const dropProps = (target: string) => ({
    onDragOver: (e: DragEvent) => {
      if (readOnly) return;
      const internal = Array.from(e.dataTransfer.types).includes(DND_MIME);
      const files = hasDraggedFiles(e.dataTransfer);
      if (!internal && !files) return;
      if (target === path && !files) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = files || e.altKey ? "copy" : "move";
      (e.currentTarget as HTMLElement).dataset.dropTarget = "true";
    },
    onDragLeave: (e: DragEvent) => delete (e.currentTarget as HTMLElement).dataset.dropTarget,
    onDrop: (e: DragEvent) => {
      delete (e.currentTarget as HTMLElement).dataset.dropTarget;
      e.preventDefault();
      const dragged = readDraggedPaths(e.dataTransfer);
      if (dragged && dragged.source === source) dropItems(dragged.paths, target, e.altKey);
      else if (hasDraggedFiles(e.dataTransfer)) dropFiles(e.dataTransfer, target);
    },
  });

  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    ref.current?.scrollTo({ left: ref.current.scrollWidth });
  }, [path]);

  return (
    <nav ref={ref} aria-label="Path" className="ml-2 flex min-w-0 flex-1 items-center overflow-x-auto text-sm whitespace-nowrap [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
      {shown.map((c, i) => {
        const last = i === shown.length - 1;
        if ("ellipsis" in c) {
          return (
            <span key="ellipsis" className="flex items-center">
              <DropdownMenu.Root>
                <DropdownMenu.Trigger asChild>
                  <button className="tb h-6 px-1 text-ink-2">…</button>
                </DropdownMenu.Trigger>
                <DropdownMenu.Portal>
                  <DropdownMenu.Content className="menu z-50" align="start" sideOffset={4}>
                    {c.hidden.map((h) => (
                      <DropdownMenu.Item key={h.path} className="menu-item" onSelect={() => go(h.path)}>
                        {h.label}
                      </DropdownMenu.Item>
                    ))}
                  </DropdownMenu.Content>
                </DropdownMenu.Portal>
              </DropdownMenu.Root>
              <ChevronRight size={13} className="mx-0.5 shrink-0 text-ink-4" />
            </span>
          );
        }
        return (
          <span key={c.path || "__root"} className="flex items-center">
            <button
              onClick={() => go(c.path)}
              {...dropProps(c.path)}
              className={clsx(
                "flex h-6 max-w-[220px] items-center gap-1.5 rounded-[var(--radius-xs)] px-1.5 transition-colors duration-100",
                last ? "font-semibold text-ink" : "text-ink-2 hover:bg-surface-3 hover:text-ink",
                "data-[drop-target=true]:bg-accent-selection data-[drop-target=true]:text-ink",
              )}
            >
              {c.root && <HardDrive size={13} className="shrink-0 text-ink-3" />}
              <span className="truncate">{c.label}</span>
            </button>
            {!last && <ChevronRight size={13} className="mx-0.5 shrink-0 text-ink-4" />}
          </span>
        );
      })}
    </nav>
  );
}
