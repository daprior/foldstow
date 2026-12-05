import { useEffect, useRef } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { ChevronDown, ChevronUp } from "lucide-react";
import { clsx } from "clsx";
import type { Item, SortKey } from "@/lib/types";
import { useSelection } from "@/store/selection";
import { usePrefs } from "@/store/prefs";
import { FileIcon } from "@/components/FileIcon";
import { InlineRename } from "@/components/InlineRename";
import { useItemInteraction } from "@/hooks/useItemInteraction";
import { useBrowser } from "@/pages/browserContext";
import { formatBytes, formatDate } from "@/lib/format";
import { describe } from "@/lib/filetypes";

const ROW = 28;

const columns: { key: SortKey; label: string; className: string }[] = [
  { key: "name", label: "Name", className: "flex-1 min-w-0" },
  { key: "modified", label: "Date Modified", className: "w-[172px] shrink-0" },
  { key: "size", label: "Size", className: "w-[88px] shrink-0 text-right" },
  { key: "kind", label: "Kind", className: "w-[140px] shrink-0" },
];

export function ListView({ items, showPath }: { items: Item[]; showPath?: boolean }) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const { source, actions } = useBrowser();
  const selected = useSelection((s) => s.selected);
  const cursor = useSelection((s) => s.cursor);
  const renaming = useSelection((s) => s.renaming);
  const { sortKey, sortDir, setSort } = usePrefs();
  const { onMouseDown, onClick, onDragStart, dropTargetProps } = useItemInteraction(items);

  const virt = useVirtualizer({
    count: items.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW,
    overscan: 12,
    paddingStart: 30,
  });

  useEffect(() => {
    if (!cursor) return;
    const i = items.findIndex((x) => x.path === cursor);
    if (i >= 0) virt.scrollToIndex(i, { align: "auto" });
  }, [cursor, items, virt]);

  return (
    <div ref={scrollRef} className="h-full overflow-auto scroll-quiet" style={{ overflowAnchor: "none" }}>
    <div
      className="relative min-h-full"
      style={{ height: virt.getTotalSize() + 12 }}
      onMouseDown={(e) => {
        if (e.button === 0 && !(e.target as HTMLElement).closest("[data-item],[data-header]")) useSelection.getState().clear();
      }}
    >
      {/* Header */}
      <div
        data-header
        className="sticky top-0 z-10 flex h-[30px] items-center bg-surface/90 px-3 text-xs text-ink-2 backdrop-blur-md hairline-b"
        style={{ paddingLeft: 12 + 20 + 8 }}
      >
        {columns.map((c) => {
          const active = sortKey === c.key;
          return (
            <button
              key={c.key}
              onClick={() => setSort(c.key)}
              className={clsx(
                "flex h-full items-center gap-1 px-2 text-left hover:text-ink",
                c.className,
                c.key === "size" && "justify-end",
                active && "font-medium text-ink",
              )}
            >
              {c.label}
              {active && (sortDir === "asc" ? <ChevronUp size={12} /> : <ChevronDown size={12} />)}
            </button>
          );
        })}
      </div>

      {virt.getVirtualItems().map((v) => {
        const item = items[v.index];
        const isSel = selected.has(item.path);
        const isRenaming = renaming === item.path;
        const striped = v.index % 2 === 1;
        return (
          <div
            key={item.path}
            data-item={item.path}
            draggable={!isRenaming}
            onMouseDown={(e) => onMouseDown(e, item)}
            onClick={(e) => onClick(e, item)}
            onDragStart={(e) => onDragStart(e, item)}
            {...dropTargetProps(item)}
            className={clsx(
              "absolute left-0 flex w-full items-center px-3 text-sm",
              isSel ? "bg-accent text-accent-ink" : striped ? "bg-surface-2/60" : "",
              !isSel && "hover:bg-surface-3/70",
              "data-[drop-target=true]:bg-accent-selection",
            )}
            style={{ top: v.start, height: ROW }}
          >
            <div className="mr-2 shrink-0">
              <FileIcon item={item} source={source} size={20} thumbs={false} />
            </div>
            <div className="flex min-w-0 flex-1 items-center px-2">
              {isRenaming ? (
                <InlineRename
                  item={item}
                  className="w-full max-w-[420px]"
                  onCommit={(name) => {
                    useSelection.getState().setRenaming(null);
                    const dir = item.path.includes("/") ? item.path.slice(0, item.path.lastIndexOf("/")) : "";
                    actions.rename.mutate({ path: item.path, destination: [dir, name].filter(Boolean).join("/") });
                  }}
                  onCancel={() => useSelection.getState().setRenaming(null)}
                />
              ) : (
                <span className="truncate">
                  {item.name}
                  {showPath && (
                    <span className={clsx("ml-2 text-xs", isSel ? "text-accent-ink/70" : "text-ink-3")}>{item.path.slice(0, item.path.lastIndexOf("/")) || "/"}</span>
                  )}
                </span>
              )}
            </div>
            <div className={clsx("w-[172px] shrink-0 truncate px-2 tnum", isSel ? "text-accent-ink/80" : "text-ink-2")}>{formatDate(item.modified)}</div>
            <div className={clsx("w-[88px] shrink-0 px-2 text-right tnum", isSel ? "text-accent-ink/80" : "text-ink-2")}>
              {item.isDir ? (item.itemCount !== undefined ? `${item.itemCount} item${item.itemCount === 1 ? "" : "s"}` : "–") : formatBytes(item.size)}
            </div>
            <div className={clsx("w-[140px] shrink-0 truncate px-2", isSel ? "text-accent-ink/80" : "text-ink-2")}>{describe(item)}</div>
          </div>
        );
      })}
    </div>
    </div>
  );
}
