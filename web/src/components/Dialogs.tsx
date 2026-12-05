import { useEffect, useRef, useState } from "react";
import { Sheet, Kbd } from "./ui";
import type { DialogState } from "@/pages/browserContext";
import { useBrowser } from "@/pages/browserContext";
import { joinPath, splitName, uniqueName } from "@/lib/format";
import { FileIcon } from "./FileIcon";
import { modLabel, shiftLabel, altLabel } from "@/lib/keys";
import { useSelection } from "@/store/selection";

export function Dialogs({ dialog, onClose }: { dialog: DialogState; onClose: () => void }) {
  return (
    <>
      <NewFolderDialog open={dialog?.type === "newFolder"} onClose={onClose} />
      <RenameDialog open={dialog?.type === "rename"} item={dialog?.type === "rename" ? dialog.item : null} onClose={onClose} />
      <DeleteDialog open={dialog?.type === "delete"} items={dialog?.type === "delete" ? dialog.items : []} onClose={onClose} />
      <ShortcutsSheet open={dialog?.type === "shortcuts"} onClose={onClose} />
    </>
  );
}

function NewFolderDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { items, path, actions } = useBrowser();
  const [name, setName] = useState("");
  const ref = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    const existing = new Set(items.map((i) => i.name));
    setName(uniqueName("untitled folder", existing));
    setTimeout(() => ref.current?.select(), 20);
  }, [open, items]);

  const taken = items.some((i) => i.name === name.trim());
  const invalid = !name.trim() || /[/\\]/.test(name) || taken;

  const submit = () => {
    if (invalid) return;
    const full = joinPath(path, name.trim());
    actions.mkdir.mutate(
      { path: full },
      {
        onSuccess: () => setTimeout(() => useSelection.getState().select(full), 80),
      },
    );
    onClose();
  };

  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()} title="New Folder" description={`Inside ${path ? path.split("/").pop() : "this location"}`}>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <input ref={ref} className="field" value={name} onChange={(e) => setName(e.target.value)} aria-label="Folder name" spellCheck={false} />
        <div className="mt-1.5 h-4 text-xs text-danger">{taken ? "A folder with this name already exists." : /[/\\]/.test(name) ? "Names can't contain slashes." : ""}</div>
        <div className="mt-3 flex justify-end gap-2">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="btn btn-primary" disabled={invalid}>
            Create
          </button>
        </div>
      </form>
    </Sheet>
  );
}

function RenameDialog({ open, item, onClose }: { open: boolean; item: import("@/lib/types").Item | null; onClose: () => void }) {
  const { items, actions } = useBrowser();
  const [name, setName] = useState("");
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (!open || !item) return;
    setName(item.name);
    setTimeout(() => {
      const el = ref.current;
      if (!el) return;
      el.focus();
      const { base } = splitName(item.name);
      el.setSelectionRange(0, item.isDir ? item.name.length : base.length);
    }, 20);
  }, [open, item]);
  if (!item) return null;
  const taken = items.some((i) => i.name === name.trim() && i.path !== item.path);
  const invalid = !name.trim() || /[/\\]/.test(name) || taken || name.trim() === item.name;
  const submit = () => {
    if (invalid) return;
    const dir = item.path.includes("/") ? item.path.slice(0, item.path.lastIndexOf("/")) : "";
    actions.rename.mutate({ path: item.path, destination: joinPath(dir, name.trim()) });
    onClose();
  };
  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()} title="Rename">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          submit();
        }}
      >
        <input ref={ref} className="field" value={name} onChange={(e) => setName(e.target.value)} aria-label="New name" spellCheck={false} />
        <div className="mt-1.5 h-4 text-xs text-danger">{taken ? "Something with this name already exists." : ""}</div>
        <div className="mt-3 flex justify-end gap-2">
          <button type="button" className="btn btn-secondary" onClick={onClose}>
            Cancel
          </button>
          <button type="submit" className="btn btn-primary" disabled={invalid}>
            Rename
          </button>
        </div>
      </form>
    </Sheet>
  );
}

