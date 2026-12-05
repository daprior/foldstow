import { useEffect, useMemo, useState, type FormEvent } from "react";
import { useParams, useSearchParams } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowRight, ChevronRight, Download, FolderArchive, Lock, Clock, Folder } from "lucide-react";
import { renderMarkdown } from "@/lib/markdown";
import { publicShare, ApiError } from "@/lib/api";
import type { Item, PublicShare } from "@/lib/types";
import { Logo } from "@/components/Logo";
import { FileIcon } from "@/components/FileIcon";
import { Spinner } from "@/components/ui";
import { formatBytes, formatDate, pluralize } from "@/lib/format";
import { browserRendersImage, describe, previewMode } from "@/lib/filetypes";
import { sortItems } from "@/lib/sort";
import { bindTheme } from "@/store/prefs";

/** Public page for a share link. Works without an account. */
export function SharePage() {
  const { token = "" } = useParams();
  const [params, setParams] = useSearchParams();
  const path = params.get("p") ?? "";
  const qc = useQueryClient();

  useEffect(() => bindTheme(), []);

  const q = useQuery<PublicShare, ApiError>({
    queryKey: ["share", token, path],
    queryFn: () => publicShare.info(token, path),
    retry: false,
  });

  useEffect(() => {
    document.title = q.data ? `${q.data.name} – Shared with Foldstow` : "Shared with Foldstow";
  }, [q.data]);

  const go = (p: string) => setParams(p ? { p } : {});

  if (q.isLoading) {
    return (
      <Shell>
        <div className="flex justify-center py-16 text-ink-3">
          <Spinner size={22} />
        </div>
      </Shell>
    );
  }

  if (q.error || !q.data) {
    const code = q.error?.code;
    return (
      <Shell>
        <div className="py-10 text-center">
          <div className="mx-auto flex h-14 w-14 items-center justify-center rounded-full bg-surface-3 text-ink-3">
            <Clock size={24} strokeWidth={1.5} />
          </div>
          <h1 className="mt-4 text-lg font-semibold tracking-tight">
            {code === "expired" ? "This link has expired" : code === "exhausted" ? "This link has reached its download limit" : "This link doesn't exist anymore"}
          </h1>
          <p className="mt-1 text-sm text-ink-2">Ask the person who sent it for a new one.</p>
        </div>
      </Shell>
    );
  }

  const share = q.data;
  if (share.locked) {
    return (
      <Shell>
        <Unlock token={token} name={share.name} onUnlocked={() => void qc.invalidateQueries({ queryKey: ["share", token] })} />
      </Shell>
    );
  }

  return (
    <Shell wide={share.isDir}>
      {share.isDir ? <FolderShare token={token} share={share} path={path} go={go} /> : <FileShare token={token} share={share} />}
    </Shell>
  );
}

function Shell({ children, wide }: { children: React.ReactNode; wide?: boolean }) {
  return (
    <div className="min-h-full bg-app px-4 py-10 sm:py-16">
      <div className="mx-auto w-full" style={{ maxWidth: wide ? 760 : 520 }}>
        <div className="rounded-[var(--radius-xl)] bg-surface p-6 sm:p-8" style={{ boxShadow: "0 0 0 1px var(--line), var(--shadow-lg)", animation: "pop-in 360ms var(--ease-out)" }}>
          {children}
        </div>
        <div className="mt-6 flex items-center justify-center gap-2 text-xs text-ink-3">
          <Logo size={16} /> Shared with Foldstow
        </div>
      </div>
    </div>
  );
}

