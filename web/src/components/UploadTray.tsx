import { useEffect } from "react";
import { AnimatePresence, motion } from "motion/react";
import { X, RotateCcw, Check, AlertCircle, ChevronDown, ChevronUp } from "lucide-react";
import { clsx } from "clsx";
import { useUploads } from "@/store/uploads";
import { formatBytes } from "@/lib/format";
import { Spinner } from "./ui";

export function UploadTray() {
  const { uploads, trayOpen, setTrayOpen, cancel, retry, clearFinished } = useUploads();
  const visible = uploads.length > 0;
  const active = uploads.filter((u) => u.status === "uploading" || u.status === "queued");
  const errors = uploads.filter((u) => u.status === "error");
  const total = uploads.reduce((a, u) => a + u.size, 0);
  const loaded = uploads.reduce((a, u) => a + (u.status === "done" ? u.size : u.loaded), 0);
  const pct = total ? Math.round((loaded / total) * 100) : 0;
  const allDone = visible && active.length === 0;

  // Auto-dismiss a fully successful batch.
  useEffect(() => {
    if (!allDone || errors.length) return;
    const t = setTimeout(clearFinished, 3500);
    return () => clearTimeout(t);
  }, [allDone, errors.length, clearFinished]);

  return (
    <AnimatePresence>
      {visible && (
        <motion.div
          initial={{ opacity: 0, y: 16, scale: 0.98 }}
          animate={{ opacity: 1, y: 0, scale: 1 }}
          exit={{ opacity: 0, y: 12, scale: 0.98 }}
          transition={{ type: "spring", stiffness: 420, damping: 34 }}
          className="fixed right-4 bottom-4 z-[60] w-[360px] overflow-hidden rounded-[var(--radius-lg)] bg-surface shadow-pop"
          role="status"
          aria-live="polite"
        >
          <button className="flex h-11 w-full items-center gap-3 px-3.5 text-left" onClick={() => setTrayOpen(!trayOpen)}>
            {active.length > 0 ? <Spinner size={16} className="text-accent" /> : errors.length ? <AlertCircle size={16} className="text-danger" /> : <Check size={16} className="text-success" />}
            <div className="min-w-0 flex-1">
              <div className="truncate text-sm font-medium text-ink">
                {active.length > 0
                  ? `Uploading ${active.length} ${active.length === 1 ? "file" : "files"}…`
                  : errors.length
                    ? `${errors.length} upload${errors.length === 1 ? "" : "s"} failed`
                    : `Uploaded ${uploads.length} ${uploads.length === 1 ? "file" : "files"}`}
              </div>
              <div className="text-xs text-ink-3 tnum">
                {formatBytes(loaded)} of {formatBytes(total)} · {pct}%
              </div>
            </div>
            <span className="tb">{trayOpen ? <ChevronDown size={15} /> : <ChevronUp size={15} />}</span>
            <span
              className="tb"
              role="button"
              aria-label="Close"
              onClick={(e) => {
                e.stopPropagation();
                uploads.forEach((u) => cancel(u.id));
                clearFinished();
              }}
            >
              <X size={15} />
            </span>
          </button>
          <div className="h-[2px] w-full bg-surface-3">
            <div className="h-full bg-accent transition-[width] duration-300" style={{ width: `${pct}%` }} />
          </div>
          <AnimatePresence initial={false}>
            {trayOpen && (
              <motion.ul initial={{ height: 0 }} animate={{ height: "auto" }} exit={{ height: 0 }} transition={{ duration: 0.2, ease: [0.16, 1, 0.3, 1] }} className="max-h-[280px] overflow-y-auto scroll-quiet">
                {uploads
                  .slice()
                  .reverse()
                  .map((u) => {
                    const p = u.size ? Math.round((u.loaded / u.size) * 100) : 0;
                    return (
                      <li key={u.id} className="flex items-center gap-3 px-3.5 py-2 text-sm hairline-t">
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center justify-between gap-2">
                            <span className="truncate text-ink">{u.name}</span>
                            <span className={clsx("shrink-0 text-xs tnum", u.status === "error" ? "text-danger" : "text-ink-3")}>
                              {u.status === "done" ? formatBytes(u.size) : u.status === "error" ? "Failed" : u.status === "cancelled" ? "Cancelled" : u.status === "queued" ? "Waiting" : `${p}%`}
                            </span>
                          </div>
                          {u.status === "uploading" && (
                            <div className="mt-1 h-[3px] overflow-hidden rounded-full bg-surface-3">
                              <div className="h-full rounded-full bg-accent transition-[width] duration-200" style={{ width: `${p}%` }} />
                            </div>
                          )}
                          {u.status === "error" && u.error && <div className="mt-0.5 truncate text-xs text-ink-3">{u.error}</div>}
                        </div>
                        {(u.status === "uploading" || u.status === "queued") && (
                          <button className="tb h-6 min-w-6" onClick={() => cancel(u.id)} aria-label="Cancel">
                            <X size={13} />
                          </button>
                        )}
                        {(u.status === "error" || u.status === "cancelled") && (
                          <button className="tb h-6 min-w-6" onClick={() => retry(u.id)} aria-label="Retry">
                            <RotateCcw size={13} />
                          </button>
                        )}
                      </li>
                    );
                  })}
              </motion.ul>
            )}
          </AnimatePresence>
        </motion.div>
      )}
    </AnimatePresence>
  );
}
