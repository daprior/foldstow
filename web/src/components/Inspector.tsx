import { useMemo } from "react";
import { Download, Star, Pencil, Eye, Layers, Link2 } from "lucide-react";
import { useAuth } from "@/store/auth";
import { clsx } from "clsx";
import type { Item } from "@/lib/types";
import { useSelection } from "@/store/selection";
import { usePrefs } from "@/store/prefs";
import { FileIcon } from "./FileIcon";
import { formatBytes, formatDate, pluralize } from "@/lib/format";
import { describe, previewMode } from "@/lib/filetypes";
import { useBrowser } from "@/pages/browserContext";
import { Tip } from "./ui";

export function Inspector({ listing }: { listing: Item | undefined }) {
  const { items, source, path, quickLook, download, readOnly, share } = useBrowser();
  const authMode = useAuth((s) => s.mode);
  const selected = useSelection((s) => s.selected);
  const { toggleFavorite, isFavorite } = usePrefs();

  const picked = useMemo(() => items.filter((i) => selected.has(i.path)), [items, selected]);
  const single = picked.length === 1 ? picked[0] : null;
  const folderName = path.split("/").pop() || (listing?.name ?? "");

  const target: Item | null =
    single ??
    (picked.length === 0 && listing ? { ...listing, name: folderName || listing.name, isDir: true } : null);

  const totalSize = picked.reduce((a, b) => a + (b.isDir ? 0 : b.size), 0);
  const fav = target?.isDir ? isFavorite(source, target.path) : false;

  return (
    <aside className="flex h-full w-[264px] shrink-0 flex-col overflow-y-auto bg-panel px-5 py-6 scroll-quiet" style={{ animation: "fade-in 160ms var(--ease-out)" }}>
      <div className="flex justify-center">
        {picked.length > 1 ? (
          <Stack items={picked} source={source} />
        ) : target ? (
          <FileIcon item={target} source={source} size={140} />
        ) : null}
      </div>

      <div className="mt-5 text-center">
        <div className="truncate text-base font-semibold tracking-tight text-ink selectable" title={target?.name}>
          {picked.length > 1 ? pluralize(picked.length, "item", "items") : target?.name}
        </div>
        <div className="mt-0.5 text-xs text-ink-2">
          {picked.length > 1
            ? `${formatBytes(totalSize)} · ${picked.filter((p) => p.isDir).length} folders, ${picked.filter((p) => !p.isDir).length} files`
            : target
              ? `${describe(target)}${!target.isDir ? ` · ${formatBytes(target.size)}` : listing && picked.length === 0 ? ` · ${pluralize(items.length, "item", "items")}` : ""}`
              : ""}
        </div>
      </div>

      {target && (
        <div className="mt-4 flex justify-center gap-1">
          {!target.isDir && previewMode(target) !== "none" && (
            <Tip label="Quick Look" shortcut="Space">
              <button className="tb h-8 w-8" onClick={() => quickLook(target)} aria-label="Quick Look">
                <Eye size={16} />
              </button>
            </Tip>
          )}
          <Tip label={target.isDir ? "Download as ZIP" : "Download"}>
            <button className="tb h-8 w-8" onClick={() => download(picked.length ? picked : [target])} aria-label="Download">
              <Download size={16} />
            </button>
          </Tip>
          {single && share && authMode !== "none" && (
            <Tip label="Share link">
              <button className="tb h-8 w-8" onClick={() => share(single)} aria-label="Share">
                <Link2 size={16} />
              </button>
            </Tip>
          )}
          {single && !readOnly && (
            <Tip label="Rename" shortcut="F2">
              <button className="tb h-8 w-8" onClick={() => useSelection.getState().setRenaming(single.path)} aria-label="Rename">
                <Pencil size={16} />
              </button>
            </Tip>
          )}
          {target.isDir && (
            <Tip label={fav ? "Remove from favorites" : "Add to favorites"}>
              <button
                className={clsx("tb h-8 w-8", fav && "text-warning")}
                onClick={() => toggleFavorite({ source, path: target.path, name: target.name || folderName || "Root" })}
                aria-label="Favorite"
              >
                <Star size={16} fill={fav ? "currentColor" : "none"} />
              </button>
            </Tip>
          )}
        </div>
      )}

      {target && picked.length <= 1 && (
        <dl className="mt-6 space-y-2.5 text-xs">
          <Row k="Kind" v={describe(target)} />
          {!target.isDir && <Row k="Size" v={`${formatBytes(target.size)} (${target.size.toLocaleString()} bytes)`} />}
          {target.isDir && target.itemCount !== undefined && <Row k="Contains" v={pluralize(target.itemCount, "item", "items")} />}
          {target.modified && <Row k="Modified" v={formatDate(target.modified, "full")} />}
          <Row k="Where" v={"/" + (target.path.includes("/") ? target.path.slice(0, target.path.lastIndexOf("/")) : picked.length === 0 ? target.path : "")} />
          {target.mime && <Row k="Type" v={target.mime} mono />}
        </dl>
      )}

      {picked.length > 1 && (
        <ul className="mt-6 space-y-1 text-xs text-ink-2">
          {picked.slice(0, 12).map((p) => (
            <li key={p.path} className="flex items-center gap-2 truncate">
              <FileIcon item={p} source={source} size={14} thumbs={false} />
              <span className="truncate">{p.name}</span>
            </li>
          ))}
          {picked.length > 12 && <li className="pl-5 text-ink-3">and {picked.length - 12} more…</li>}
        </ul>
      )}
    </aside>
  );
}

function Stack({ items, source }: { items: Item[]; source: string }) {
  const top = items.slice(0, 3);
  return (
    <div className="relative h-[140px] w-[140px]">
      {top.map((it, i) => (
        <div
          key={it.path}
          className="absolute inset-0 flex items-center justify-center"
          style={{ transform: `rotate(${(i - 1) * 7}deg) translate(${(i - 1) * 8}px, ${i * 2}px)`, zIndex: top.length - i, opacity: 1 - i * 0.15 }}
        >
          <FileIcon item={it} source={source} size={112} />
        </div>
      ))}
      <div className="absolute -right-1 -bottom-1 flex h-7 min-w-7 items-center justify-center rounded-full bg-accent px-2 text-xs font-semibold text-accent-ink shadow-md">
        <Layers size={12} className="mr-1" />
        {items.length}
      </div>
    </div>
  );
}

function Row({ k, v, mono }: { k: string; v: string; mono?: boolean }) {
  return (
    <div className="flex gap-3">
      <dt className="w-[60px] shrink-0 text-right text-ink-3">{k}</dt>
      <dd className={clsx("min-w-0 flex-1 break-words text-ink-2 selectable", mono && "font-mono text-[11px]")} title={v}>
        {v}
      </dd>
    </div>
  );
}
