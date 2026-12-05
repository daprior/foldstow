import { useEffect, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Check, Copy, Link2, Lock } from "lucide-react";
import { clsx } from "clsx";
import type { Item, Share } from "@/lib/types";
import { shares as sharesApi, ApiError } from "@/lib/api";
import { toast } from "@/store/toasts";
import { Sheet, Spinner } from "./ui";
import { FileIcon } from "./FileIcon";
import { formatDate } from "@/lib/format";

type Expiry = "never" | "1" | "7" | "30" | "90";

export function shareUrl(s: Share): string {
  return `${window.location.origin}${s.url}`;
}

/** Create a share link for one item: password, expiry and download limit, then copy. */
export function ShareSheet({ item, source, onClose }: { item: Item | null; source: string; onClose: () => void }) {
  const qc = useQueryClient();
  const [password, setPassword] = useState("");
  const [usePassword, setUsePassword] = useState(false);
  const [expiry, setExpiry] = useState<Expiry>("7");
  const [limit, setLimit] = useState<string>("");
  const [created, setCreated] = useState<Share | null>(null);
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    if (item) {
      setPassword("");
      setUsePassword(false);
      setExpiry("7");
      setLimit("");
      setCreated(null);
      setCopied(false);
    }
  }, [item]);

  const create = useMutation({
    mutationFn: () =>
      sharesApi.create({
        sourceId: source,
        path: item!.path,
        password: usePassword && password ? password : undefined,
        expiresAt: expiry === "never" ? null : new Date(Date.now() + Number(expiry) * 86_400_000).toISOString(),
        maxDownloads: limit.trim() ? Math.max(1, Number(limit)) : null,
      }),
    onSuccess: (s) => {
      setCreated(s);
      void qc.invalidateQueries({ queryKey: ["shares"] });
      void navigator.clipboard?.writeText(shareUrl(s)).then(() => setCopied(true)).catch(() => undefined);
    },
    onError: (e: ApiError) => toast.error("Couldn't create link", e.message),
  });

  if (!item) return null;
  const ready = !create.isPending && (!usePassword || password.length >= 4);

  return (
    <Sheet open={!!item} onOpenChange={(o) => !o && onClose()} title={created ? "Link ready" : `Share “${item.name}”`} description={created ? "Anyone with this link can view and download. Nobody can change anything." : "Create a link anyone can open, without a Foldstow account."} width={460}>
      <div className="mb-4 flex items-center gap-3 rounded-[var(--radius-md)] bg-surface-2 p-3">
        <FileIcon item={item} source={source} size={40} />
        <div className="min-w-0">
          <div className="truncate text-sm font-medium">{item.name}</div>
          <div className="truncate text-xs text-ink-3">{item.isDir ? "Folder, shared as a browsable page with zip download" : "File"}</div>
        </div>
      </div>

      {created ? (
        <>
          <div className="flex items-center gap-2 rounded-[var(--radius-md)] p-1 pl-3" style={{ boxShadow: "0 0 0 1px var(--line)" }}>
            <Link2 size={15} className="shrink-0 text-ink-3" />
            <input readOnly value={shareUrl(created)} className="min-w-0 flex-1 bg-transparent text-sm text-ink outline-none selectable" onFocus={(e) => e.currentTarget.select()} />
            <button
              className={clsx("btn h-7 px-2.5", copied ? "btn-secondary text-success" : "btn-primary")}
              onClick={() => void navigator.clipboard.writeText(shareUrl(created)).then(() => setCopied(true))}
            >
              {copied ? (
                <>
                  <Check size={13} /> Copied
                </>
              ) : (
                <>
                  <Copy size={13} /> Copy
                </>
              )}
            </button>
          </div>
          <div className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs text-ink-2">
            <span>{created.expiresAt ? `Expires ${formatDate(created.expiresAt)}` : "Never expires"}</span>
            {created.hasPassword && (
              <span className="inline-flex items-center gap-1">
                <Lock size={11} /> Password protected
              </span>
            )}
            {created.maxDownloads && <span>Max {created.maxDownloads} downloads</span>}
          </div>
          <div className="mt-5 flex justify-end gap-2">
            <button className="btn btn-secondary" onClick={onClose}>
              Done
            </button>
          </div>
        </>
      ) : (
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (ready) create.mutate();
          }}
        >
          <div>
            <span className="mb-1 block text-xs font-medium text-ink-2">Link expires</span>
            <div className="inline-flex h-8 w-full items-center rounded-[var(--radius-sm)] bg-surface-3 p-0.5" role="radiogroup">
              {(
                [
                  ["1", "1 day"],
                  ["7", "7 days"],
                  ["30", "30 days"],
                  ["90", "90 days"],
                  ["never", "Never"],
                ] as [Expiry, string][]
              ).map(([v, l]) => (
                <button
                  key={v}
                  type="button"
                  role="radio"
                  aria-checked={expiry === v}
                  onClick={() => setExpiry(v)}
                  className={clsx("h-7 flex-1 rounded-[5px] text-sm transition-[background-color,color,box-shadow] duration-150", expiry === v ? "seg-thumb font-medium text-ink" : "text-ink-2 hover:text-ink")}
                >
                  {l}
                </button>
              ))}
            </div>
          </div>

          <label className="flex items-center gap-2 text-sm">
            <input type="checkbox" className="accent-[var(--accent)]" checked={usePassword} onChange={(e) => setUsePassword(e.target.checked)} />
            Require a password
          </label>
          {usePassword && <input className="field" type="text" autoComplete="off" placeholder="Password to open the link (at least 4 characters)" value={password} onChange={(e) => setPassword(e.target.value)} autoFocus />}

          <label className="block">
            <span className="mb-1 block text-xs font-medium text-ink-2">Download limit</span>
            <input className="field w-40" type="number" min={1} placeholder="Unlimited" value={limit} onChange={(e) => setLimit(e.target.value)} />
            {limit.trim() && <span className="mt-1 block text-xs text-ink-3">With a limit, the link offers downloads only, so previews can't use it up.</span>}
          </label>

          <div className="flex justify-end gap-2 pt-1">
            <button type="button" className="btn btn-secondary" onClick={onClose}>
              Cancel
            </button>
            <button type="submit" className="btn btn-primary" disabled={!ready}>
              {create.isPending ? <Spinner size={14} /> : <><Link2 size={14} /> Create link</>}
            </button>
          </div>
        </form>
      )}
    </Sheet>
  );
}
