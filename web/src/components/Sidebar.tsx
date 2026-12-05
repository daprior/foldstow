import { useState, type DragEvent } from "react";
import { useNavigate } from "react-router";
import { HardDrive, Clock, Keyboard, Sun, Moon, Monitor, Trash2 } from "lucide-react";
import { UserMenu } from "./UserMenu";
import { useAuth } from "@/store/auth";
import { clsx } from "clsx";
import { useSources, useUsage } from "@/hooks/useFs";
import { usePrefs, useUserData } from "@/store/prefs";
import { Logo } from "./Logo";
import { Tip } from "./ui";
import { formatBytes } from "@/lib/format";
import { encodePath } from "@/lib/api";
import { DND_MIME, hasDraggedFiles, readDraggedPaths, useBrowser } from "@/pages/browserContext";
import { FileIcon } from "./FileIcon";

export function Sidebar() {
  const { source, path, go, openDialog, dropItems, dropFiles, readOnly, inTrash, trashItems } = useBrowser();
  const trashEnabled = useAuth((s) => s.trash?.enabled ?? false);
  const { data: sources } = useSources();
  const navigate = useNavigate();
  const { theme, setTheme } = usePrefs();
  const { favorites, recents } = useUserData();
  const usage = useUsage(source);
  const authMode = useAuth((s) => s.mode);
  const user = useAuth((s) => s.user);
  const showUserMenu = authMode !== "none" && !!user;

  const dropProps = (targetSource: string, targetPath: string) => ({
    onDragOver: (e: DragEvent) => {
      if (targetSource !== source || readOnly) return;
      const internal = Array.from(e.dataTransfer.types).includes(DND_MIME);
      const files = hasDraggedFiles(e.dataTransfer);
      if (!internal && !files) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = files || e.altKey ? "copy" : "move";
      (e.currentTarget as HTMLElement).dataset.dropTarget = "true";
    },
    onDragLeave: (e: DragEvent) => delete (e.currentTarget as HTMLElement).dataset.dropTarget,
    onDrop: (e: DragEvent) => {
      delete (e.currentTarget as HTMLElement).dataset.dropTarget;
      e.preventDefault();
      const dragged = readDraggedPaths(e.dataTransfer);
      if (dragged && dragged.source === source) dropItems(dragged.paths, targetPath, e.altKey);
      else if (hasDraggedFiles(e.dataTransfer)) dropFiles(e.dataTransfer, targetPath);
    },
  });

  const Row = ({
    active,
    icon,
    label,
    onClick,
    drop,
  }: {
    active?: boolean;
    icon: React.ReactNode;
    label: string;
    onClick: () => void;
    drop?: { source: string; path: string };
  }) => (
    <button
      onClick={onClick}
      {...(drop ? dropProps(drop.source, drop.path) : {})}
      className={clsx(
        "group flex h-7 w-full items-center gap-2 rounded-[var(--radius-sm)] px-2 text-left text-sm transition-colors duration-100",
        active ? "bg-ink/[0.08] text-ink dark:bg-white/[0.1]" : "text-ink hover:bg-ink/[0.05] dark:hover:bg-white/[0.06]",
        "data-[drop-target=true]:bg-accent-selection data-[drop-target=true]:ring-1 data-[drop-target=true]:ring-accent",
      )}
    >
      <span className="flex w-4 shrink-0 items-center justify-center text-accent">{icon}</span>
      <span className="min-w-0 flex-1 truncate">{label}</span>
    </button>
  );

  return (
    <aside className="flex h-full w-[232px] shrink-0 flex-col bg-panel">
      <div className="flex h-12 items-center gap-2 px-4">
        <Logo size={22} />
        <span className="text-sm font-semibold tracking-tight">Foldstow</span>
      </div>

      <nav className="flex-1 overflow-y-auto px-2.5 pb-2 scroll-quiet">
        {favorites.length > 0 && (
          <Section title="Favorites">
            {favorites.map((f) => (
              <Row
                key={f.source + ":" + f.path}
                active={f.source === source && f.path === path}
                icon={<FileIcon item={{ name: f.name, path: f.path, isDir: true, size: 0, modified: "", mime: "inode/directory" }} source={f.source} size={16} />}
                label={f.name}
                onClick={() => (f.source === source ? go(f.path) : navigate(`/s/${encodeURIComponent(f.source)}/${encodePath(f.path)}`))}
                drop={{ source: f.source, path: f.path }}
              />
            ))}
          </Section>
        )}

        <Section title="Locations">
          {(sources ?? []).map((s) => (
            <Row
              key={s.id}
              active={s.id === source && path === "" && !inTrash}
              icon={<HardDrive size={15} strokeWidth={1.75} />}
              label={s.name}
              onClick={() => (s.id === source ? go("") : navigate(`/s/${encodeURIComponent(s.id)}`))}
              drop={{ source: s.id, path: "" }}
            />
          ))}
          {trashEnabled && (
            <button
              onClick={() => navigate(`/trash/${encodeURIComponent(source)}`)}
              onDragOver={(e) => {
                if (readOnly || !trashItems || !Array.from(e.dataTransfer.types).includes(DND_MIME)) return;
                e.preventDefault();
                e.dataTransfer.dropEffect = "move";
                (e.currentTarget as HTMLElement).dataset.dropTarget = "true";
              }}
              onDragLeave={(e) => delete (e.currentTarget as HTMLElement).dataset.dropTarget}
              onDrop={(e) => {
                delete (e.currentTarget as HTMLElement).dataset.dropTarget;
                const dragged = readDraggedPaths(e.dataTransfer);
                if (!dragged || dragged.source !== source || !trashItems) return;
                e.preventDefault();
                trashItems(dragged.paths.map((p) => ({ name: p.split("/").pop() ?? p, path: p, isDir: false, size: 0, modified: "", mime: "" })));
              }}
              className={clsx(
                "group flex h-7 w-full items-center gap-2 rounded-[var(--radius-sm)] px-2 text-left text-sm transition-colors duration-100",
                inTrash ? "bg-ink/[0.08] text-ink dark:bg-white/[0.1]" : "text-ink hover:bg-ink/[0.05] dark:hover:bg-white/[0.06]",
                "data-[drop-target=true]:bg-accent-selection data-[drop-target=true]:ring-1 data-[drop-target=true]:ring-accent",
              )}
            >
              <span className="flex w-4 shrink-0 items-center justify-center text-ink-2">
                <Trash2 size={15} strokeWidth={1.75} />
              </span>
              <span className="min-w-0 flex-1 truncate">Trash</span>
            </button>
          )}
        </Section>

        {recents.length > 0 && (
          <Section title="Recent">
            {recents.slice(0, 6).map((r) => (
              <Row
                key={r.source + ":" + r.path}
                active={r.source === source && r.path === path}
                icon={<Clock size={15} strokeWidth={1.75} />}
                label={r.name}
                onClick={() => (r.source === source ? go(r.path) : navigate(`/s/${encodeURIComponent(r.source)}/${encodePath(r.path)}`))}
              />
            ))}
          </Section>
        )}
      </nav>

      <div className="px-3 pb-3">
        {usage.data && usage.data.total > 0 && (
          <div className="mb-3 px-1">
            <div className="flex items-baseline justify-between text-2xs text-ink-3">
              <span className="truncate">{sources?.find((s) => s.id === source)?.name}</span>
              <span className="tnum">{formatBytes(usage.data.free, 0)} free</span>
            </div>
            <div
              className="mt-1 h-[3px] overflow-hidden rounded-full bg-ink/[0.08] dark:bg-white/[0.1]"
              role="meter"
              aria-label="Disk usage"
              aria-valuemin={0}
              aria-valuemax={usage.data.total}
              aria-valuenow={usage.data.used}
            >
              <div className="h-full rounded-full bg-accent transition-[width] duration-500" style={{ width: `${Math.min(100, (usage.data.used / usage.data.total) * 100)}%` }} />
            </div>
            <div className="mt-1 text-2xs text-ink-3 tnum">
              {formatBytes(usage.data.used, 0)} used of {formatBytes(usage.data.total, 0)}
            </div>
          </div>
        )}
        <div className="flex items-center justify-between">
          <ThemeSwitch value={theme} onChange={setTheme} />
          {!showUserMenu && (
            <Tip label="Keyboard shortcuts" shortcut="?">
              <button className="tb" onClick={() => openDialog({ type: "shortcuts" })} aria-label="Keyboard shortcuts">
                <Keyboard size={15} />
              </button>
            </Tip>
          )}
        </div>
        {showUserMenu && (
          <div className="mt-2 -mx-1">
            <UserMenu onShortcuts={() => openDialog({ type: "shortcuts" })} />
          </div>
        )}
      </div>
    </aside>
  );
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div className="mb-3">
      <div className="px-2 pt-2 pb-1 text-2xs font-semibold tracking-[0.02em] text-ink-3 uppercase">{title}</div>
      <div className="space-y-px">{children}</div>
    </div>
  );
}