function DeleteDialog({ open, items, onClose }: { open: boolean; items: import("@/lib/types").Item[]; onClose: () => void }) {
  const { actions, source } = useBrowser();
  const one = items.length === 1 ? items[0] : null;
  const folders = items.filter((i) => i.isDir).length;
  const submit = () => {
    actions.remove.mutate({ paths: items.map((i) => i.path), permanent: true });
    useSelection.getState().clear();
    onClose();
  };
  return (
    <Sheet
      open={open}
      onOpenChange={(o) => !o && onClose()}
      title={one ? `Delete “${one.name}”?` : `Delete ${items.length} items?`}
      description={
        folders > 0
          ? `${folders === 1 ? "This folder and everything inside it" : `${folders} folders and everything inside them`} will be deleted permanently. This can't be undone.`
          : "This can't be undone."
      }
    >
      {one && (
        <div className="mb-4 flex items-center gap-3 rounded-[var(--radius-md)] bg-surface-2 p-3">
          <FileIcon item={one} source={source} size={40} />
          <div className="min-w-0">
            <div className="truncate text-sm font-medium">{one.name}</div>
            <div className="truncate text-xs text-ink-3">{one.path.includes("/") ? one.path.slice(0, one.path.lastIndexOf("/")) : "/"}</div>
          </div>
        </div>
      )}
      <div className="flex justify-end gap-2">
        <button type="button" className="btn btn-secondary" onClick={onClose} autoFocus>
          Cancel
        </button>
        <button type="button" className="btn btn-danger" onClick={submit}>
          Delete
        </button>
      </div>
    </Sheet>
  );
}

function ShortcutsSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const groups: { title: string; rows: [string, string[]][] }[] = [
    {
      title: "Navigate",
      rows: [
        ["Open item", ["↩"]],
        ["Enclosing folder", [modLabel, "↑"]],
        ["Back / Forward", [modLabel, "[ ]"]],
        ["Quick Look", ["Space"]],
        ["Search this folder", ["/"]],
        ["Command palette", [modLabel, "K"]],
      ],
    },
    {
      title: "Select",
      rows: [
        ["Move selection", ["← ↑ ↓ →"]],
        ["Extend selection", [shiftLabel, "← ↑ ↓ →"]],
        ["Select all", [modLabel, "A"]],
        ["Type to select", ["a–z"]],
        ["Deselect", ["Esc"]],
      ],
    },
    {
      title: "Edit",
      rows: [
        ["New folder", [modLabel, shiftLabel, "N"]],
        ["Upload files", [modLabel, "U"]],
        ["Rename", ["F2"]],
        ["Move to Trash", [modLabel, "⌫"]],
        ["Copy instead of move (drag)", [altLabel]],
      ],
    },
    {
      title: "View",
      rows: [
        ["Icons / List / Columns", [modLabel, "1 2 3"]],
        ["Show hidden files", [modLabel, shiftLabel, "."]],
        ["Info panel", [modLabel, "I"]],
        ["Sidebar", [modLabel, "\\"]],
        ["Refresh", [modLabel, "R"]],
      ],
    },
  ];
  return (
    <Sheet open={open} onOpenChange={(o) => !o && onClose()} title="Keyboard shortcuts" width={620}>
      <div className="grid grid-cols-1 gap-x-8 gap-y-5 sm:grid-cols-2">
        {groups.map((g) => (
          <div key={g.title}>
            <div className="mb-2 text-2xs font-semibold tracking-[0.02em] text-ink-3 uppercase">{g.title}</div>
            <dl className="space-y-1.5">
              {g.rows.map(([label, keys]) => (
                <div key={label} className="flex items-center justify-between gap-3 text-sm">
                  <dt className="text-ink-2">{label}</dt>
                  <dd className="flex gap-1">
                    {keys.map((k) => (
                      <Kbd key={k}>{k}</Kbd>
                    ))}
                  </dd>
                </div>
              ))}
            </dl>
          </div>
        ))}
      </div>
    </Sheet>
  );
}
