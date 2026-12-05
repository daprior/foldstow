import type { Item, SortDir, SortKey } from "./types";
import { kindOf } from "./filetypes";

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

export function sortItems(items: Item[], key: SortKey, dir: SortDir, foldersFirst = true): Item[] {
  const sign = dir === "asc" ? 1 : -1;
  const out = [...items];
  out.sort((a, b) => {
    if (foldersFirst && a.isDir !== b.isDir) return a.isDir ? -1 : 1;
    let r = 0;
    switch (key) {
      case "name":
        r = collator.compare(a.name, b.name);
        break;
      case "modified":
        r = new Date(a.modified).getTime() - new Date(b.modified).getTime();
        break;
      case "size":
        r = (a.isDir ? -1 : a.size) - (b.isDir ? -1 : b.size);
        break;
      case "kind":
        r = collator.compare(kindOf(a), kindOf(b)) || collator.compare(a.ext ?? "", b.ext ?? "");
        break;
    }
    if (r === 0) r = collator.compare(a.name, b.name);
    return r * sign;
  });
  return out;
}
