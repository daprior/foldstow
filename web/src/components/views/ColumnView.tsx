import { useEffect, useMemo, useRef } from "react";
import { ChevronRight } from "lucide-react";
import { clsx } from "clsx";
import type { Item } from "@/lib/types";
import { useListing } from "@/hooks/useFs";
import { usePrefs } from "@/store/prefs";
import { useSelection } from "@/store/selection";
import { sortItems } from "@/lib/sort";
import { FileIcon } from "@/components/FileIcon";
import { useItemInteraction } from "@/hooks/useItemInteraction";
import { useBrowser } from "@/pages/browserContext";
import { formatBytes, formatDate } from "@/lib/format";
import { describe } from "@/lib/filetypes";
import { Spinner } from "@/components/ui";

const COL_W = 236;

export function ColumnView({ items }: { items: Item[] }) {
  const { path, source } = useBrowser();
  const selected = useSelection((s) => s.selected);
  const scroller = useRef<HTMLDivElement>(null);

  const chain = useMemo(() => {
    const segs = path.split("/").filter(Boolean);
    const out: string[] = [""];
    for (let i = 0; i < segs.length; i++) out.push(segs.slice(0, i + 1).join("/"));
    return out;
  }, [path]);

  const previewItem = useMemo(() => {
    if (selected.size !== 1) return null;
    const p = selected.values().next().value!;
    return items.find((i) => i.path === p && !i.isDir) ?? null;
  }, [selected, items]);

  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    requestAnimationFrame(() => el.scrollTo({ left: el.scrollWidth, behavior: "smooth" }));
  }, [chain.length, previewItem?.path]);

  return (
    <div ref={scroller} className="flex h-full min-w-0 overflow-x-auto overflow-y-hidden scroll-quiet" onMouseDown={(e) => {
      if (e.button === 0 && !(e.target as HTMLElement).closest("[data-item]")) useSelection.getState().clear();
    }}>
      {chain.map((dir, idx) => (
        <Column key={dir} dir={dir} isLast={idx === chain.length - 1} nextSeg={chain[idx + 1]} lastItems={idx === chain.length - 1 ? items : undefined} />
      ))}
      {previewItem && <PreviewColumn item={previewItem} source={source} />}
    </div>
  );
}

function Column({ dir, isLast, nextSeg, lastItems }: { dir: string; isLast: boolean; nextSeg?: string; lastItems?: Item[] }) {
  const { source, go } = useBrowser();
  const { sortKey, sortDir, showHidden, foldersFirst } = usePrefs();
  const q = useListing(source, dir);
  const list = useMemo(() => {
    if (lastItems) return lastItems;
    const raw = (q.data?.items ?? []).filter((i) => showHidden || !i.isHidden);
    return sortItems(raw, sortKey, sortDir, foldersFirst);
  }, [lastItems, q.data, showHidden, sortKey, sortDir, foldersFirst]);

  const selected = useSelection((s) => s.selected);
  const { onMouseDown, onClick, onDragStart, dropTargetProps } = useItemInteraction(list);
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!nextSeg) return;
    const el = ref.current?.querySelector<HTMLElement>(`[data-item="${CSS.escape(nextSeg)}"]`);
    el?.scrollIntoView({ block: "nearest" });
  }, [nextSeg, list.length]);

  return (
    <div ref={ref} className="h-full w-[236px] shrink-0 overflow-y-auto py-1 hairline-r scroll-quiet" style={{ width: COL_W }}>
      {q.isLoading && !lastItems && (
        <div className="flex justify-center py-6 text-ink-3">
          <Spinner />
        </div>
      )}
      {list.map((item) => {
        const isPathSel = !isLast && item.path === nextSeg;
        const isSel = isLast && selected.has(item.path);
        return (
          <div
            key={item.path}
            data-item={item.path}
            draggable
            onMouseDown={(e) => {
              if (item.isDir && e.button === 0 && !e.shiftKey && !e.metaKey && !e.ctrlKey) return;
              onMouseDown(e, item);
            }}
            onClick={(e) => {
              if (item.isDir && !e.shiftKey && !e.metaKey && !e.ctrlKey) {
                go(item.path);
                return;
              }
              onClick(e, item);
            }}
            onDragStart={(e) => onDragStart(e, item)}
            {...dropTargetProps(item)}
            className={clsx(
              "mx-1 flex h-[26px] items-center gap-2 rounded-[var(--radius-xs)] pr-1.5 pl-2 text-sm",
              isSel ? "bg-accent text-accent-ink" : isPathSel ? "bg-surface-3 text-ink" : "text-ink hover:bg-surface-3/70",
              "data-[drop-target=true]:bg-accent-selection",
            )}
          >
            <FileIcon item={item} source={source} size={18} thumbs={false} />
            <span className="min-w-0 flex-1 truncate">{item.name}</span>
            {item.isDir && <ChevronRight size={13} className={clsx("shrink-0", isSel ? "text-accent-ink/80" : "text-ink-3")} />}
          </div>
        );
      })}
      {!q.isLoading && list.length === 0 && <div className="px-4 py-6 text-center text-xs text-ink-3">Empty</div>}
    </div>
  );
}

function PreviewColumn({ item, source }: { item: Item; source: string }) {
  return (
    <div className="flex h-full w-[300px] shrink-0 flex-col items-center overflow-y-auto px-5 py-6 scroll-quiet" style={{ animation: "fade-in 180ms var(--ease-out)" }}>
      <FileIcon item={item} source={source} size={168} />
      <div className="mt-4 w-full text-center">
        <div className="truncate text-sm font-medium text-ink">{item.name}</div>
        <div className="mt-0.5 text-xs text-ink-2">
          {describe(item)} · {formatBytes(item.size)}
        </div>
      </div>
      <dl className="mt-5 w-full space-y-2 text-xs">
        <Row k="Modified" v={formatDate(item.modified, "full")} />
        <Row k="Where" v={item.path.includes("/") ? item.path.slice(0, item.path.lastIndexOf("/")) : "/"} />
        <Row k="Type" v={item.mime} />
      </dl>
    </div>
  );
}

function Row({ k, v }: { k: string; v: string }) {
  return (
    <div className="flex gap-3">
      <dt className="w-16 shrink-0 text-right text-ink-3">{k}</dt>
      <dd className="min-w-0 flex-1 truncate text-ink-2 selectable" title={v}>
        {v}
      </dd>
    </div>
  );
}