function Unlock({ token, name, onUnlocked }: { token: string; name: string; onUnlocked: () => void }) {
  const [pw, setPw] = useState("");
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setErr(null);
    try {
      await publicShare.unlock(token, pw);
      onUnlocked();
    } catch (x) {
      const ae = x as ApiError;
      setErr(ae.code === "invalid_password" ? "That password isn't right." : ae.code === "rate_limited" ? "Too many attempts. Wait a minute." : ae.message);
      setPw("");
    } finally {
      setBusy(false);
    }
  };
  return (
    <div className="text-center">
      <div className="mx-auto flex h-14 w-14 items-center justify-center rounded-full bg-accent-soft text-accent">
        <Lock size={22} strokeWidth={1.75} />
      </div>
      <h1 className="mt-4 text-lg font-semibold tracking-tight">“{name}” is password protected</h1>
      <p className="mt-1 text-sm text-ink-2">Enter the password you were given to open it.</p>
      <form onSubmit={submit} className="mx-auto mt-5 flex max-w-xs gap-2">
        <input className="field h-9" type="password" value={pw} onChange={(e) => setPw(e.target.value)} autoFocus aria-label="Password" autoComplete="off" />
        <button className="btn btn-primary h-9 shrink-0" disabled={busy || !pw}>
          {busy ? <Spinner size={14} /> : <ArrowRight size={15} />}
        </button>
      </form>
      <div className="mt-2 min-h-5 text-xs text-danger">{err}</div>
    </div>
  );
}

function FileShare({ token, share }: { token: string; share: PublicShare }) {
  const item: Item = { name: share.name, path: "", isDir: false, size: share.size ?? 0, modified: share.modified ?? "", mime: share.mime ?? "", ext: share.ext, hasPreview: share.hasPreview };
  const full = previewMode(item);
  // Download-limited shares never stream the file inline: that would use up downloads.
  const mode = share.downloadOnly ? (full === "image" && share.hasPreview ? "image" : "none") : full;
  const [text, setText] = useState<string | null>(null);
  useEffect(() => {
    if (mode === "text" || mode === "markdown") publicShare.text(token).then(setText).catch(() => setText(null));
  }, [mode, token]);
  const html = useMemo(() => (mode === "markdown" && text ? renderMarkdown(text) : ""), [mode, text]);
  const raw = publicShare.rawUrl(token);

  return (
    <div>
      <div className="flex flex-col items-center text-center">
        {mode === "image" ? (
          <img src={browserRendersImage(item) && !share.downloadOnly ? raw : publicShare.previewUrl(token, "", 1024)} alt={share.name} className="max-h-[420px] max-w-full rounded-[var(--radius-md)] object-contain shadow-md" />
        ) : mode === "video" ? (
          <video src={raw} controls className="max-h-[420px] w-full rounded-[var(--radius-md)] bg-black" />
        ) : mode === "audio" ? (
          <>
            <FileIcon item={item} source="" size={120} thumbs={false} />
            <audio src={raw} controls className="mt-4 w-full" />
          </>
        ) : (
          <FileIcon item={item} source="" size={120} thumbs={false} />
        )}
        <h1 className="mt-5 max-w-full truncate text-lg font-semibold tracking-tight selectable">{share.name}</h1>
        <div className="mt-1 text-sm text-ink-2">
          {describe(item)} · {formatBytes(share.size ?? 0)}
          {share.modified ? ` · ${formatDate(share.modified)}` : ""}
        </div>
        <a className="btn btn-primary mt-5 h-9 px-5" href={publicShare.rawUrl(token, "", { download: true })}>
          <Download size={15} /> Download
        </a>
        <Meta share={share} />
      </div>
      {mode === "markdown" && html && <article className="prose-foldstow mx-auto mt-8 border-t border-line pt-6 selectable" dangerouslySetInnerHTML={{ __html: html }} />}
      {mode === "text" && text !== null && (
        <pre className="mt-8 max-h-[420px] overflow-auto rounded-[var(--radius-md)] bg-surface-2 p-4 font-mono text-[12.5px] leading-5 text-ink selectable">{text}</pre>
      )}
    </div>
  );
}

