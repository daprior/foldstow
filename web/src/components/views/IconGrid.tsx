import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { clsx } from "clsx";
import type { Item } from "@/lib/types";
import { useSelection } from "@/store/selection";
import { usePrefs } from "@/store/prefs";
import { FileIcon } from "@/components/FileIcon";
import { InlineRename } from "@/components/InlineRename";
import { useItemInteraction } from "@/hooks/useItemInteraction";
import { useBrowser } from "@/pages/browserContext";
import { mod } from "@/lib/keys";

const sizes = { s: { tile: 112, icon: 56 }, m: { tile: 140, icon: 76 }, l: { tile: 184, icon: 112 } } as const;

export function IconGrid({ items, showPath }: { items: Item[]; showPath?: boolean }) {
  const scrollRef = useRef<HTMLDivElement>(null);
  const { source, actions } = useBrowser();
  const iconSize = usePrefs((s) => s.iconSize);
  const { tile, icon } = sizes[iconSize];
  const selected = useSelection((s) => s.selected);
  const cursor = useSelection((s) => s.cursor);
  const renaming = useSelection((s) => s.renaming);
  const { onMouseDown, onClick, onDragStart, dropTargetProps } = useItemInteraction(items);

  const [width, setWidth] = useState(0);
  const gridRef = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    setWidth(el.clientWidth);
    ro.observe(el);
    return () => ro.disconnect();
  }, [scrollRef]);

  const pad = 16;
  const cols = Math.max(1, Math.floor((width - pad * 2) / tile));
  const rowHeight = icon + 58;
  const rows = Math.ceil(items.length / cols);

  // Expose column count for keyboard navigation.
  useEffect(() => {
    gridRef.current?.setAttribute("data-cols", String(cols));
  }, [cols]);

  const virt = useVirtualizer({
    count: rows,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => rowHeight,
    overscan: 3,
  });

  // Keep the cursor row in view.
  useEffect(() => {
    if (!cursor) return;
    const i = items.findIndex((x) => x.path === cursor);
    if (i >= 0) virt.scrollToIndex(Math.floor(i / cols), { align: "auto" });
  }, [cursor, items, cols, virt]);

  // Marquee selection on empty space.
  const [marquee, setMarquee] = useState<{ x: number; y: number; w: number; h: number } | null>(null);
  const onBgMouseDown = useCallback(
    (e: React.MouseEvent) => {
      if (e.button !== 0 || (e.target as HTMLElement).closest("[data-item]")) return;
      const scroller = scrollRef.current!;
      const rect = scroller.getBoundingClientRect();
      const startX = e.clientX - rect.left + scroller.scrollLeft;
      const startY = e.clientY - rect.top + scroller.scrollTop;
      const additive = e.shiftKey || mod(e);
      const base = additive ? new Set(useSelection.getState().selected) : new Set<string>();
      if (!additive) useSelection.getState().clear();
      let moved = false;

      const onMove = (ev: MouseEvent) => {
        const x = ev.clientX - rect.left + scroller.scrollLeft;
        const y = ev.clientY - rect.top + scroller.scrollTop;
        if (!moved && Math.hypot(x - startX, y - startY) < 4) return;
        moved = true;
        const box = { x: Math.min(x, startX), y: Math.min(y, startY), w: Math.abs(x - startX), h: Math.abs(y - startY) };
        setMarquee(box);
        const hits = new Set(base);
        scroller.querySelectorAll<HTMLElement>("[data-item]").forEach((el) => {
          const r = el.getBoundingClientRect();
          const ex = r.left - rect.left + scroller.scrollLeft;
          const ey = r.top - rect.top + scroller.scrollTop;
          const inter = ex < box.x + box.w && ex + r.width > box.x && ey < box.y + box.h && ey + r.height > box.y;
          if (inter) hits.add(el.dataset.item!);
        });
        useSelection.getState().set(hits, null);
      };
      const onUp = () => {
        setMarquee(null);
        window.removeEventListener("mousemove", onMove);
        window.removeEventListener("mouseup", onUp);
      };
      window.addEventListener("mousemove", onMove);
      window.addEventListener("mouseup", onUp);
    },
    [scrollRef],
  );

  const total = virt.getTotalSize();
  const virtualRows = virt.getVirtualItems();
  const labelWidth = tile - 16;

  const tiles = useMemo(() => items, [items]);

  return (
    <div ref={scrollRef} className="h-full overflow-auto scroll-quiet" style={{ overflowAnchor: "none" }}>
    <div ref={gridRef} className="relative min-h-full" style={{ height: total + pad * 2 }} onMouseDown={onBgMouseDown}>
      {virtualRows.map((row) => {
        const start = row.index * cols;
        const slice = tiles.slice(start, start + cols);
        return (
          <div
            key={row.key}
            className="absolute left-0 flex"
            style={{ top: row.start + pad, height: rowHeight, paddingLeft: pad, paddingRight: pad, width: "100%" }}
          >
            {slice.map((item) => {
              const isSel = selected.has(item.path);
              const isRenaming = renaming === item.path;
              return (
                <div
                  key={item.path}
                  data-item={item.path}
                  draggable={!isRenaming}
                  onMouseDown={(e) => onMouseDown(e, item)}
                  onClick={(e) => onClick(e, item)}
                  onDragStart={(e) => onDragStart(e, item)}
                  {...dropTargetProps(item)}
                  className="group flex flex-col items-center pt-2 outline-none"
                  style={{ width: tile }}
                  title={showPath ? item.path : undefined}
                >
                  <div
                    className={clsx(
                      "flex items-center justify-center rounded-[var(--radius-md)] p-2 transition-[background-color,transform] duration-150",
                      isSel && "bg-surface-3",
                      "data-[drop-target=true]:bg-accent-selection data-[drop-target=true]:scale-105",
                    )}
                    style={{ width: icon + 16, height: icon + 16 }}
                  >
                    <FileIcon item={item} source={source} size={icon} />
                  </div>
                  <div className="mt-1 flex w-full justify-center" style={{ maxWidth: labelWidth }}>
                    {isRenaming ? (
                      <InlineRename
                        item={item}
                        center
                        className="w-full"
                        onCommit={(name) => {
                          useSelection.getState().setRenaming(null);
                          const dir = item.path.includes("/") ? item.path.slice(0, item.path.lastIndexOf("/")) : "";
                          actions.rename.mutate({ path: item.path, destination: [dir, name].filter(Boolean).join("/") });
                        }}
                        onCancel={() => useSelection.getState().setRenaming(null)}
                      />
                    ) : (
                      <span
                        className={clsx(
                          "line-clamp-2 max-w-full rounded-[4px] px-1.5 py-[1px] text-center text-xs leading-[15px] break-words",
                          isSel ? "bg-accent text-accent-ink" : "text-ink",
                        )}
                      >
                        {item.name}
                      </span>
                    )}
                  </div>
                  {showPath && <span className="mt-0.5 max-w-full truncate px-1 text-2xs text-ink-3">{item.path.slice(0, item.path.lastIndexOf("/")) || "/"}</span>}
                </div>
              );
            })}
          </div>
        );
      })}
      {marquee && <div className="marquee" style={{ left: marquee.x, top: marquee.y, width: marquee.w, height: marquee.h }} />}
    </div>
    </div>
  );
}
