import type { ReactNode } from "react";
import { ContextMenu } from "radix-ui";
import { Eye, Download, Pencil, Trash2, Info, FolderPlus, Upload, RefreshCw, Star, FolderOpen, Check, ExternalLink, Link2 } from "lucide-react";
import { useAuth } from "@/store/auth";
import { useSelection } from "@/store/selection";
import { usePrefs } from "@/store/prefs";
import { useBrowser } from "@/pages/browserContext";
import { modLabel, shiftLabel } from "@/lib/keys";
import { previewMode } from "@/lib/filetypes";
import { rawUrl } from "@/lib/api";
import type { SortKey, ViewMode } from "@/lib/types";

export function ItemContextMenu({ children }: { children: ReactNode }) {
  const { items, open, quickLook, openDialog, download, pickUpload, readOnly, actions, path, source, trashItems, share } = useBrowser();
  const trashEnabled = useAuth((s) => s.trash?.enabled ?? false);
  const authMode = useAuth((s) => s.mode);
  const selected = useSelection((s) => s.selected);
  const { viewMode, setViewMode, sortKey, setSort, showHidden, toggleHidden, toggleInspector, toggleFavorite, isFavorite } = usePrefs();
  const picked = items.filter((i) => selected.has(i.path));
  const single = picked.length === 1 ? picked[0] : null;

  return (
    <ContextMenu.Root modal={false}>
      <ContextMenu.Trigger asChild>{children}</ContextMenu.Trigger>
      <ContextMenu.Portal>
        <ContextMenu.Content className="menu z-50" collisionPadding={8}>
          {picked.length > 0 ? (
            <>
              <ContextMenu.Item className="menu-item" onSelect={() => single && open(single)} disabled={!single}>
                <FolderOpen size={14} /> Open
                <span className="menu-hint">↩</span>
              </ContextMenu.Item>
              {single && !single.isDir && previewMode(single) !== "none" && (
                <ContextMenu.Item className="menu-item" onSelect={() => quickLook(single)}>
                  <Eye size={14} /> Quick Look
                  <span className="menu-hint">Space</span>
                </ContextMenu.Item>
              )}
              {single && !single.isDir && (
                <ContextMenu.Item className="menu-item" onSelect={() => window.open(rawUrl(source, single.path, { inline: true }), "_blank", "noopener,noreferrer")}>
                  <ExternalLink size={14} /> Open in new tab
                </ContextMenu.Item>
              )}
              <ContextMenu.Item className="menu-item" onSelect={() => download(picked)}>
                <Download size={14} /> {picked.length > 1 ? `Download ${picked.length} items` : single?.isDir ? "Download as ZIP" : "Download"}
              </ContextMenu.Item>
              {single && share && authMode !== "none" && (
                <ContextMenu.Item className="menu-item" onSelect={() => setTimeout(() => share(single), 0)}>
                  <Link2 size={14} /> Share…
                </ContextMenu.Item>
              )}
              <ContextMenu.Separator className="menu-sep" />
              {!readOnly && single && (
                <ContextMenu.Item className="menu-item" onSelect={() => setTimeout(() => useSelection.getState().setRenaming(single.path), 0)}>
                  <Pencil size={14} /> Rename
                  <span className="menu-hint">F2</span>
                </ContextMenu.Item>
              )}
              {single?.isDir && (
                <ContextMenu.Item className="menu-item" onSelect={() => toggleFavorite({ source, path: single.path, name: single.name })}>
                  <Star size={14} /> {isFavorite(source, single.path) ? "Remove from Favorites" : "Add to Favorites"}
                </ContextMenu.Item>
              )}
              <ContextMenu.Item className="menu-item" onSelect={toggleInspector}>
                <Info size={14} /> Get Info
                <span className="menu-hint">{modLabel}I</span>
              </ContextMenu.Item>
              {!readOnly && (
                <>
                  <ContextMenu.Separator className="menu-sep" />
                  <ContextMenu.Item className="menu-item danger" onSelect={() => (trashItems ? trashItems(picked) : openDialog({ type: "delete", items: picked }))}>
                    <Trash2 size={14} /> {trashEnabled ? "Move to Trash" : "Delete"}{picked.length > 1 ? ` (${picked.length} items)` : ""}
                    <span className="menu-hint">{modLabel}⌫</span>
                  </ContextMenu.Item>
                </>
              )}
            </>
          ) : (
            <>
              {!readOnly && (
                <>
                  <ContextMenu.Item className="menu-item" onSelect={() => openDialog({ type: "newFolder" })}>
                    <FolderPlus size={14} /> New Folder
                    <span className="menu-hint">
                      {modLabel}
                      {shiftLabel}N
                    </span>
                  </ContextMenu.Item>
                  <ContextMenu.Item className="menu-item" onSelect={() => pickUpload()}>
                    <Upload size={14} /> Upload Files…
                    <span className="menu-hint">{modLabel}U</span>
                  </ContextMenu.Item>
                  <ContextMenu.Separator className="menu-sep" />
                </>
              )}
              <ContextMenu.Sub>
                <ContextMenu.SubTrigger className="menu-item">
                  View as
                  <span className="menu-hint">›</span>
                </ContextMenu.SubTrigger>
                <ContextMenu.Portal>
                  <ContextMenu.SubContent className="menu z-50" sideOffset={4}>
                    {(
                      [
                        ["icons", "Icons"],
                        ["list", "List"],
                        ["columns", "Columns"],
                      ] as [ViewMode, string][]
                    ).map(([v, l]) => (
                      <ContextMenu.Item key={v} className="menu-item" onSelect={() => setViewMode(v)}>
                        <span className="w-4">{viewMode === v && <Check size={13} />}</span>
                        {l}
                      </ContextMenu.Item>
                    ))}
                  </ContextMenu.SubContent>
                </ContextMenu.Portal>
              </ContextMenu.Sub>
              <ContextMenu.Sub>
                <ContextMenu.SubTrigger className="menu-item">
                  Sort by
                  <span className="menu-hint">›</span>
                </ContextMenu.SubTrigger>
                <ContextMenu.Portal>
                  <ContextMenu.SubContent className="menu z-50" sideOffset={4}>
                    {(
                      [
                        ["name", "Name"],
                        ["kind", "Kind"],
                        ["modified", "Date Modified"],
                        ["size", "Size"],
                      ] as [SortKey, string][]
                    ).map(([k, l]) => (
                      <ContextMenu.Item key={k} className="menu-item" onSelect={() => setSort(k)}>
                        <span className="w-4">{sortKey === k && <Check size={13} />}</span>
                        {l}
                      </ContextMenu.Item>
                    ))}
                  </ContextMenu.SubContent>
                </ContextMenu.Portal>
              </ContextMenu.Sub>
              <ContextMenu.Item className="menu-item" onSelect={toggleHidden}>
                <span className="w-4">{showHidden && <Check size={13} />}</span>
                Show Hidden Files
              </ContextMenu.Item>
              <ContextMenu.Separator className="menu-sep" />
              <ContextMenu.Item className="menu-item" onSelect={() => actions.refresh(path)}>
                <RefreshCw size={14} /> Refresh
                <span className="menu-hint">{modLabel}R</span>
              </ContextMenu.Item>
            </>
          )}
        </ContextMenu.Content>
      </ContextMenu.Portal>
    </ContextMenu.Root>
  );
}