function FolderShare({ token, share, path, go }: { token: string; share: PublicShare; path: string; go: (p: string) => void }) {
  const items = useMemo(() => sortItems((share.items ?? []).filter((i) => !i.isHidden), "name", "asc", true), [share.items]);
  const segs = path.split("/").filter(Boolean);
  return (
    <div>
      <div className="flex items-start gap-4">
        <FileIcon item={{ name: share.name, path: "", isDir: true, size: 0, modified: "", mime: "inode/directory" }} source="" size={56} />
        <div className="min-w-0 flex-1">
          <h1 className="truncate text-lg font-semibold tracking-tight">{share.name}</h1>
          <div className="text-sm text-ink-2">
            {pluralize(items.length, "item", "items")}
            {share.modified ? ` · ${formatDate(share.modified)}` : ""}
          </div>
        </div>
        <a className="btn btn-primary shrink-0" href={publicShare.rawUrl(token, path, { download: true })}>
          <FolderArchive size={15} /> Download all
        </a>
      </div>

      <nav className="mt-5 flex items-center gap-0.5 text-sm" aria-label="Path">
        <button className="rounded-[var(--radius-xs)] px-1.5 py-0.5 text-ink-2 hover:bg-surface-3 hover:text-ink" onClick={() => go("")}>
          {share.name}
        </button>
        {segs.map((s, i) => (
          <span key={i} className="flex items-center">
            <ChevronRight size={13} className="text-ink-4" />
            <button className="rounded-[var(--radius-xs)] px-1.5 py-0.5 text-ink-2 hover:bg-surface-3 hover:text-ink" onClick={() => go(segs.slice(0, i + 1).join("/"))}>
              {s}
            </button>
          </span>
        ))}
      </nav>

      <ul className="mt-2 divide-y divide-line rounded-[var(--radius-md)]" style={{ boxShadow: "0 0 0 1px var(--line)" }}>
        {items.length === 0 && <li className="px-4 py-8 text-center text-sm text-ink-3">This folder is empty.</li>}
        {items.map((it) => {
          const rel = [path, it.name].filter(Boolean).join("/");
          return (
            <li key={it.path} className="flex items-center gap-3 px-3 py-2 text-sm">
              {it.isDir ? (
                <button className="flex min-w-0 flex-1 items-center gap-3 text-left" onClick={() => go(rel)}>
                  <Folder size={18} className="shrink-0 text-accent" strokeWidth={1.75} fill="var(--accent-soft)" />
                  <span className="truncate font-medium">{it.name}</span>
                  <ChevronRight size={14} className="ml-auto text-ink-4" />
                </button>
              ) : (
                <>
                  <FileIcon item={it} source="" size={20} thumbs={false} />
                  <a
                    className="min-w-0 flex-1 truncate hover:underline"
                    href={share.downloadOnly ? publicShare.rawUrl(token, rel, { download: true }) : publicShare.rawUrl(token, rel)}
                    target={share.downloadOnly ? undefined : "_blank"}
                    rel="noopener noreferrer"
                  >
                    {it.name}
                  </a>
                  <span className="shrink-0 text-xs text-ink-3 tnum">{formatBytes(it.size)}</span>
                  <a className="tb" href={publicShare.rawUrl(token, rel, { download: true })} aria-label={`Download ${it.name}`}>
                    <Download size={15} />
                  </a>
                </>
              )}
            </li>
          );
        })}
      </ul>
      <Meta share={share} />
    </div>
  );
}

function Meta({ share }: { share: PublicShare }) {
  if (!share.expiresAt && share.downloadsLeft === null) return null;
  return (
    <div className="mt-4 flex flex-wrap justify-center gap-x-4 gap-y-1 text-xs text-ink-3">
      {share.expiresAt && <span>Link expires {formatDate(share.expiresAt)}</span>}
      {share.downloadsLeft !== null && <span>{pluralize(share.downloadsLeft, "download", "downloads")} left</span>}
    </div>
  );
}
