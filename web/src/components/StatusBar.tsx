import { useSelection } from "@/store/selection";
import { useBrowser } from "@/pages/browserContext";
import { useUsage } from "@/hooks/useFs";
import { formatBytes, pluralize } from "@/lib/format";

export function StatusBar() {
  const { items, source, isSearching, searchQuery } = useBrowser();
  const selected = useSelection((s) => s.selected);
  const usage = useUsage(source);
  const picked = items.filter((i) => selected.has(i.path));
  const size = picked.reduce((a, b) => a + (b.isDir ? 0 : b.size), 0);

  return (
    <footer className="flex h-6 shrink-0 items-center justify-center px-3 text-2xs text-ink-3 hairline-t tnum">
      {picked.length > 0 ? (
        <span>
          {picked.length} of {pluralize(items.length, "item", "items")} selected{size > 0 ? `, ${formatBytes(size)}` : ""}
        </span>
      ) : isSearching ? (
        <span>
          {pluralize(items.length, "result", "results")} for “{searchQuery}”
        </span>
      ) : (
        <span>{pluralize(items.length, "item", "items")}</span>
      )}
      {usage.data && usage.data.total > 0 && <span>{", "}{formatBytes(usage.data.free, 1)} of {formatBytes(usage.data.total, 0)} available</span>}
    </footer>
  );
}
