import { useCallback, useRef, type DragEvent, type MouseEvent } from "react";
import type { Item } from "@/lib/types";
import { useSelection } from "@/store/selection";
import { mod } from "@/lib/keys";
import { isCoarsePointer } from "./useMedia";
import { DND_MIME, hasDraggedFiles, readDraggedPaths, useBrowser } from "@/pages/browserContext";

/**
 * Finder-style pointer behavior shared by every view:
 * click selects, shift ranges, ⌘ toggles, double-click opens, right-click selects before the menu,
 * dragging a selected item drags the whole selection, folders accept drops.
 */
export function useItemInteraction(ordered: Item[]) {
  const { open, source, dropItems, dropFiles, readOnly } = useBrowser();
  const orderedPaths = ordered.map((i) => i.path);
  const lastClick = useRef<{ path: string; t: number }>({ path: "", t: 0 });

  const onMouseDown = useCallback(
    (e: MouseEvent, item: Item) => {
      const sel = useSelection.getState();
      if (e.button === 2) {
        if (!sel.selected.has(item.path)) sel.select(item.path);
        return;
      }
      if (e.button !== 0) return;
      if (e.shiftKey) {
        sel.range(orderedPaths, item.path);
      } else if (mod(e)) {
        sel.toggle(item.path);
      } else if (!sel.selected.has(item.path)) {
        sel.select(item.path);
      } else {
        // Already selected: keep the group for a potential drag; reduce to single on click.
        sel.setCursor(item.path);
      }
    },
    [orderedPaths],
  );

  const onClick = useCallback(
    (e: MouseEvent, item: Item) => {
      if (e.button !== 0 || e.shiftKey || mod(e)) return;
      const sel = useSelection.getState();
      if (isCoarsePointer()) {
        // Touch: one tap opens, like Files.app. Long-press brings up the context menu.
        sel.select(item.path);
        open(item);
        return;
      }
      const now = performance.now();
      if (lastClick.current.path === item.path && now - lastClick.current.t < 350) {
        lastClick.current = { path: "", t: 0 };
        open(item);
        return;
      }
      lastClick.current = { path: item.path, t: now };
      if (sel.selected.size > 1 && sel.selected.has(item.path)) sel.select(item.path);
    },
    [open],
  );

  const onDragStart = useCallback(
    (e: DragEvent, item: Item) => {
      const sel = useSelection.getState();
      const paths = sel.selected.has(item.path) ? Array.from(sel.selected) : [item.path];
      if (!sel.selected.has(item.path)) sel.select(item.path);
      e.dataTransfer.setData(DND_MIME, JSON.stringify({ source, paths }));
      e.dataTransfer.setData("text/plain", paths.join("\n"));
      e.dataTransfer.effectAllowed = "copyMove";
      // Drag image: a small badge with the count when dragging several.
      if (paths.length > 1) {
        const badge = document.createElement("div");
        badge.textContent = `${paths.length} items`;
        Object.assign(badge.style, {
          position: "fixed",
          top: "-100px",
          left: "-100px",
          padding: "4px 10px",
          borderRadius: "999px",
          background: "var(--accent)",
          color: "white",
          font: "600 12px var(--font-sans)",
          boxShadow: "var(--shadow-md)",
        } as CSSStyleDeclaration);
        document.body.appendChild(badge);
        e.dataTransfer.setDragImage(badge, 20, 14);
        requestAnimationFrame(() => badge.remove());
      }
    },
    [source],
  );

  /** Props for folder items that accept drops. */
  const dropTargetProps = useCallback(
    (item: Item) => {
      if (!item.isDir || readOnly) return {};
      return {
        onDragOver: (e: DragEvent) => {
          const files = hasDraggedFiles(e.dataTransfer);
          const internal = Array.from(e.dataTransfer.types).includes(DND_MIME);
          if (!files && !internal) return;
          if (internal && useSelection.getState().selected.has(item.path)) return; // can't drop onto itself
          e.preventDefault();
          e.stopPropagation();
          e.dataTransfer.dropEffect = files ? "copy" : e.altKey ? "copy" : "move";
          (e.currentTarget as HTMLElement).dataset.dropTarget = "true";
        },
        onDragLeave: (e: DragEvent) => {
          delete (e.currentTarget as HTMLElement).dataset.dropTarget;
        },
        onDrop: (e: DragEvent) => {
          delete (e.currentTarget as HTMLElement).dataset.dropTarget;
          e.preventDefault();
          e.stopPropagation();
          const dragged = readDraggedPaths(e.dataTransfer);
          if (dragged) {
            if (dragged.source !== source) return;
            if (dragged.paths.includes(item.path)) return;
            dropItems(dragged.paths, item.path, e.altKey);
          } else if (hasDraggedFiles(e.dataTransfer)) {
            dropFiles(e.dataTransfer, item.path);
          }
        },
      };
    },
    [readOnly, source, dropItems, dropFiles],
  );

  return { onMouseDown, onClick, onDragStart, dropTargetProps };
}