function ThemeSwitch({ value, onChange }: { value: "system" | "light" | "dark"; onChange: (v: "system" | "light" | "dark") => void }) {
  const [hover, setHover] = useState(false);
  const opts = [
    { v: "system" as const, Icon: Monitor, label: "Follow system" },
    { v: "light" as const, Icon: Sun, label: "Light" },
    { v: "dark" as const, Icon: Moon, label: "Dark" },
  ];
  return (
    <div
      className="inline-flex h-7 items-center rounded-[var(--radius-sm)] bg-ink/[0.06] p-0.5 dark:bg-white/[0.08]"
      role="radiogroup"
      aria-label="Appearance"
      onMouseEnter={() => setHover(true)}
      onMouseLeave={() => setHover(false)}
    >
      {opts.map(({ v, Icon, label }) => (
        <Tip key={v} label={label} side="top">
          <button
            role="radio"
            aria-checked={value === v}
            onClick={() => onChange(v)}
            className={clsx(
              "flex h-6 w-7 items-center justify-center rounded-[5px] transition-[background-color,color,box-shadow] duration-150",
              value === v ? "seg-thumb text-ink" : hover ? "text-ink-2" : "text-ink-3",
            )}
          >
            <Icon size={13} />
          </button>
        </Tip>
      ))}
    </div>
  );
}

